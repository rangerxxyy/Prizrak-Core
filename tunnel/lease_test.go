package tunnel

import (
	"net/netip"
	"testing"

	"github.com/metacubex/mihomo/component/fakeip"
	"github.com/metacubex/mihomo/component/resolver"
	C "github.com/metacubex/mihomo/constant"
)

type testMapper struct {
	resolver.Enhancer
	p *fakeip.Pool
}

func (m testMapper) IsFakeIP(ip netip.Addr) bool          { return m.p.IPNet().Contains(ip) }
func (m testMapper) Acquire(ip netip.Addr) (func(), bool) { return m.p.Acquire(ip) }

type testSender struct {
	C.PacketSender
	closes int
}

func (s *testSender) Close() { s.closes++ }
func TestNATPins(t *testing.T) {
	old := resolver.HostMapper()
	defer resolver.SetHostMapper(old)
	opts := fakeip.Options{IPNet: netip.MustParsePrefix("198.18.0.0/29"), Size: 3}
	p, _ := fakeip.New(opts)
	resolver.SetHostMapper(testMapper{p: p})
	a := p.Lookup("a.test")
	b := p.Lookup("b.test")
	raw := new(testSender)
	s := &pinnedSender{PacketSender: raw}
	if !s.retain(a) || !s.retain(a) || !s.retain(b) || len(s.pins) != 2 {
		t.Fatal("retain")
	}
	q, _ := fakeip.New(opts)
	q.CloneFrom(p)
	resolver.SetHostMapper(testMapper{p: q})
	q.Lookup("c.test")
	if next := q.Lookup("d.test"); next == a || next == b {
		t.Fatal("early reuse")
	}
	s.Close()
	s.Close()
	if raw.closes != 1 || q.Lookup("e.test") != a {
		t.Fatal("release")
	}
}
