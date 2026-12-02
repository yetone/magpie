package provider

import (
	"net/http"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
)

// Zen's free models on an OpenCode Go provider (CorrectRoad on X: "magpie
// 里面的 opencode go 为什么用不了 … 免费 hy4 和 deepseek 4.1 flash free").
// OpenCode itself shows Zen's free models (hy4-flash-free,
// deepseek-v4.1-flash-free, big-pickle …) to everyone, signed out, beside
// a Go subscription's models, so a Go user reads them as Go's. Go doesn't
// serve them: its own list has none of them, models.dev lists them under
// opencode (Zen), not opencode-go, and Go answers one 400 "Model is
// unavailable" or "Model hy4-flash-free isn't included in OpenCode Go"
// (plugins#1818). An OpenCode Go provider in magpie listed Go's models
// alone, so they couldn't be picked; one typed by hand went to Go first,
// and only its refusal sent it to Zen's free tier (RetryOpenCodeFreeOnZen).
//
// So an OpenCode Go key provider lists Zen's free models too, as models.dev
// has them at opencode (none it marks deprecated, none that gives no
// text), and asks them straight at Zen's free tier, as OpenCode asks
// them: at OpenCode 2's paths, dressed as OpenCode (gateway/zenfree.go),
// with the public key in place of the user's Go key. Go's own free models
// (iceman-contributor-free) are Go's, asked on Go with the key.

// ZenFreeOnGo says model, asked on p, is one of Zen's free models on an
// OpenCode Go provider: asked at Zen's free tier, with the public key. It
// is one models.dev lists at Zen and neither models.dev nor Go's own list
// has at Go. A free model known nowhere is asked at Go, as before, and
// at Zen when Go turns it away (RetryOpenCodeFreeOnZen).
func (p Provider) ZenFreeOnGo(model string) bool {
	if !p.atOpenCodeGo() || !p.OpenCodeFree(model) {
		return false
	}
	if _, zen := catalog.PriceOf("opencode", model); !zen {
		return false
	}
	return len(p.liveByID(model)) == 0
}

// ZenFreeOnGoURL is where a request on proto that would go to Go's
// gateway at u goes at Zen's free tier: …/inference/go/openai/v1/chat/
// completions is …/inference/openai/v1/chat/completions. "" when u isn't
// Go's.
func ZenFreeOnGoURL(u string, proto Protocol) string {
	return openCodeGoToZenFree(u, proto)
}

// ZenFreeSigner is p as it signs a request to Zen's free tier: with
// OpenCode's public key, never the user's Go key, which Zen's free tier
// doesn't need and OpenCode doesn't send it.
func (p Provider) ZenFreeSigner() Provider {
	q := p
	q.Key, q.Keys, q.KeyName = OpenCodeAnonymousKey, nil, ""
	return q
}

// zenFreeSigner is p as it signs req: ZenFreeSigner when p is an OpenCode
// Go provider and req goes to Zen's free tier (one of Zen's free models it
// lists, tiny), so the user's Go key never goes there; else p.
func (p Provider) zenFreeSigner(req *http.Request) Provider {
	if p.atOpenCodeGo() && zenFreeTier(req) && openCodeGateway(req.URL.String()) == "zen" {
		return p.ZenFreeSigner()
	}
	return p
}

// withZenFree is ms with Zen's free models added on an OpenCode Go key
// provider, after Go's own; ms itself for any other provider, or when the
// user lists only the models they add by hand.
func (p Provider) withZenFree(ms []catalog.Model) []catalog.Model {
	if p.openCodeCatalog() != "opencode-go" || p.ListsOff() {
		return ms
	}
	var add []catalog.Model
	for _, m := range catalog.ProviderShared("opencode") {
		if !zenFreeModel(m.ID) || catalog.Deprecated("opencode", m.ID) || !p.OpenCodeFree(m.ID) ||
			len(m.OutputModalities) > 0 && !slices.Contains(m.OutputModalities, "text") ||
			slices.ContainsFunc(ms, func(h catalog.Model) bool { return h.ID == m.ID }) {
			continue
		}
		m.Free = true
		add = append(add, m)
	}
	if len(add) == 0 {
		return ms
	}
	return append(slices.Clip(ms), add...)
}
