package provider

import (
	"strings"

	"github.com/yetone/magpie/internal/urlmemo"
)

// ArkFlexTier is the service tier of Volcengine Ark's 在线推理（低优）,
// its Flex online inference: input and output at about half the default
// tier's price, cached input the same, asked in a queue of its own that
// may wait up to 20 minutes (docs.volcengine.com/docs/ark/online-inference-flex,
// 2026-12-03). A request names it as a top-level service_tier on the Chat,
// Responses and Messages APIs.
const ArkFlexTier = "flex"

// ArkFlexAt says whether p's requests on to go to Ark's pay as you go with
// a key, the online inference that serves Flex: ark.<region>.volces.com
// (or BytePlus' ark.<region>.bytepluses.com) at /api/v3, or /api/compatible
// for Messages. The Coding Plan's /api/coding and the Agent Plan's
// /api/plan don't serve it, so a key on either is never asked for it. A
// Volcengine provider at another host (a mirror, a test's fake vendor) is
// judged by its path alone.
func (p *Provider) ArkFlexAt(to Protocol) bool {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() {
		return false
	}
	if to != Chat && to != Responses && to != Anthropic {
		return false
	}
	u, err := urlmemo.Parse(strings.TrimSpace(p.Base(to)))
	if err != nil || u.Host == "" {
		return false
	}
	if !arkHost(u.Host) && p.Preset != "volcengine" {
		return false
	}
	path := strings.TrimRight(u.Path, "/")
	if to == Anthropic {
		return path == "/api/compatible"
	}
	return path == "/api/v3"
}

// arkHost is Ark's online inference host: ark.<region>.volces.com, or
// BytePlus ModelArk's ark.<region>.bytepluses.com.
func arkHost(host string) bool {
	h := HostOf(host)
	return strings.HasPrefix(h, "ark.") && (strings.HasSuffix(h, ".volces.com") || strings.HasSuffix(h, ".bytepluses.com"))
}

// TakesFlex says whether Flex has any effect on p: one of its keys, on
// the plan it is for, is asked at Ark's pay as you go. The editor offers
// Flex only then.
func (p *Provider) TakesFlex() bool {
	plans := []string{p.KeyPlan}
	for _, k := range p.Keys {
		plans = append(plans, k.Plan)
	}
	for _, plan := range plans {
		q := p.atKeyPlan(plan)
		for _, to := range []Protocol{Chat, Responses, Anthropic} {
			if q.ArkFlexAt(to) {
				return true
			}
		}
	}
	return false
}
