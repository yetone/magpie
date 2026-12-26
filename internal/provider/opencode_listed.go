package provider

// What OpenCode Go and Zen list, as OpenCode itself lists it
// (plugins#1818, AlanWu-lab). OpenCode Go took hungerg-free off for
// step-5, and hy4-flash-free off its plan for Zen's free tier, while an
// OpenCode Go provider's list, fetched once when it was added, still
// listed both: an agent that picked one got 410 "Model hungerg-free has
// been deprecated. Use step-5 instead." or 400 "Model hy4-flash-free
// isn't included in OpenCode Go."
//
//   - A model models.dev marks deprecated at the gateway's catalog
//     (opencode-go for Go, opencode for Zen) leaves the list, as OpenCode's
//     own client leaves it out (packages/core/src/plugin/models-dev.ts:
//     status !== "deprecated"), whether or not the list fetched from the
//     gateway still names it.
//   - The gateway's list is fetched again every OpenCodeListEvery unless
//     the user set a RefreshEvery, so a model it stops listing leaves, and
//     one it starts listing (step-5, hy4-flash) comes.
//   - A model the gateway refuses so anyway is retired for that provider
//     alone (the gateway's modelRetired, Retire), and its 410's
//     replacement is named as magpie serves it (OpenCodeReplacement).

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// OpenCodeListEvery is how often, as RefreshEvery writes it, the gateway
// fetches an OpenCode Go or Zen provider's list when its user set no
// RefreshEvery: OpenCode changes the models its gateways serve over days,
// and a list fetched once, when the provider was added, kept models they
// had taken off (plugins#1818). One small request, four times a day.
// "off" (magpie provider refresh-every <id> off) asks it only when told.
const OpenCodeListEvery = "6h"

// openCodeCatalog is the models.dev catalog of the OpenCode gateway p is
// at, opencode-go or opencode; "" for any other provider.
func (p *Provider) openCodeCatalog() string {
	if p.Account != nil || p.IsPlugin() || !p.IsOpenCode() {
		return ""
	}
	for _, u := range []string{p.Chat, p.Responses, p.Anthropic, p.Gemini} {
		if _, id := openCodeRoot(u); id != "" {
			return id
		}
	}
	return ""
}

// withoutOpenCodeDeprecated is ms less the models models.dev marks
// deprecated at p's OpenCode gateway; ms itself for any other provider, or
// when none is.
func (p *Provider) withoutOpenCodeDeprecated(ms []catalog.Model) []catalog.Model {
	cat := p.openCodeCatalog()
	if cat == "" || !slices.ContainsFunc(ms, func(m catalog.Model) bool { return catalog.Deprecated(cat, m.ID) }) {
		return ms
	}
	return slices.DeleteFunc(slices.Clone(ms), func(m catalog.Model) bool { return catalog.Deprecated(cat, m.ID) })
}

// openCodeReplacement is the model OpenCode's 410 for a deprecated model
// names in its place: "Model hungerg-free has been deprecated. Use step-5
// instead."
var openCodeReplacement = lazyre.New(`(?i)\bmodel (\S+) has been deprecated\.?\s*use (\S+?) instead`)

// OpenCodeReplacement adds to an OpenCode gateway's 410 for a deprecated
// model the name magpie serves its replacement by, when p lists it:
// "Use step-5 instead" says the vendor's id, and an agent asks magpie for
// "opencode-go/step-5". The agent's model isn't changed: the replacement
// may be billed where the retired model was free (step-5 is a paid model
// of Go's, hungerg-free was free), and the model is the user's to pick.
// Any other answer is res as it was.
func OpenCodeReplacement(p Provider, res *http.Response) *http.Response {
	if res == nil || res.StatusCode != http.StatusGone || p.openCodeCatalog() == "" {
		return res
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(b))
	msg := apiError(b, "")
	m := openCodeReplacement.FindStringSubmatch(msg)
	if m == nil {
		return res
	}
	next := m[2]
	if !slices.ContainsFunc(p.Available(), func(x catalog.Model) bool { return x.ID == next }) {
		return res
	}
	b = withMessage(b, msg+fmt.Sprintf(" magpie serves it as %s/%s.", p.ID, next))
	res.Body = io.NopCloser(bytes.NewReader(b))
	res.ContentLength = int64(len(b))
	if res.Header == nil {
		res.Header = http.Header{}
	}
	res.Header.Set("Content-Length", strconv.Itoa(len(b)))
	return res
}
