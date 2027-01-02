package fakeip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"time"

	"github.com/metacubex/bbolt"
)

var (
	errStorage = errors.New("fake-ip storage unavailable or inconsistent")
	errFull    = errors.New("fake-ip pool exhausted")
	schema     = []byte("version")
	subnet     = []byte("range")
	cursor     = []byte("cursor")
)

func hostKey(host string) []byte    { return []byte("h" + host) }
func addrKey(ip netip.Addr) []byte  { return append([]byte{'a'}, ip.AsSlice()...) }
func untilKey(ip netip.Addr) []byte { return append([]byte{'t'}, ip.AsSlice()...) }
func (p *Pool) valid(ip netip.Addr) bool {
	return ip.IsValid() && !ip.Less(p.first) && ip.Less(p.last) && p.ipnet.Contains(ip)
}
func (p *Pool) next(ip netip.Addr) netip.Addr {
	ip = ip.Next()
	if !ip.Less(p.last) {
		ip = p.first
	}
	return ip
}
func (s *cachefileStore) names() ([]byte, []byte) {
	if s.prefix.Addr().Is6() {
		return []byte("prizrak-fakeip6"), []byte("fakeip6")
	}
	return []byte("prizrak-fakeip4"), []byte("fakeip")
}
func (s *cachefileStore) database() (*bbolt.DB, error) {
	if s.cache == nil || s.cache.CacheFile == nil || s.cache.DB == nil {
		return nil, errStorage
	}
	return s.cache.DB, nil
}
func (s *cachefileStore) view(tx *bbolt.Tx) (*bbolt.Bucket, error) {
	name, _ := s.names()
	b := tx.Bucket(name)
	if b == nil {
		return nil, nil
	}
	if !bytes.Equal(b.Get(schema), []byte{2}) {
		return nil, errStorage
	}
	if string(b.Get(subnet)) != s.prefix.String() {
		return nil, nil
	}
	return b, nil
}

