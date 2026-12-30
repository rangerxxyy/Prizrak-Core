package dns

import (
	"net/netip"

	"github.com/metacubex/mihomo/common/lru"
)

type packetKey struct {
	source netip.AddrPort
	id     uint16
}

type packetInfo struct {
	destination netip.Addr
	dscp        uint8
}

var packets = lru.New(lru.WithSize[packetKey, packetInfo](1024))

func newPacketKey(source netip.AddrPort, id uint16) packetKey {
	return packetKey{netip.AddrPortFrom(source.Addr().Unmap().WithZone(""), source.Port()), id}
}
