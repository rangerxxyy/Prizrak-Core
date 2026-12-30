package dns

import (
	"context"
	"net"
	"net/netip"

	"github.com/metacubex/mihomo/common/sockopt"
	"github.com/metacubex/mihomo/component/resolver"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"

	D "github.com/miekg/dns"
)

func newUDPServer(addr string, packetConn net.PacketConn, handler D.Handler) *D.Server {
	udpServer := &D.Server{Addr: addr, PacketConn: packetConn, Handler: handler}
	if conn, ok := packetConn.(*net.UDPConn); ok {
		if err := sockopt.RecvDSCP(conn); err != nil {
			log.Warnln("Failed to receive DSCP: %s", err)
		} else {
			udpServer.DecorateReader = decoratePackets
		}
	}
	return udpServer
}

func clientContext(writer D.ResponseWriter, request *D.Msg, isUDP bool) context.Context {
	source, _ := netip.ParseAddrPort(writer.RemoteAddr().String())
	destination, _ := netip.ParseAddrPort(writer.LocalAddr().String())
	client := resolver.Client{Source: source, Destination: destination, UDP: isUDP}
	if isUDP {
		if info, ok := packets.Get(newPacketKey(source, request.Id)); ok {
			client.Destination = netip.AddrPortFrom(info.destination, destination.Port())
			client.DSCP = info.dscp
		}
	}
	return resolver.WithClient(context.Background(), client)
}

func clientMetadata(ctx context.Context, host string) *C.Metadata {
	client := resolver.ClientFrom(ctx)
	metadata := &C.Metadata{
		NetWork: C.TCP,
		Host:    host,
		SrcIP:   client.Source.Addr(),
		SrcPort: client.Source.Port(),
		DstIP:   client.Destination.Addr(),
		DstPort: client.Destination.Port(),
		DSCP:    client.DSCP,
	}
	if client.UDP {
		metadata.NetWork = C.UDP
	}
	return metadata
}
