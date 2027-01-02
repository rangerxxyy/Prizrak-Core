package fakeip

import (
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/metacubex/bbolt"
	"github.com/metacubex/mihomo/component/profile/cachefile"
)

func diskPool(t *testing.T, path, prefix string, ro bool) (*Pool, *bbolt.DB) {
	t.Helper()
	p, err := New(Options{IPNet: netip.MustParsePrefix(prefix), Size: 1000})
	if err != nil {
		t.Fatal(err)
	}
	db, err := bbolt.Open(path, 0600, &bbolt.Options{ReadOnly: ro, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p.store = newCachefileStore(&cachefile.CacheFile{DB: db}, p.ipnet)
	return p, db
}
func TestRollbackAndRestart(t *testing.T) {
	const prefix = "198.18.0.0/29"
	if path := os.Getenv("PRIZRAK_CHILD_INTERRUPTED_TX"); path != "" {
		p, _ := diskPool(t, path, prefix, false)
		p.store.(*cachefileStore).fault = func() error { os.Exit(29); return nil }
		p.Lookup("new.test")
		t.Fatal("did not exit")
	}
	path := filepath.Join(t.TempDir(), "cache")
	p, db := diskPool(t, path, prefix, false)
	a := p.Lookup(offsetKey)
	p.Lookup(cycleKey)
	last := p.Lookup("c.test")
	if !a.IsValid() || a == last {
		t.Fatal("marker collision")
	}
	p.store.(*cachefileStore).fault = func() error { return syscall.ENOSPC }
	if ip, err := p.LookupTTL("new.test", time.Second); !errors.Is(err, syscall.ENOSPC) || ip.IsValid() {
		t.Fatal(ip, err)
	}
	if h, ok := p.LookBack(a); !ok || h != offsetKey {
		t.Fatal("rollback")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRollbackAndRestart$")
	cmd.Env = append(os.Environ(), "PRIZRAK_CHILD_INTERRUPTED_TX="+path)
	if err := cmd.Run(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 29 {
		t.Fatal(err)
	}
	p, db = diskPool(t, path, prefix, true)
	if h, ok := p.LookBack(a); !ok || h != offsetKey {
		t.Fatal("missing old reverse")
	}
	if ip, err := p.LookupTTL("new.test", time.Second); err == nil || ip.IsValid() {
		t.Fatal("read-only")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if ip := p.Lookup("closed.test"); ip.IsValid() {
		t.Fatal("closed")
	}
	p, _ = diskPool(t, path, prefix, false)
	if p.Lookup(offsetKey) != a || p.Lookup("new.test") != a {
		t.Fatal("wrong cursor or pair after crash")
	}
}
func TestMigrateAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache")
	p, db := diskPool(t, path, "198.18.0.0/24", false)
	old := p.store.(*cachefileStore).cache
	a := netip.MustParseAddr("198.18.0.22")
	inside := netip.MustParseAddr("198.18.0.8")
	old.PutByHost("other.test", inside)
	old.PutByIP(inside, "other.test")
	old.PutByHost("keep.test", a)
	old.PutByIP(a, "keep.test")
	old.PutByHost("broken.test", a)
	if p.Lookup("keep.test") != a {
		t.Fatal("migration")
	}
	if p.Lookup("broken.test") == a {
		t.Fatal("one sided migration")
	}
	b := p.Lookup("other.test")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	next, _ := diskPool(t, path, "198.18.0.0/28", false)
	next.CloneFrom(p)
	if ip := next.Lookup("keep.test"); !next.valid(ip) || ip == a {
		t.Fatal(ip)
	}
	if _, ok := next.LookBack(a); ok {
		t.Fatal("outside prefix")
	}
	if next.Lookup("other.test") != b {
		t.Fatal("overlap")
	}
}
func TestRealLease(t *testing.T) {
	for _, prefix := range []string{"198.18.0.0/29", "fd00::/125"} {
		for _, disk := range []bool{false, true} {
			p, _ := New(Options{IPNet: netip.MustParsePrefix(prefix), Size: 10})
			if disk {
				p, _ = diskPool(t, filepath.Join(t.TempDir(), "cache"), prefix, false)
			}
			a := p.Lookup("a.test")
			release, ok := p.Acquire(a)
			if !ok {
				t.Fatal("acquire")
			}
			for _, h := range []string{"b.test", "c.test"} {
				if _, err := p.LookupTTL(h, time.Minute); err != nil {
					t.Fatal(err)
				}
			}
			if ip, err := p.LookupTTL("overflow.test", time.Second); ip.IsValid() || !errors.Is(err, errFull) {
				t.Fatal(ip, err)
			}
			if h, _ := p.LookBack(a); h != "a.test" {
				t.Fatal("lost pin")
			}
			release()
			release()
			if ip := p.Lookup("next.test"); ip != a {
				t.Fatal(ip)
			}
		}
	}
}
func TestCrossClone(t *testing.T) {
	o := Options{IPNet: netip.MustParsePrefix("198.18.0.0/16"), Size: 32}
	a, _ := New(o)
	b, _ := New(o)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); a.CloneFrom(b) }()
	go func() { defer wg.Done(); b.CloneFrom(a) }()
	wg.Wait()
}
func FuzzPoolPairs(f *testing.F) {
	f.Add([]byte("abcdabcdefgg"))
	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) > 256 {
			return
		}
		p, _ := New(Options{IPNet: netip.MustParsePrefix("198.18.0.0/29"), Size: 3})
		for _, x := range input {
			if x == 0 {
				_ = p.FlushFakeIP()
				continue
			}
			h := string([]byte{'a' + x%26}) + ".test"
			ip := p.Lookup(h)
			if back, ok := p.LookBack(ip); !ok || h != back {
				t.Fatal(ip, h, back)
			}
		}
	})
}

func TestLeaseHitNoWrite(t *testing.T) {
	p, db := diskPool(t, filepath.Join(t.TempDir(), "cache"), "198.18.0.0/29", false)
	ip, err := p.LookupTTL("hot.test", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	id := func() int {
		var v int
		if err := db.View(func(tx *bbolt.Tx) error { v = tx.ID(); return nil }); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := id()
	for i := 0; i < 100; i++ {
		got, err := p.LookupTTL("hot.test", time.Second)
		if err != nil || got != ip {
			t.Fatal(err)
		}
	}
	if id() != before {
		t.Fatal("unexpected write on covered hit")
	}
}
