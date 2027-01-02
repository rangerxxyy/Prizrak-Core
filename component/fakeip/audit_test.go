//go:build fakeip_audit

package fakeip

import (
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/metacubex/bbolt"
	"github.com/metacubex/mihomo/component/profile/cachefile"
)

func auditPool(t testing.TB, prefix, path string) *Pool {
	t.Helper()
	p, err := New(Options{IPNet: netip.MustParsePrefix(prefix), Size: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if path != "" {
		db, err := bbolt.Open(path, 0600, &bbolt.Options{NoStatistics: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		p.store = newCachefileStore(&cachefile.CacheFile{DB: db}, p.ipnet)
		p.restoreState()
	}
	return p
}

// These assertions describe desired invariants and intentionally fail on r7.
func TestAuditRange(t *testing.T) {
	a := auditPool(t, "198.18.0.0/16", "")
	a.Lookup("old.test")
	b := auditPool(t, "198.19.0.0/16", "")
	b.CloneFrom(a)
	if ip := b.Lookup("old.test"); !b.ipnet.Contains(ip) {
		t.Fatalf("outside new range: %v", ip)
	}
}
func TestAuditMarker(t *testing.T) {
	p := auditPool(t, "198.18.0.0/16", filepath.Join(t.TempDir(), "cache"))
	p.Lookup("one.test")
	ip := p.Lookup(offsetKey)
	if h, ok := p.LookBack(ip); !ok || h != offsetKey {
		t.Fatalf("metadata returned as DNS address %v, reverse=%q", ip, h)
	}
}
func TestAuditRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache")
	const prefix = "198.18.0.0/29"
	var ip netip.Addr
	t.Run("before", func(t *testing.T) {
		p := auditPool(t, prefix, path)
		p.Lookup("a.test")
		p.Lookup("b.test")
		ip = p.Lookup("c.test")
	}) // Close DB only, omit StoreState as in an unclean application exit.
	p := auditPool(t, prefix, path)
	if next := p.Lookup("d.test"); next == ip {
		t.Fatalf("immediately reused %v; oldest was .4", ip)
	}
}

type auditBarrier struct {
	store
	ready, resume chan struct{}
}

func (s *auditBarrier) PutByHost(h string, ip netip.Addr) {
	close(s.ready)
	<-s.resume
	s.store.PutByHost(h, ip)
}
func TestAuditFlush(t *testing.T) {
	p := auditPool(t, "198.18.0.0/16", "")
	s := &auditBarrier{p.store, make(chan struct{}), make(chan struct{})}
	p.store = s
	done := make(chan netip.Addr)
	go func() { done <- p.Lookup("a.test") }()
	<-s.ready
	flushed := make(chan error, 1)
	go func() { flushed <- p.FlushFakeIP() }()
	var err error
	select {
	case err = <-flushed:
		close(s.resume)
	case <-time.After(time.Second):
		close(s.resume)
		err = <-flushed
	}
	ip := <-done
	if err != nil {
		t.Fatal(err)
	}
	_, forward := p.store.GetByHost("a.test")
	_, reverse := p.LookBack(ip)
	if forward != reverse {
		t.Fatalf("forward=%v reverse=%v", forward, reverse)
	}
}
func BenchmarkAuditMixed(b *testing.B) {
	p := auditPool(b, "198.18.0.0/16", "")
	names := make([]string, 1024)
	for i := range names {
		names[i] = fmt.Sprintf("n%d.test", i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			k := i % 128
			if i%5 == 0 {
				k = i % len(names)
			}
			p.LookBack(p.Lookup(names[k]))
			i++
		}
	})
}

// Compare only the two index writes, without allocation, cleanup or reservation.
func BenchmarkAuditPair(b *testing.B) {
	for _, mode := range []string{"split", "atomic"} {
		b.Run(mode, func(b *testing.B) {
			p := auditPool(b, "198.18.0.0/16", filepath.Join(b.TempDir(), "cache"))
			c := p.store.(*cachefileStore).cache
			ip := p.first
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				h := fmt.Sprintf("n%d.test", i)
				if mode == "split" {
					c.PutByIP(ip, h)
					c.PutByHost(h, ip)
				} else {
					err := c.DB.Batch(func(tx *bbolt.Tx) error {
						bucket, err := tx.CreateBucketIfNotExists([]byte("fakeip"))
						if err != nil {
							return err
						}
						if err = bucket.Put(ip.AsSlice(), []byte(h)); err != nil {
							return err
						}
						return bucket.Put([]byte(h), ip.AsSlice())
					})
					if err != nil {
						b.Fatal(err)
					}
				}
				ip = ip.Next()
			}
			b.StopTimer()
			if h, ok := c.GetByIP(ip.Prev()); !ok || h != fmt.Sprintf("n%d.test", b.N-1) {
				b.Fatal("reverse")
			}
			if a, ok := c.GetByHost(fmt.Sprintf("n%d.test", b.N-1)); !ok || a != ip.Prev() {
				b.Fatal("forward")
			}
		})
	}
}

func TestAuditCrash(t *testing.T) {
	const prefix = "198.18.0.0/16"
	if path := os.Getenv("PRIZRAK_AUDIT_CHILD_DB"); path != "" {
		p := auditPool(t, prefix, path)
		p.Lookup("a.test")
		os.Exit(23)
	}
	path := filepath.Join(t.TempDir(), "cache")
	cmd := exec.Command(os.Args[0], "-test.run=^TestAuditCrash$")
	cmd.Env = append(os.Environ(), "PRIZRAK_AUDIT_CHILD_DB="+path)
	if err := cmd.Run(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 23 {
		t.Fatalf("child: %v", err)
	}
	p := auditPool(t, prefix, path)
	if h, ok := p.LookBack(p.first); !ok || h != "a.test" {
		t.Fatal("reverse lost")
	}
	if p.Lookup("a.test") != p.first || p.Lookup("b.test") == p.first {
		t.Fatal("recovery failed")
	}
}
func TestAuditConcurrent(t *testing.T) {
	p := auditPool(t, "198.18.0.0/16", "")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			p.Lookup(fmt.Sprintf("n%d.test", i))
		}
	}()
	for i := 0; i < 1000; i++ {
		if err := p.FlushFakeIP(); err != nil {
			t.Fatal(err)
		}
	}
	<-done
}
func TestAuditUnavailable(t *testing.T) {
	p := auditPool(t, "198.18.0.0/16", "")
	p.store = newCachefileStore(&cachefile.CacheFile{}, p.ipnet)
	ip := p.Lookup("a.test")
	if _, ok := p.LookBack(ip); ip.IsValid() && !ok {
		t.Fatalf("unrecoverable address %v", ip)
	}
}

// Sequential trace, no wrap. A change of offset identifies a miss.
func TestAuditTrace(t *testing.T) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	pools := make([]*Pool, 32)
	for j := range pools {
		p := auditPool(t, "198.18.0.0/16", "")
		pools[j] = p
		for i := 0; i < 1000; i++ {
			p.Lookup(fmt.Sprintf("node-%d.test", i))
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(pools)
	t.Logf("heap delta/pool=%d bytes", (int64(after.HeapAlloc)-int64(before.HeapAlloc))/32)
	p := auditPool(t, "198.18.0.0/16", "")
	hits := 0
	for i := 0; i < 100000; i++ {
		k := i % 128
		if i%5 == 0 {
			k = 128 + i/5
		}
		prev := p.offset
		ip := p.Lookup(fmt.Sprintf("node-%d.test", k))
		if prev == p.offset {
			hits++
		}
		if h, ok := p.LookBack(ip); !ok || h != fmt.Sprintf("node-%d.test", k) {
			t.Fatal(i)
		}
	}
	t.Logf("hits=%d/100000", hits)
}
