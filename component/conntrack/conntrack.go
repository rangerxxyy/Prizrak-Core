package conntrack

import (
	"net/netip"

	"github.com/metacubex/mihomo/common/lru"
)

type connection struct {
	protocol uint8
	source   netip.AddrPort
	target   netip.AddrPort
}

type result struct {
	mark  uint32
	found bool
}

var cache = lru.New(lru.WithSize[connection, result](1024), lru.WithAge[connection, result](1))

func Mark(protocol uint8, source, target netip.AddrPort) (uint32, bool, error) {
	key := connection{protocol, source, target}
	if cached, ok := cache.Get(key); ok {
		return cached.mark, cached.found, nil
	}
	mark, found, err := query(protocol, source, target)
	if err == nil && !found {
		mark, found, err = query(protocol, target, source)
	}
	if err == nil {
		cache.Set(key, result{mark, found})
	}
	return mark, found, err
}
