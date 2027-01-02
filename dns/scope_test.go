package dns

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/fakeip"
	C "github.com/metacubex/mihomo/constant"
	D "github.com/miekg/dns"
)

type countedClient struct {
	n       atomic.Int32
	gate    chan struct{}
	started chan struct{}
}

func (c *countedClient) Address() string  { return "in-process" }
func (c *countedClient) ResetConnection() {}
func (c *countedClient) ExchangeContext(ctx context.Context, q *D.Msg) (*D.Msg, error) {
	c.n.Add(1)
	if c.started != nil {
		c.started <- struct{}{}
	}
	if c.gate != nil {
		select {
		case <-c.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	a := new(D.Msg).SetReply(q)
	a.Answer = []D.RR{&D.A{Hdr: D.RR_Header{Name: q.Question[0].Name, Rrtype: D.TypeA, Class: D.ClassINET, Ttl: 60}, A: net.IPv4(192, 0, 2, 1)}}
	return a, nil
}

type selectable struct{ clients []dnsClient }

func (s *selectable) Match(string) []dnsClient { return s.clients }

func TestScopeIsolation(t *testing.T) {
	c := new(countedClient)
	r := NewResolverFromClient(c)
	q := new(D.Msg).SetQuestion("x.test.", D.TypeA)
	ask := func(query *D.Msg) {
		a, err := r.ExchangeContext(context.Background(), query)
		if err != nil || a.Id != query.Id || len(a.Answer) != 1 {
			t.Fatal(err)
		}
		a.Answer[0].Header().Ttl = 0
	}
	ask(q)
	q.Id++
	ask(q)
	if c.n.Load() != 1 {
		t.Fatal("id")
	}
	q.CheckingDisabled = true
	ask(q)
	q.SetEdns0(1232, true)
	ask(q)
	for i := 1; i < 3; i++ {
		q.IsEdns0().Option = []D.EDNS0{&D.EDNS0_SUBNET{Code: D.EDNS0SUBNET, Family: 1, SourceNetmask: 24, Address: net.IPv4(192, 0, byte(i), 0)}}
		ask(q)
		ask(q)
	}
	if c.n.Load() != 5 {
		t.Fatal("ECS, CD or DO", c.n.Load())
	}
	r.ClearCache()
	ask(q)
	if c.n.Load() != 6 {
		t.Fatal("generation")
	}
	other := new(countedClient)
	p := &selectable{[]dnsClient{other}}
	r.policy = []dnsPolicy{p}
	ask(q)
	ask(q)
	if other.n.Load() != 1 || c.n.Load() != 6 {
		t.Fatal("policy")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.ExchangeContext(ctx, q); err == nil {
		t.Fatal("cancel")
	}
}

func TestRefreshBound(t *testing.T) {
	c := &countedClient{gate: make(chan struct{}), started: make(chan struct{}, 64)}
	r := NewResolverFromClient(c)
	r.refresh.predictive = true
	for i := 0; i < 32; i++ {
		q := new(D.Msg).SetQuestion(fmt.Sprintf("x%d.test.", i), D.TypeA)
		s := r.scope(q)
		for j := 0; j < 12; j++ {
			r.schedule(q, s, time.Millisecond)
		}
	}
	for i := 0; i < 4; i++ {
		select {
		case <-c.started:
		case <-time.After(2 * time.Second):
			t.Fatal("refresh failed")
		}
	}
	close(c.gate)
	deadline := time.Now().Add(2 * time.Second)
	for {
		r.refresh.mu.Lock()
		active := len(r.refresh.active)
		r.refresh.mu.Unlock()
		if active == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("leaked worker")
		}
		time.Sleep(time.Millisecond)
	}
	if c.n.Load() != 4 {
		t.Fatal("refresh fanout", c.n.Load())
	}
}

func TestScopeFlight(t *testing.T) {
	c := &countedClient{gate: make(chan struct{}), started: make(chan struct{}, 64)}
	r := NewResolverFromClient(c)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id uint16) {
			defer wg.Done()
			q := new(D.Msg).SetQuestion("same.test.", D.TypeA)
			q.Id = id
			a, err := r.ExchangeContext(context.Background(), q)
			if err != nil || a.Id != id {
				t.Error("wrong flight owner", id, err)
			}
		}(uint16(i))
	}
	<-c.started
	time.Sleep(10 * time.Millisecond)
	close(c.gate)
	wg.Wait()
	if c.n.Load() != 1 {
		t.Fatal(c.n.Load())
	}
}
func TestFakeExhaustionNoUpstream(t *testing.T) {
	p, err := fakeip.New(fakeip.Options{IPNet: netip.MustParsePrefix("198.18.0.0/29"), Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	c := new(countedClient)
	svc := NewService(NewResolverFromClient(c), NewEnhancer(EnhancerConfig{EnhancedMode: C.DNSFakeIP, FakeIPPool: p, FakeIPTTL: 30, FakeIPSkipper: &fakeip.Skipper{Mode: C.FilterBlackList}}))
	for i := 0; i < 4; i++ {
		q := new(D.Msg).SetQuestion(fmt.Sprintf("node%d.test.", i), D.TypeA)
		a, err := svc.ServeMsg(context.Background(), q)
		if err != nil || i < 3 && len(a.Answer) != 1 || i == 3 && a.Rcode != D.RcodeServerFailure {
			t.Fatal(i, err)
		}
	}
	if c.n.Load() != 0 {
		t.Fatal("unexpected upstream")
	}
}
