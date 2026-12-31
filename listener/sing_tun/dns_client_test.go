package sing_tun

import (
	"context"
	"net/netip"
	"testing"

	"github.com/metacubex/mihomo/component/resolver"
	M "github.com/metacubex/sing/common/metadata"
)

func TestDNSClientContext(t *testing.T) {
	src := netip.MustParseAddrPort("192.0.2.1:41234")
	for _, udp := range []bool{false, true} {
		for _, dst := range []string{"192.0.2.53:53", "192.0.2.54:5353"} {
			target := netip.MustParseAddrPort(dst)
			parent := resolver.WithClient(context.Background(), resolver.Client{DSCP: 46})
			ctx := dnsClientContext(parent, M.SocksaddrFromNetIP(src), M.SocksaddrFromNetIP(target), udp)
			got := resolver.ClientFrom(ctx)
			if got.Source != src || got.Destination != target || got.UDP != udp || got.DSCP != 46 {
				t.Errorf("want %v -> %v UDP=%v, got %+v", src, target, udp, got)
			}
		}
	}
}
