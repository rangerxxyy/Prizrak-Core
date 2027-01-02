package fakeip

import (
	"errors"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/component/profile/cachefile"

	"go4.org/netipx"
)

const (
	offsetKey = "key-offset-fake-ip"
	cycleKey  = "key-cycle-fake-ip"
)

type store interface {
	GetByHost(host string) (netip.Addr, bool)
	PutByHost(host string, ip netip.Addr)
	GetByIP(ip netip.Addr) (string, bool)
	PutByIP(ip netip.Addr, host string)
	DelByIP(ip netip.Addr)
	Exist(ip netip.Addr) bool
	CloneTo(store)
	FlushFakeIP() error
}

// Pool is an implementation about fake ip generator without storage
type Pool struct {
	gateway netip.Addr
	first   netip.Addr
	last    netip.Addr
	offset  netip.Addr

	mux     sync.Mutex
	ipnet   netip.Prefix
	store   store
	retired bool
	limit   int
	guards  map[netip.Addr]*reservation
	byName  map[string]*reservation
}

// Lookup returns an invalid address on failure. DNS uses LookupTTL for errors.
func (p *Pool) Lookup(host string) netip.Addr { ip, _ := p.lookup(host, 0); return ip }
func (p *Pool) lookup(host string, ttl time.Duration) (netip.Addr, error) {
	host = strings.ToLower(host)
	p.mux.Lock()
	defer p.mux.Unlock()
	if p.retired || host == "" || ttl < 0 {
		return netip.Addr{}, errStorage
	}
	now := time.Now()
	if s, ok := p.store.(*cachefileStore); ok {
		if l := p.byName[host]; l != nil && p.valid(l.ip) && p.busy(l.ip, now) {
			if h, ok := s.reverse(p, l.ip); !ok || h != host {
				return netip.Addr{}, errStorage
			}
		}
		return s.resolve(p, host, ttl)
	}
	if l := p.byName[host]; l != nil && p.valid(l.ip) && p.busy(l.ip, now) {
		p.guard(host, l.ip, now.Add(ttl))
		return l.ip, nil
	}
	if ttl > 0 && len(p.guards) >= p.limit {
		p.sweep(now)
		if len(p.guards) >= p.limit {
			return netip.Addr{}, errFull
		}
	}
	ip, ok := p.store.GetByHost(host)
	if !ok {
		ip = p.next(p.offset)
		start := ip
		for p.busy(ip, now) {
			ip = p.next(ip)
			if ip == start {
				return netip.Addr{}, errFull
			}
		}
		p.offset = ip
		if p.store.Exist(ip) {
			p.store.DelByIP(ip)
		}
		p.store.PutByIP(ip, host)
		p.store.PutByHost(host, ip)
	}
	if ttl > 0 {
		p.guard(host, ip, now.Add(ttl))
	}
	return ip, nil
}

// LookBack return host with the fake ip
func (p *Pool) LookBack(ip netip.Addr) (string, bool) {
	p.mux.Lock()
	defer p.mux.Unlock()

	return p.lookupIP(ip)
}

// Exist returns if given ip exists in fake-ip pool
func (p *Pool) Exist(ip netip.Addr) bool {
	p.mux.Lock()
	defer p.mux.Unlock()

	_, ok := p.lookupIP(ip)
	return ok
}

// Gateway return gateway ip
func (p *Pool) Gateway() netip.Addr {
	return p.gateway
}

// Broadcast return the last ip
func (p *Pool) Broadcast() netip.Addr {
	return p.last
}

// IPNet return raw ipnet
func (p *Pool) IPNet() netip.Prefix {
	return p.ipnet
}

var transfer sync.Mutex

// CloneFrom is used at generation handoff. A single transfer lock also
// prevents reciprocal clone calls from acquiring mutexes in opposite order.
func (p *Pool) CloneFrom(o *Pool) {
	if p == o {
		return
	}
	transfer.Lock()
	defer transfer.Unlock()
	o.mux.Lock()
	defer o.mux.Unlock()
	p.mux.Lock()
	defer p.mux.Unlock()
	if o.retired || p.retired {
		return
	}
	o.retired = true
	o.sweep(time.Now())
	p.guards, p.byName = o.guards, o.byName
	o.guards = make(map[netip.Addr]*reservation)
	o.byName = make(map[string]*reservation)
	if o.first != p.first || o.last != p.last {
		return
	}
	o.store.CloneTo(p.store)
	p.offset = o.offset
}
func (p *Pool) FlushFakeIP() error {
	p.mux.Lock()
	defer p.mux.Unlock()
	if p.retired {
		return errStorage
	}
	var err error
	if s, ok := p.store.(*cachefileStore); ok {
		p.sweep(time.Now())
		if len(p.guards) > 0 {
			return errFull
		}
		err = s.reset(p)
	} else {
		err = p.store.FlushFakeIP()
	}
	if err == nil {
		p.offset = p.first.Prev()
		p.sweep(time.Now())
	}
	return err
}

// v2 commits the exact cursor together with both mappings on every allocation.
func (p *Pool) StoreState()   {}
func (p *Pool) restoreState() {}

type Options struct {
	IPNet netip.Prefix

	// Size sets the maximum number of entries in memory
	// and does not work if Persistence is true
	Size int

	// Persistence will save the data to disk.
	// Size will not work and record will be fully stored.
	Persistence bool
}

// New return Pool instance
func New(options Options) (*Pool, error) {
	var (
		hostAddr = options.IPNet.Masked().Addr()
		gateway  = hostAddr.Next()
		first    = gateway.Next().Next().Next() // default start with 198.18.0.4
		last     = netipx.PrefixLastIP(options.IPNet)
	)

	if !options.IPNet.IsValid() || !first.IsValid() || !first.Less(last) {
		return nil, errors.New("ipnet don't have valid ip")
	}

	pool := &Pool{
		gateway: gateway,
		first:   first,
		last:    last,
		offset:  first.Prev(),
		guards:  make(map[netip.Addr]*reservation),
		byName:  make(map[string]*reservation),
		limit:   options.Size,
		ipnet:   options.IPNet,
	}
	if pool.limit <= 0 || options.Persistence {
		pool.limit = 65536
	}
	if options.Persistence {
		pool.store = newCachefileStore(cachefile.Cache(), options.IPNet)
	} else {
		pool.store = newMemoryStore(options.Size)
	}

	pool.restoreState()

	return pool, nil
}
