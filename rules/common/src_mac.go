package common

import (
	"bytes"
	"net"

	"github.com/metacubex/mihomo/component/neighbor"
	C "github.com/metacubex/mihomo/constant"
)

type SrcMAC struct {
	Base
	hardware net.HardwareAddr
	adapter  string
}

func (rule *SrcMAC) RuleType() C.RuleType {
	return C.SrcMAC
}

func (rule *SrcMAC) Match(metadata *C.Metadata, helper C.RuleMatchHelper) (bool, string) {
	if !metadata.SrcIP.IsValid() {
		return false, rule.adapter
	}
	hardware, found := neighbor.Lookup(metadata.SrcIP)
	return found && bytes.Equal(hardware, rule.hardware), rule.adapter
}

func (rule *SrcMAC) Adapter() string {
	return rule.adapter
}

func (rule *SrcMAC) Payload() string {
	return rule.hardware.String()
}

func NewSrcMAC(payload string, adapter string) (*SrcMAC, error) {
	hardware, err := net.ParseMAC(payload)
	if err != nil {
		return nil, err
	}
	return &SrcMAC{hardware: hardware, adapter: adapter}, nil
}

var _ C.Rule = (*SrcMAC)(nil)
