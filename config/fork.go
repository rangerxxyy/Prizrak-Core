package config

import C "github.com/metacubex/mihomo/constant"

func isSourceRule(ruleType C.RuleType) bool {
	switch ruleType {
	case C.SrcMAC, C.SrcMark, C.SrcIPCIDR, C.DSCP:
		return true
	default:
		return false
	}
}
