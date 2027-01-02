//go:build fakeip_audit

package dns

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/fakeip"
	C "github.com/metacubex/mihomo/constant"
	icontext "github.com/metacubex/mihomo/context"
	D "github.com/miekg/dns"
)

func BenchmarkAuditDNS(b *testing.B) {
	for _, q := range []uint16{D.TypeA, D.TypeAAAA} {
		b.Run(D.TypeToString[q], func(b *testing.B) {
			pool := func(prefix string) *fakeip.Pool {
				p, err := fakeip.New(fakeip.Options{IPNet: netip.MustParsePrefix(prefix), Size: 1000})
				if err != nil {
					b.Fatal(err)
				}
				return p
			}
			h := withFakeIP(&fakeip.Skipper{Mode: C.FilterBlackList}, pool("198.18.0.0/16"), pool("fd00::/64"), 1)(func(*icontext.DNSContext, *D.Msg) (*D.Msg, error) { panic("unexpected upstream") })
			req := make([]*D.Msg, 512)
			for i := range req {
				req[i] = new(D.Msg).SetQuestion(fmt.Sprintf("host%d.test.", i), q)
				m, err := h(icontext.NewDNSContext(context.Background()), req[i])
				if err != nil || len(m.Answer) != 1 || m.Answer[0].Header().Rrtype != q {
					b.Fatal("bad answer")
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				i := 0
				for pb.Next() {
					_, err := h(icontext.NewDNSContext(context.Background()), req[i%len(req)])
					if err != nil {
						b.Error(err)
						return
					}
					i++
				}
			})
			b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "queries/s")
		})
	}
}

func TestAuditLoopback(t *testing.T) {
	p, err := fakeip.New(fakeip.Options{IPNet: netip.MustParsePrefix("198.18.0.0/16"), Size: 1000})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	s.SetService(NewService(nil, NewEnhancer(EnhancerConfig{EnhancedMode: C.DNSFakeIP, FakeIPPool: p, FakeIPSkipper: &fakeip.Skipper{Mode: C.FilterBlackList}})))
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	server := newUDPServer(pc.LocalAddr().String(), pc, s.UDPHandler())
	started := make(chan struct{})
	server.NotifyStartedFunc = func() { close(started) }
	stopped := make(chan error, 1)
	go func() { stopped <- server.ActivateAndServe() }()
	select {
	case <-started:
	case err := <-stopped:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("start timeout")
	}
	defer server.Shutdown()
	client := &D.Client{Net: "udp", Timeout: time.Second}
	conn, err := client.Dial(pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	const n = 10000
	samples := make([]time.Duration, n)
	start := time.Now()
	for i := range samples {
		req := new(D.Msg).SetQuestion(fmt.Sprintf("node-%d.test.", i%512), D.TypeA)
		sent := auditNow()
		a, _, err := client.ExchangeWithConn(req, conn)
		if err != nil || len(a.Answer) != 1 || a.Answer[0].Header().Ttl != 1 {
			t.Fatal(i, err)
		}
		samples[i] = auditNow() - sent
	}
	elapsed := time.Since(start)
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	t.Logf("qps=%.0f p50=%s p95=%s p99=%s", n/elapsed.Seconds(), samples[n/2], samples[n*95/100], samples[n*99/100])
}
