package conntrack

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"time"

	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"
)

const (
	messageGet = netlink.HeaderType(unix.NFNL_SUBSYS_CTNETLINK<<8 | 1)

	attributeTupleOriginal = 1
	attributeMark          = 8
	attributeTupleIP       = 1
	attributeTupleProtocol = 2
	attributeSourceIPv4    = 1
	attributeTargetIPv4    = 2
	attributeSourceIPv6    = 3
	attributeTargetIPv6    = 4
	attributeProtocol      = 1
	attributeSourcePort    = 2
	attributeTargetPort    = 3
	sizeofHeader           = 4
)

func query(protocol uint8, source, target netip.AddrPort) (uint32, bool, error) {
	connection, err := netlink.Dial(unix.NETLINK_NETFILTER, nil)
	if err != nil {
		return 0, false, err
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(time.Second)); err != nil {
		return 0, false, err
	}

	family := uint8(unix.AF_INET6)
	sourceType, targetType := uint16(attributeSourceIPv6), uint16(attributeTargetIPv6)
	if source.Addr().Is4() {
		family = unix.AF_INET
		sourceType, targetType = attributeSourceIPv4, attributeTargetIPv4
	}

	encoder := netlink.NewAttributeEncoder()
	encoder.Nested(attributeTupleOriginal, func(tuple *netlink.AttributeEncoder) error {
		tuple.Nested(attributeTupleIP, func(address *netlink.AttributeEncoder) error {
			address.Bytes(sourceType, source.Addr().AsSlice())
			address.Bytes(targetType, target.Addr().AsSlice())
			return nil
		})
		tuple.Nested(attributeTupleProtocol, func(transport *netlink.AttributeEncoder) error {
			transport.Uint8(attributeProtocol, protocol)
			transport.Bytes(attributeSourcePort, binary.BigEndian.AppendUint16(nil, source.Port()))
			transport.Bytes(attributeTargetPort, binary.BigEndian.AppendUint16(nil, target.Port()))
			return nil
		})
		return nil
	})
	attributes, err := encoder.Encode()
	if err != nil {
		return 0, false, err
	}

	messages, err := connection.Execute(netlink.Message{
		Header: netlink.Header{Type: messageGet, Flags: netlink.Request | netlink.Acknowledge},
		Data:   append([]byte{family, unix.NFNETLINK_V0, 0, 0}, attributes...),
	})
	if errors.Is(err, unix.ENOENT) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}

	for _, message := range messages {
		if len(message.Data) < sizeofHeader {
			continue
		}
		decoder, err := netlink.NewAttributeDecoder(message.Data[sizeofHeader:])
		if err != nil {
			return 0, false, err
		}
		for decoder.Next() {
			if decoder.Type() == attributeMark && len(decoder.Bytes()) == 4 {
				return binary.BigEndian.Uint32(decoder.Bytes()), true, nil
			}
		}
		if err := decoder.Err(); err != nil {
			return 0, false, err
		}
	}

	return 0, false, nil
}
