package adapter

import (
	"testing"
	"time"

	"github.com/metacubex/mihomo/common/atomic"
	"github.com/metacubex/mihomo/common/queue"
	C "github.com/metacubex/mihomo/constant"
)

func historyFixture() *Proxy {
	p := NewProxy(nil)
	s := &internalProxyState{alive: atomic.NewBool(true), history: queue.New[C.DelayHistory](10)}
	for i := 1; i <= 10; i++ {
		h := C.DelayHistory{Delay: uint16(i)}
		p.history.Put(h)
		s.history.Put(h)
	}
	p.extra.Store("test", s)
	return p
}

func TestSampledDelayExpiry(t *testing.T) {
	const url = "https://test.invalid/"
	prof := profile(url, "", "HEAD")
	prof.Sampling = 2
	usePing(t, prof)
	p := NewProxy(nil)
	s := &internalProxyState{alive: atomic.NewBool(true), history: queue.New[C.DelayHistory](10)}
	now := time.Now()
	s.history.Put(C.DelayHistory{Time: now.Add(-2 * prof.Window()), Delay: 35})
	s.history.Put(C.DelayHistory{Time: now})
	p.extra.Store(url, s)
	if p.AliveForTestUrl(url) || p.ExtraDelayHistories()[url].Alive || p.LastDelayForTestUrl(url) != 65535 {
		t.Fatalf("expired success: alive=%v extra=%v delay=%d", p.AliveForTestUrl(url), p.ExtraDelayHistories()[url].Alive, p.LastDelayForTestUrl(url))
	}
}

func TestDelayHistorySnapshot(t *testing.T) {
	empty := NewProxy(nil)
	if empty.DelayHistory() == nil || empty.DelayHistoryForTestUrl("absent") == nil {
		t.Fatal("empty history must encode as []")
	}
	p := historyFixture()
	p.DelayHistory()[0].Delay = 99
	p.DelayHistoryForTestUrl("test")[0].Delay = 99
	p.ExtraDelayHistories()["test"].History[0].Delay = 99
	if p.DelayHistory()[0].Delay != 1 || p.DelayHistoryForTestUrl("test")[0].Delay != 1 {
		t.Fatal("exposed internal history")
	}
	if n := testing.AllocsPerRun(100, func() { _ = p.DelayHistory() }); n > 1 {
		t.Fatalf("one copy expected, got %v allocations", n)
	}
}

func BenchmarkDelaySnapshots(b *testing.B) {
	p := historyFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = p.DelayHistory()
		_ = p.DelayHistoryForTestUrl("test")
		_ = p.ExtraDelayHistories()
	}
}
