package outbound

import (
	"net/netip"
	"testing"

	C "github.com/metacubex/mihomo/constant"
	M "github.com/metacubex/sing/common/metadata"
)

func TestHysteria2Destination(t *testing.T) {
	for _, tc := range []struct {
		name string
		host string
		ip   netip.Addr
	}{
		{name: "IPv4", ip: netip.MustParseAddr("192.0.2.1")},
		{name: "IPv6", ip: netip.MustParseAddr("2001:db8::1")},
		{name: "mapped", ip: netip.MustParseAddr("::ffff:192.0.2.1")},
		{name: "scoped", ip: netip.MustParseAddr("fe80::1%eth0")},
		{name: "host", host: "example.com"},
		{name: "host-precedence", host: "example.com", ip: netip.MustParseAddr("192.0.2.1")},
		{name: "literal-host", host: "[2001:db8::1]"},
		{name: "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &C.Metadata{Host: tc.host, DstIP: tc.ip, DstPort: 443}
			want := M.ParseSocksaddrHostPort(m.String(), m.DstPort)
			if got := hysteria2Destination(m); got != want {
				t.Fatalf("destination changed: got %#v, want %#v", got, want)
			}
		})
	}
}

var benchmarkHysteria2Destination M.Socksaddr

func BenchmarkHysteria2Destination(b *testing.B) {
	for _, ip := range []string{"192.0.2.1", "2001:db8::1"} {
		m := &C.Metadata{DstIP: netip.MustParseAddr(ip), DstPort: 443}
		b.Run(ip+"/original", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				benchmarkHysteria2Destination = M.ParseSocksaddrHostPort(m.String(), m.DstPort)
			}
		})
		b.Run(ip+"/direct", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				benchmarkHysteria2Destination = hysteria2Destination(m)
			}
		})
	}
}
