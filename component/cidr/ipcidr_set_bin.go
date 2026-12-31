package cidr

import (
	"encoding/binary"
	"errors"
	"io"
	"net/netip"

	"go4.org/netipx"
)

func (ss *IpCidrSet) WriteBin(w io.Writer) (err error) {
	// version
	_, err = w.Write([]byte{1})
	if err != nil {
		return err
	}

	// rr
	err = binary.Write(w, binary.BigEndian, int64(len(ss.rr)))
	if err != nil {
		return err
	}
	for _, r := range ss.rr {
		err = binary.Write(w, binary.BigEndian, r.From().As16())
		if err != nil {
			return err
		}
		err = binary.Write(w, binary.BigEndian, r.To().As16())
		if err != nil {
			return err
		}
	}

	return nil
}

func ReadIpCidrSet(r io.Reader) (ss *IpCidrSet, err error) {
	// version
	version := make([]byte, 1)
	_, err = io.ReadFull(r, version)
	if err != nil {
		return nil, err
	}
	if version[0] != 1 {
		return nil, errors.New("version is invalid")
	}

	ss = NewIpCidrSet()
	var length int64

	// rr
	err = binary.Read(r, binary.BigEndian, &length)
	if err != nil {
		return nil, err
	}
	if length < 1 {
		return nil, errors.New("length is invalid")
	}
	ss.rr = make([]netipx.IPRange, length)
	// Each range is two consecutive 16-byte addresses, already in network order.
	var block [4096]byte
	for i := 0; i < len(ss.rr); {
		n := len(ss.rr) - i
		if n > len(block)/32 {
			n = len(block) / 32
		}
		if _, err = io.ReadFull(r, block[:32*n]); err != nil {
			return nil, err
		}
		for j := 0; j < n; j++ {
			pair := block[j*32 : (j+1)*32]
			from := netip.AddrFrom16([16]byte(pair[:16])).Unmap()
			to := netip.AddrFrom16([16]byte(pair[16:])).Unmap()
			ss.rr[i+j] = netipx.IPRangeFrom(from, to)
		}
		i += n
	}

	return ss, nil
}
