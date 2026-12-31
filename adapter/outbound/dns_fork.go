package outbound

import (
	"context"
	"net/netip"

	"github.com/metacubex/mihomo/component/resolver"
	C "github.com/metacubex/mihomo/constant"
)

func clientContext(metadata *C.Metadata) context.Context {
	return resolver.WithClient(context.Background(), resolver.Client{
		Source:      metadata.SourceAddrPort(),
		Destination: netip.AddrPortFrom(metadata.DstIP, metadata.DstPort),
		UDP:         metadata.NetWork == C.UDP,
		DSCP:        metadata.DSCP,
	})
}
