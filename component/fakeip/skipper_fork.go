package fakeip

import (
	"fmt"
	"net/netip"

	"github.com/metacubex/mihomo/component/neighbor"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"

	"golang.org/x/exp/slices"
)

func (p *Skipper) ShouldSkippedClient(metadata *C.Metadata) bool {
	if len(p.Rules) == 0 {
		return p.ShouldSkipped(metadata.Host)
	}
	for _, rule := range p.Rules {
		if matched, action := rule.Match(metadata, C.RuleMatchHelper{}); matched {
			log.Debugln("[DNS] %s from %s matched %s(%s) -> %s", metadata.Host, p.describeSource(metadata.SrcIP), rule.RuleType(), rule.Payload(), action)
			return action == UseRealIP
		}
	}
	log.Debugln("[DNS] %s from %s matched no rule -> %s", metadata.Host, p.describeSource(metadata.SrcIP), UseFakeIP)
	return false
}

func (p *Skipper) describeSource(source netip.Addr) string {
	if slices.ContainsFunc(p.Rules, func(rule C.Rule) bool { return rule.RuleType() == C.SrcMAC }) {
		if hardware, found := neighbor.Lookup(source); found {
			return fmt.Sprintf("%s (%s)", source, hardware)
		}
	}
	return source.String()
}
