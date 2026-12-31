//go:build !linux

package conntrack

import (
	"errors"
	"net/netip"
)

func query(protocol uint8, source, target netip.AddrPort) (uint32, bool, error) {
	return 0, false, errors.New("conntrack is only supported on Linux")
}
