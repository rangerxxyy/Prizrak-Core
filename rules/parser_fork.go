package rules

import (
	"fmt"

	C "github.com/metacubex/mihomo/constant"
	RC "github.com/metacubex/mihomo/rules/common"
)

func parseForkRule(tp, payload, target string) (C.Rule, error) {
	switch tp {
	case "SRC-MAC":
		return RC.NewSrcMAC(payload, target)
	case "SRC-MARK":
		return RC.NewSrcMark(payload, target)
	default:
		return nil, fmt.Errorf("unsupported rule type: %s", tp)
	}
}
