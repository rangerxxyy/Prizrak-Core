package fakeip

import (
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// All map and deadline changes are serialized by the owning pool. References
// outlive a generation and are released without taking the old pool lock.
type reservation struct {
	host  string
	ip    netip.Addr
	until time.Time
	refs  atomic.Int64
}

func (p *Pool) busy(ip netip.Addr, now time.Time) bool {
	l := p.guards[ip]
	if l == nil {
		return false
	}
	if l.refs.Load() > 0 || l.until.After(now) {
		return true
	}
	delete(p.guards, ip)
	if p.byName[l.host] == l {
		delete(p.byName, l.host)
	}
	return false
}
func (p *Pool) guard(host string, ip netip.Addr, until time.Time) *reservation {
	l := p.guards[ip]
	if l == nil {
		l = &reservation{host: host, ip: ip}
		p.guards[ip] = l
		p.byName[host] = l
	}
	if until.After(l.until) {
		l.until = until
	}
	return l
}
func (p *Pool) sweep(now time.Time) {
	for ip := range p.guards {
		p.busy(ip, now)
	}
}
func (p *Pool) lookupIP(ip netip.Addr) (string, bool) {
	if !p.valid(ip) {
		return "", false
	}
	if p.busy(ip, time.Now()) {
		return p.guards[ip].host, true
	}
	if s, ok := p.store.(*cachefileStore); ok {
		return s.reverse(p, ip)
	}
	return p.store.GetByIP(ip)
}

// Acquire protects an address until the TCP relay or UDP NAT session closes.
func (p *Pool) Acquire(ip netip.Addr) (func(), bool) {
	p.mux.Lock()
	defer p.mux.Unlock()
	if p.retired {
		return nil, false
	}
	h, ok := p.lookupIP(ip)
	if !ok {
		return nil, false
	}
	if len(p.guards) >= p.limit && p.guards[ip] == nil {
		p.sweep(time.Now())
		if len(p.guards) >= p.limit {
			return nil, false
		}
	}
	l := p.guard(h, ip, time.Time{})
	l.refs.Add(1)
	var once sync.Once
	return func() { once.Do(func() { l.refs.Add(-1) }) }, true
}

func (p *Pool) LookupTTL(host string, ttl time.Duration) (netip.Addr, error) {
	return p.lookup(host, ttl)
}
