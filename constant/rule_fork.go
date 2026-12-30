package constant

const (
	SrcMAC RuleType = iota + 1000
	SrcMark
)

func forkRuleName(ruleType RuleType) string {
	switch ruleType {
	case SrcMAC:
		return "SrcMAC"
	case SrcMark:
		return "SrcMark"
	default:
		return "Unknown"
	}
}
