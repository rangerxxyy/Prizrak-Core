package common

import (
	"net/netip"
	"strconv"

	"github.com/metacubex/mihomo/component/conntrack"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"
)

type SrcMark struct {
	Base
	mark    uint32
	adapter string
}

func (rule *SrcMark) RuleType() C.RuleType {
	return C.SrcMark
}

func (rule *SrcMark) Match(metadata *C.Metadata, helper C.RuleMatchHelper) (bool, string) {
	if !metadata.SrcIP.IsValid() || !metadata.DstIP.IsValid() {
		return false, rule.adapter
	}

	protocol := uint8(6)
	if metadata.NetWork == C.UDP {
		protocol = 17
	}
	source := netip.AddrPortFrom(metadata.SrcIP.Unmap().WithZone(""), metadata.SrcPort)
	target := netip.AddrPortFrom(metadata.DstIP.Unmap().WithZone(""), metadata.DstPort)

	mark, found, err := conntrack.Mark(protocol, source, target)
	if err != nil {
		log.Warnln("[Conntrack] read mark failed: %s", err)
	}

	return found && mark == rule.mark, rule.adapter
}

func (rule *SrcMark) Adapter() string {
	return rule.adapter
}

func (rule *SrcMark) Payload() string {
	return "0x" + strconv.FormatUint(uint64(rule.mark), 16)
}

func NewSrcMark(payload string, adapter string) (*SrcMark, error) {
	mark, err := strconv.ParseUint(payload, 0, 32)
	if err != nil {
		return nil, err
	}
	return &SrcMark{mark: uint32(mark), adapter: adapter}, nil
}

var _ C.Rule = (*SrcMark)(nil)
