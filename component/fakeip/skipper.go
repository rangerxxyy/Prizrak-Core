package fakeip

import (
	"fmt"
	"net/netip"

	"github.com/metacubex/mihomo/component/neighbor"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"

	"golang.org/x/exp/slices"
)

const (
	UseFakeIP = "fake-ip"
	UseRealIP = "real-ip"
)

type Skipper struct {
	Rules []C.Rule
	Host  []C.DomainMatcher
	Mode  C.FilterMode
}

func (p *Skipper) describeSource(source netip.Addr) string {
	if slices.ContainsFunc(p.Rules, func(rule C.Rule) bool { return rule.RuleType() == C.SrcMAC }) {
		if hardware, found := neighbor.Lookup(source); found {
			return fmt.Sprintf("%s (%s)", source, hardware)
		}
	}
	return source.String()
}

// ShouldSkipped return if domain should be skipped
func (p *Skipper) ShouldSkipped(domain string, source netip.Addr) bool {
	if len(p.Rules) > 0 {
		metadata := &C.Metadata{Host: domain, SrcIP: source}
		for _, rule := range p.Rules {
			if matched, action := rule.Match(metadata, C.RuleMatchHelper{}); matched {
				log.Debugln("[DNS] %s from %s matched %s(%s) -> %s", domain, p.describeSource(source), rule.RuleType(), rule.Payload(), action)
				return action == UseRealIP
			}
		}
		log.Debugln("[DNS] %s from %s matched no rule -> %s", domain, p.describeSource(source), UseFakeIP)
		return false
	}

	should := p.shouldSkipped(domain)
	if p.Mode == C.FilterWhiteList {
		return !should
	}
	return should
}

func (p *Skipper) shouldSkipped(domain string) bool {
	for _, matcher := range p.Host {
		if matcher.MatchDomain(domain) {
			return true
		}
	}
	return false
}
