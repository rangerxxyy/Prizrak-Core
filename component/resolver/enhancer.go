package resolver

import (
	"net/netip"
	"sync/atomic"
)

var currentMapper atomic.Pointer[Enhancer]

func HostMapper() Enhancer {
	if p := currentMapper.Load(); p != nil {
		return *p
	}
	return nil
}
func SetHostMapper(m Enhancer) { currentMapper.Store(&m) }
func PinFakeIP(ip netip.Addr) (func(), bool) {
	m := HostMapper()
	if m == nil || !m.IsFakeIP(ip) {
		return nil, true
	}
	p, ok := m.(interface {
		Acquire(netip.Addr) (func(), bool)
	})
	if !ok {
		return nil, false
	}
	return p.Acquire(ip)
}

type Enhancer interface {
	FakeIPEnabled() bool
	MappingEnabled() bool
	IsFakeIP(netip.Addr) bool
	IsFakeBroadcastIP(netip.Addr) bool
	IsExistFakeIP(netip.Addr) bool
	FindHostByIP(netip.Addr) (string, bool)
	FlushFakeIP() error
	InsertHostByIP(netip.Addr, string)
	StoreFakePoolState()
}

func FakeIPEnabled() bool {
	if mapper := HostMapper(); mapper != nil {
		return mapper.FakeIPEnabled()
	}

	return false
}

func MappingEnabled() bool {
	if mapper := HostMapper(); mapper != nil {
		return mapper.MappingEnabled()
	}

	return false
}

func IsFakeIP(ip netip.Addr) bool {
	if mapper := HostMapper(); mapper != nil {
		return mapper.IsFakeIP(ip)
	}

	return false
}

func IsFakeBroadcastIP(ip netip.Addr) bool {
	if mapper := HostMapper(); mapper != nil {
		return mapper.IsFakeBroadcastIP(ip)
	}

	return false
}

func IsExistFakeIP(ip netip.Addr) bool {
	if mapper := HostMapper(); mapper != nil {
		return mapper.IsExistFakeIP(ip)
	}

	return false
}

func InsertHostByIP(ip netip.Addr, host string) {
	if mapper := HostMapper(); mapper != nil {
		mapper.InsertHostByIP(ip, host)
	}
}

func FindHostByIP(ip netip.Addr) (string, bool) {
	if mapper := HostMapper(); mapper != nil {
		return mapper.FindHostByIP(ip)
	}

	return "", false
}

func FlushFakeIP() error {
	if mapper := HostMapper(); mapper != nil {
		return mapper.FlushFakeIP()
	}
	return nil
}

func StoreFakePoolState() {
	if mapper := HostMapper(); mapper != nil {
		mapper.StoreFakePoolState()
	}
}
