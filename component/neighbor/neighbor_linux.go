package neighbor

import (
	"net"
	"net/netip"

	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"
)

func load() (map[netip.Addr]net.HardwareAddr, error) {
	connection, err := netlink.Dial(unix.NETLINK_ROUTE, nil)
	if err != nil {
		return nil, err
	}
	defer connection.Close()

	messages, err := connection.Execute(netlink.Message{
		Header: netlink.Header{
			Type:  unix.RTM_GETNEIGH,
			Flags: netlink.Request | netlink.Dump,
		},
		Data: make([]byte, unix.SizeofNdMsg),
	})
	if err != nil {
		return nil, err
	}

	table := make(map[netip.Addr]net.HardwareAddr, len(messages))
	for _, message := range messages {
		if len(message.Data) < unix.SizeofNdMsg {
			continue
		}
		decoder, err := netlink.NewAttributeDecoder(message.Data[unix.SizeofNdMsg:])
		if err != nil {
			return nil, err
		}
		var address netip.Addr
		var hardware net.HardwareAddr
		for decoder.Next() {
			switch decoder.Type() {
			case unix.NDA_DST:
				address, _ = netip.AddrFromSlice(decoder.Bytes())
			case unix.NDA_LLADDR:
				hardware = decoder.Bytes()
			}
		}
		if err := decoder.Err(); err != nil {
			return nil, err
		}
		if address.IsValid() && len(hardware) > 0 {
			table[address] = hardware
		}
	}

	return table, nil
}
