//go:build !linux

package neighbor

import (
	"errors"
	"net"
	"net/netip"
)

func load() (map[netip.Addr]net.HardwareAddr, error) {
	return nil, errors.New("neighbor table is only supported on Linux")
}
