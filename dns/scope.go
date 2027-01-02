package dns

import (
	"context"
	"encoding/binary"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metacubex/mihomo/component/resolver"
	D "github.com/miekg/dns"
)

// Resolver owns one cache and flight group per configuration and role.
// Select a policy exactly once so key, retry and transport use the same view.
type resolution struct {
	key                     string
	generation              uint64
	matched                 []dnsClient
	onlyFallback, cacheable bool
}
type refreshState struct {
	generation atomic.Uint64
	serial     atomic.Uint64
	mu         sync.Mutex
	active     map[string]struct{}
	hits       [256]uint8
	predictive bool // lab-only until the full policy matrix passes
}

func (r *Resolver) scope(m *D.Msg) resolution {
	s := resolution{generation: r.refresh.generation.Load(), matched: r.matchPolicy(m)}
	s.onlyFallback = len(s.matched) == 0 && isIPRequest(m.Question[0]) && r.shouldOnlyQueryFallback(m)
	// The matched slice is retained by the immutable resolver policy for its lifetime.
	var prefix [18]byte
	binary.BigEndian.PutUint64(prefix[:], s.generation)
	binary.BigEndian.PutUint64(prefix[8:], uint64(reflect.ValueOf(s.matched).Pointer()))
	if s.onlyFallback {
		prefix[16] = 1
	}
	if len(m.Question) == 1 && !m.Response && !m.Truncated && m.Opcode == D.OpcodeQuery && len(m.Answer)+len(m.Ns) == 0 && len(m.Extra) <= 1 {
		ok := len(m.Extra) == 0
		if opt := m.IsEdns0(); opt != nil && opt.Version() == 0 {
			ok = len(opt.Option) == 0
			if len(opt.Option) == 1 {
				_, ok = opt.Option[0].(*D.EDNS0_SUBNET)
			}
		}
		if ok && m.Len() <= 1024 {
			copyMsg := *m
			copyMsg.Id = 0
			copyMsg.Compress = false
			if wire, err := copyMsg.Pack(); err == nil {
				s.key = string(prefix[:]) + string(wire)
				s.cacheable = true
				return s
			}
		}
	}
	// Stateful EDNS options and nonstandard questions cannot share even a flight.
	prefix[17] = 1
	binary.BigEndian.PutUint64(prefix[8:], r.refresh.serial.Add(1))
	s.key = string(prefix[:])
	return s
}
func (r *Resolver) schedule(m *D.Msg, s resolution, remaining time.Duration) {
	g := &r.refresh
	if remaining > 0 && (!g.predictive || remaining > time.Second) {
		return
	}
	g.mu.Lock()
	if remaining > 0 {
		var idx uint8
		for i := range s.key {
			idx = idx*31 + s.key[i]
		}
		if g.hits[idx] < 3 {
			g.hits[idx]++
			g.mu.Unlock()
			return
		}
		g.hits[idx] = 0
	}
	if g.active == nil {
		g.active = make(map[string]struct{})
	}
	if _, busy := g.active[s.key]; busy || len(g.active) >= 4 {
		g.mu.Unlock()
		return
	}
	g.active[s.key] = struct{}{}
	g.mu.Unlock()
	request := m.Copy()
	go func() {
		defer func() { g.mu.Lock(); delete(g.active, s.key); g.mu.Unlock() }()
		if r.scope(request).key != s.key {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), resolver.DefaultDNSTimeout)
		defer cancel()
		_, _ = r.exchangeWithoutCache(ctx, request, s)
	}()
}
