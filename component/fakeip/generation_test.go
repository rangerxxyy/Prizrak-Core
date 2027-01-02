package fakeip

import (
	"fmt"
	"net/netip"
	"sync"
	"testing"
)

func TestGenerationAndFlush(t *testing.T) {
	a, err := New(Options{IPNet: netip.MustParsePrefix("198.18.0.0/16"), Size: 32})
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(Options{IPNet: netip.MustParsePrefix("198.19.0.0/16"), Size: 32})
	if err != nil {
		t.Fatal(err)
	}
	a.Lookup("old.test")
	b.CloneFrom(a)
	if !b.ipnet.Contains(b.Lookup("old.test")) {
		t.Fatal("range")
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			b.Lookup(fmt.Sprintf("host%d.test", i%16))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			if err := b.FlushFakeIP(); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
	for i := 0; i < 16; i++ {
		h := fmt.Sprintf("host%d.test", i)
		if got, ok := b.LookBack(b.Lookup(h)); !ok || got != h {
			t.Fatal(h, got)
		}
	}
}

// Offline model only. One lock protects both indexes. Old generation slots
// stay occupied until both the lease and all acquired references are gone.
type lease struct {
	name             string
	gen, until, refs int
	ip               netip.Addr
}
type leaseID struct {
	name string
	gen  int
}
type leaseModel struct {
	sync.Mutex
	slots   []lease
	forward map[leaseID]int
	cursor  int
}

func (m *leaseModel) issue(k leaseID, now, ttl int) (netip.Addr, bool) {
	m.Lock()
	defer m.Unlock()
	if i, ok := m.forward[k]; ok {
		s := &m.slots[i]
		if s.until < now+ttl {
			s.until = now + ttl
		}
		return s.ip, true
	}
	for j := 0; j < len(m.slots); j++ {
		i := m.cursor
		m.cursor = (i + 1) % len(m.slots)
		s := &m.slots[i]
		if s.refs != 0 || s.until > now {
			continue
		}
		delete(m.forward, leaseID{s.name, s.gen})
		s.name, s.gen, s.until = k.name, k.gen, now+ttl
		m.forward[k] = i
		return s.ip, true
	}
	return netip.Addr{}, false
}
func (m *leaseModel) acquire(k leaseID, ip netip.Addr) func() {
	m.Lock()
	defer m.Unlock()
	i, ok := m.forward[k]
	if !ok || m.slots[i].ip != ip {
		return nil
	}
	s := &m.slots[i]
	s.refs++
	var once sync.Once
	return func() { once.Do(func() { m.Lock(); defer m.Unlock(); s.refs-- }) }
}
func TestLeasePressureModel(t *testing.T) {
	for _, base := range []string{"198.18.0.4", "fd00::4"} {
		first := netip.MustParseAddr(base)
		m := leaseModel{slots: []lease{{ip: first}, {ip: first.Next()}, {ip: first.Next().Next()}}, forward: make(map[leaseID]int)}
		k := leaseID{"a.test", 1}
		ip, _ := m.issue(k, 0, 10)
		release := m.acquire(k, ip)
		if release == nil {
			t.Fatal("pin")
		}
		m.issue(leaseID{"b.test", 1}, 0, 20)
		m.issue(leaseID{"c.test", 1}, 0, 20)
		next := leaseID{"a.test", 2}
		if _, ok := m.issue(next, 11, 10); ok {
			t.Fatal("reused active")
		}
		release()
		release()
		if _, ok := m.issue(next, 12, 10); !ok {
			t.Fatal("no progress")
		}
		if m.acquire(k, ip) != nil {
			t.Fatal("old generation")
		}
		for key, i := range m.forward {
			if s := m.slots[i]; s.name != key.name || s.gen != key.gen {
				t.Fatal("split indexes")
			}
		}
	}
}
