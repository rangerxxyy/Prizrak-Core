package dns

import (
	"encoding/binary"
	"net"
	"net/netip"
	"time"

	"github.com/metacubex/mihomo/listener/tproxy"

	D "github.com/miekg/dns"
	"golang.org/x/sys/unix"
)

type packetReader struct {
	D.PacketConnReader
}

func (reader packetReader) ReadUDP(conn *net.UDPConn, timeout time.Duration) ([]byte, *D.SessionUDP, error) {
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, nil, err
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil, nil, err
	}

	header := make([]byte, 2)
	oob := make([]byte, 128)
	var headerLength, oobLength int
	var address unix.Sockaddr
	var receiveErr error
	if err = raw.Read(func(fd uintptr) bool {
		headerLength, oobLength, _, address, receiveErr = unix.Recvmsg(int(fd), header, oob, unix.MSG_PEEK)
		return receiveErr != unix.EAGAIN
	}); err != nil {
		return nil, nil, err
	}

	if receiveErr == nil && headerLength == len(header) {
		var source netip.AddrPort
		switch socket := address.(type) {
		case *unix.SockaddrInet4:
			source = netip.AddrPortFrom(netip.AddrFrom4(socket.Addr), uint16(socket.Port))
		case *unix.SockaddrInet6:
			source = netip.AddrPortFrom(netip.AddrFrom16(socket.Addr), uint16(socket.Port))
		}
		if dscp, err := tproxy.GetDSCP(oob[:oobLength]); err == nil {
			info := packetInfo{destination: parseDestination(oob[:oobLength]), dscp: dscp}
			packets.Set(newPacketKey(source, binary.BigEndian.Uint16(header)), info)
		}
	}

	return reader.PacketConnReader.ReadUDP(conn, timeout)
}

func parseDestination(oob []byte) netip.Addr {
	messages, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return netip.Addr{}
	}
	for _, message := range messages {
		if message.Header.Level == unix.SOL_IP && message.Header.Type == unix.IP_PKTINFO && len(message.Data) >= unix.SizeofInet4Pktinfo {
			return netip.AddrFrom4(*(*[4]byte)(message.Data[8:12]))
		}
		if message.Header.Level == unix.SOL_IPV6 && message.Header.Type == unix.IPV6_PKTINFO && len(message.Data) >= unix.SizeofInet6Pktinfo {
			return netip.AddrFrom16(*(*[16]byte)(message.Data[:16])).Unmap()
		}
	}
	return netip.Addr{}
}

func decoratePackets(reader D.Reader) D.Reader {
	return packetReader{reader.(D.PacketConnReader)}
}
