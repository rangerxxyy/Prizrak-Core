package sockopt

import (
	"net"

	"golang.org/x/sys/unix"
)

func RecvDSCP(conn *net.UDPConn) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var ipv4Err, ipv6Err error
	if err = raw.Control(func(fd uintptr) {
		ipv4Err = unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_RECVTOS, 1)
		ipv6Err = unix.SetsockoptInt(int(fd), unix.SOL_IPV6, unix.IPV6_RECVTCLASS, 1)
	}); err != nil {
		return err
	}
	if ipv4Err != nil && ipv6Err != nil {
		return ipv4Err
	}
	return nil
}
