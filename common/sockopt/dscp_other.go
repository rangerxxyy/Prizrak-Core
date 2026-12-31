//go:build !linux

package sockopt

import (
	"errors"
	"net"
)

func RecvDSCP(conn *net.UDPConn) error {
	return errors.New("DSCP is only supported on Linux")
}