// Keep the legacy bucket untouched. Only import round-tripping addresses.
// A changed prefix keeps the intersection. All edits roll back together.
func (s *cachefileStore) prepare(tx *bbolt.Tx, p *Pool) (*bbolt.Bucket, error) {
	b, err := s.view(tx)
	if err != nil || b != nil {
		return b, err
	}
	name, oldName := s.names()
	b = tx.Bucket(name)
	if b == nil {
		b, err = tx.CreateBucket(name)
		if err != nil {
			return nil, err
		}
		if old := tx.Bucket(oldName); old != nil {
			err = old.ForEach(func(k, v []byte) error {
				ip, ok := netip.AddrFromSlice(k)
				if !ok || !p.valid(ip) || len(v) == 0 || !bytes.Equal(old.Get(v), k) {
					return nil
				}
				if err := b.Put(addrKey(ip), v); err != nil {
					return err
				}
				return b.Put(hostKey(string(v)), k)
			})
			if err != nil {
				return nil, err
			}
		}
	} else {
		// Restart the cursor at the deleted key after each deletion.
		c := b.Cursor()
		for k, v := c.First(); k != nil; {
			if k[0] == 'a' || k[0] == 't' || k[0] == 'h' {
				raw := k[1:]
				if k[0] == 'h' {
					raw = v
				}
				ip, ok := netip.AddrFromSlice(raw)
				if !ok || !p.valid(ip) {
					resume := append([]byte(nil), k...)
					if err := c.Delete(); err != nil {
						return nil, err
					}
					k, v = c.Seek(resume)
					continue
				}
			}
			k, v = c.Next()
		}
	}
	if err = b.Put(schema, []byte{2}); err != nil {
		return nil, err
	}
	if err = b.Put(subnet, []byte(s.prefix.String())); err != nil {
		return nil, err
	}
	last := p.first.Prev()
	if v, ok := netip.AddrFromSlice(b.Get(cursor)); ok && p.valid(v) {
		last = v
	} else {
		// A legacy reservation is ahead of the true cursor. Prefer the last live
		// reverse entry so migration does not immediately overwrite the first pair.
		c := b.Cursor()
		for k, _ := c.Seek([]byte("a")); len(k) > 0 && k[0] == 'a'; k, _ = c.Next() {
			if ip, ok := netip.AddrFromSlice(k[1:]); ok && p.valid(ip) {
				last = ip
			}
		}
	}
	if err = b.Put(cursor, last.AsSlice()); err != nil {
		return nil, err
	}
	return b, nil
}
func deadline(b *bbolt.Bucket, ip netip.Addr) (int64, error) {
	v := b.Get(untilKey(ip))
	if v == nil {
		return 0, nil
	}
	if len(v) != 8 {
		return 0, errStorage
	}
	return int64(binary.BigEndian.Uint64(v)), nil
}
func (s *cachefileStore) resolve(p *Pool, host string, ttl time.Duration) (netip.Addr, error) {
	db, err := s.database()
	if err != nil {
		return netip.Addr{}, err
	}
	var ip netip.Addr
	now := time.Now()
	// Repeated answers covered by a durable lease do not need a writer.
	// Never publish an unverified reverse mapping, even on a hit.
	err = db.View(func(tx *bbolt.Tx) error {
		b, e := s.view(tx)
		if e != nil || b == nil {
			return e
		}
		raw := b.Get(hostKey(host))
		if raw == nil {
			return nil
		}
		candidate, ok := netip.AddrFromSlice(raw)
		if !ok || !p.valid(candidate) || string(b.Get(addrKey(candidate))) != host || (p.busy(candidate, now) && p.guards[candidate].host != host) {
			return errStorage
		}
		until, e := deadline(b, candidate)
		if e != nil {
			return e
		}
		if ttl == 0 || until >= time.Now().Add(ttl).UnixNano() {
			ip = candidate
		}
		return nil
	})
	if err != nil || ip.IsValid() {
		return ip, err
	}
	err = db.Update(func(tx *bbolt.Tx) error {
		b, err := s.prepare(tx, p)
		if err != nil {
			return err
		}
		hk := hostKey(host)
		if raw := b.Get(hk); raw != nil {
			ip, _ = netip.AddrFromSlice(raw)
			if !p.valid(ip) || string(b.Get(addrKey(ip))) != host || (p.busy(ip, now) && p.guards[ip].host != host) {
				return errStorage
			}
		} else {
			last, ok := netip.AddrFromSlice(b.Get(cursor))
			if !ok || (!p.valid(last) && last != p.first.Prev()) {
				return errStorage
			}
			start := p.next(last)
			ip = start
			for {
				expiry, err := deadline(b, ip)
				if err != nil {
					return err
				}
				if !p.busy(ip, now) && expiry <= now.UnixNano() {
					break
				}
				ip = p.next(ip)
				if ip == start {
					return errFull
				}
			}
			ak := addrKey(ip)
			if old := string(b.Get(ak)); old != "" {
				if !bytes.Equal(b.Get(hostKey(old)), ip.AsSlice()) {
					return errStorage
				}
				if err = b.Delete(hostKey(old)); err != nil {
					return err
				}
			}
			if err = b.Put(ak, []byte(host)); err != nil {
				return err
			}
			if s.fault != nil {
				if err = s.fault(); err != nil {
					return err
				}
			}
			if err = b.Put(hk, ip.AsSlice()); err != nil {
				return err
			}
			if err = b.Put(cursor, ip.AsSlice()); err != nil {
				return err
			}
		}
		if ttl > 0 {
			var buf [8]byte
			// Round the reuse barrier up, never the advertised TTL.
			until := time.Now().Add(ttl).Truncate(time.Second).Add(time.Second).UnixNano()
			prev, err := deadline(b, ip)
			if err != nil {
				return err
			}
			if prev >= until {
				return nil
			}
			binary.BigEndian.PutUint64(buf[:], uint64(until))
			return b.Put(untilKey(ip), buf[:])
		}
		return nil
	})
	if err != nil {
		return netip.Addr{}, err
	}
	return ip, nil
}
func (s *cachefileStore) reverse(p *Pool, ip netip.Addr) (string, bool) {
	db, err := s.database()
	if err != nil || !p.valid(ip) {
		return "", false
	}
	var host string
	err = db.View(func(tx *bbolt.Tx) error {
		b, err := s.view(tx)
		if err != nil {
			return err
		}
		if b == nil {
			name, legacy := s.names()
			if current := tx.Bucket(name); current != nil {
				h := current.Get(addrKey(ip))
				if len(h) > 0 && bytes.Equal(current.Get(hostKey(string(h))), ip.AsSlice()) {
					host = string(h)
				}
				return nil
			}
			if old := tx.Bucket(legacy); old != nil {
				h := old.Get(ip.AsSlice())
				if len(h) > 0 && bytes.Equal(old.Get(h), ip.AsSlice()) {
					host = string(h)
				}
			}
			return nil
		}
		h := b.Get(addrKey(ip))
		if len(h) > 0 && bytes.Equal(b.Get(hostKey(string(h))), ip.AsSlice()) {
			host = string(h)
		}
		return nil
	})
	return host, err == nil && host != ""
}
func (s *cachefileStore) reset(p *Pool) error {
	db, err := s.database()
	if err != nil {
		return err
	}
	return db.Update(func(tx *bbolt.Tx) error {
		name, _ := s.names()
		if b := tx.Bucket(name); b != nil {
			if _, err := s.view(tx); err != nil {
				return err
			}
			if err := tx.DeleteBucket(name); err != nil {
				return err
			}
		}
		b, err := tx.CreateBucket(name)
		if err != nil {
			return err
		}
		if err = b.Put(schema, []byte{2}); err != nil {
			return err
		}
		if err = b.Put(subnet, []byte(s.prefix.String())); err != nil {
			return err
		}
		return b.Put(cursor, p.first.Prev().AsSlice())
	})
}
