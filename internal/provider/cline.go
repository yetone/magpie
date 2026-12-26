package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// ClineVersion and ClineCoreVersion are the Cline desktop release magpie
// says it is to the Cline API, and the @cline/core it was built with:
// Desktop v0.0.51 and SDK v0.2.2, released together on 2026-11-26
// (cline/cline apps/examples/desktop-app/package.json and
// sdk/packages/core/package.json at the desktop-v0.0.51 tag). The
// desktop's update feed (releases/download/desktop-latest/latest.json)
// names its own version alone, not the core's beside it, so a version
// read from it would pair the two as no release of Cline did; both are
// moved here together.
const (
	ClineVersion     = "0.0.51"
	ClineCoreVersion = "0.2.2"
)

// clineHeaders are what Cline's desktop app sends the Cline API: its
// client context (apps/examples/desktop-app/sidecar/client-context.ts:
// name cline-desktop, platform "Cline Desktop", not multi-root) as
// resolveProviderRequestHeaders turns it into headers (sdk/packages/llms/
// src/providers/request-headers.ts, buildClineRequestHeaders). A task id
// (X-Task-ID) is sent only for a task, and magpie has none to give. The
// cline-free/ models are answered 403 "only available via Cline product
// surfaces" without them, and X-CLIENT-TYPE is what the recommended-models
// feed keys its free list on: cline-desktop is given the desktop's. None
// of them is what lets a key in: Cline's own docs send ClinePass a key
// with no client headers at all (docs/getting-started/clinepass.mdx).
var clineHeaders = map[string]string{
	"HTTP-Referer":       "https://cline.bot",
	"X-Title":            "Cline",
	"X-IS-MULTIROOT":     "false",
	"X-CLIENT-TYPE":      "cline-desktop",
	"X-CLIENT-VERSION":   ClineVersion,
	"User-Agent":         "Cline/" + ClineVersion,
	"X-PLATFORM":         "Cline Desktop",
	"X-PLATFORM-VERSION": ClineVersion,
	"X-CORE-VERSION":     ClineCoreVersion,
}

// ClineKeyHint is what a 401 from the Cline API means for a provider with
// a key of its own: Cline doesn't take the key. Cline's words for it
// ("Please make sure you're using the latest version of Cline and
// re-authenticate your Cline account") are written for its own app, whose
// runtime reads any 401 as a sign-in to refresh (isLikelyAuthError, then
// onAuthError in sdk/packages/core/src/runtime/orchestration/
// session-runtime-orchestrator.ts). Nothing in Cline gates on a version:
// its client sends "unknown" when it can't tell its own (request-headers.ts,
// resolveClineClientVersion). So a newer version doesn't help; a new key
// does, made where Cline's docs make one (docs/getting-started/
// clinepass.mdx: app.cline.bot, Settings › API Keys).
const ClineKeyHint = "Cline didn't take this provider's API key: it is mistyped, deleted, or not a Cline API key. Its advice to update applies to Cline's own app, not to magpie; make a key at app.cline.bot under Settings › API Keys and paste it into this provider"

// clineKeyRefused is ClineKeyHint when status is the Cline API's refusal
// of p's own key, else "". A plugin's or a signed-in account's 401 (an
// Account) is about its sign-in, which its own code renews and words.
func (p *Provider) clineKeyRefused(status int) string {
	if status != http.StatusUnauthorized || p.Account != nil || !p.IsCline() {
		return ""
	}
	return ClineKeyHint
}

// ClineClient makes a request to the Cline API carry the desktop app's
// headers.
func ClineClient(h http.Header) {
	for k, v := range clineHeaders {
		h.Set(k, v)
	}
}

// IsCline reports whether the provider is the Cline API: made from the
// ClinePass preset, or at Cline's host.
func (p *Provider) IsCline() bool {
	if p.Preset == "clinepass" {
		return true
	}
	h := p.Host()
	return h == "cline.bot" || strings.HasSuffix(h, ".cline.bot")
}

// clineFreePrefix is what the ids of Cline's free models start with; one
// the feed's free list names may not (stealth/space-bunny-alpha).
const clineFreePrefix = "cline-free/"

// clinePassPrefix is what the ids of ClinePass's models start with: the
// ones its 5-hour, weekly and monthly limits count (clinePassOnly).
const clinePassPrefix = "cline-pass/"

// clineFeed is the list Cline's own clients take their pickers from:
// GET {base}/ai/cline/recommended-models, asked with the client's headers
// and no key. Its clinePass models are the plan's, its free ones are served
// at no cost and apart from the plan's quota ("Try with limited usage,
// separate from ClinePass quota"). Paid models are left out, as the
// plan's preset leaves them out of the API's list.
func (p *Provider) clineFeed(ctx context.Context) ([]catalog.Model, string, error) {
	u := strings.TrimRight(strings.TrimSpace(p.Chat), "/") + "/ai/cline/recommended-models"
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, u, err
	}
	req.Header.Set("Accept", "application/json")
	ClineClient(req.Header)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, u, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return nil, u, errorf("%s: HTTP %d", u, res.StatusCode)
	}
	type entry struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var feed struct {
		ClinePass []entry `json:"clinePass"`
		Free      []entry `json:"free"`
	}
	if err := json.Unmarshal(b, &feed); err != nil {
		return nil, u, err
	}
	var ms []catalog.Model
	add := func(e entry, free bool) {
		if e.ID == "" {
			return
		}
		for _, m := range ms {
			if m.ID == e.ID {
				return
			}
		}
		name := e.Name
		if name == "" || free && name == e.ID {
			name = clineFreeName(e.ID)
		}
		ms = append(ms, catalog.Model{ID: e.ID, Name: name, Free: free})
	}
	for _, e := range feed.ClinePass {
		add(e, false)
	}
	for _, e := range feed.Free {
		add(e, true)
	}
	if len(ms) == 0 {
		return nil, u, errors.New(u + ": no models listed")
	}
	return p.planModels(ms), u, nil
}

// clineFree are Cline's free models as its desktop app listed them
// (2026-10-02; cline/cline sdk/packages/llms/src/catalog/
// cline-recommended.generated.ts), for when the feed wasn't had.
var clineFree = []catalog.Model{
	{ID: "cline-free/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"},
	{ID: "stealth/space-bunny-alpha", Name: "Space Bunny Alpha"},
	{ID: "cline-free/mimo-v2.6-flash", Name: "MiMo-V2.6-Flash"},
	{ID: "cline-free/muse-spark-1.3-contributor", Name: "Muse Spark 1.3 Contributor"},
}

// clineFreeName is the fallback list's name for a free model, else its id.
func clineFreeName(id string) string {
	for _, m := range clineFree {
		if m.ID == id {
			return m.Name
		}
	}
	return id
}

// isClineFree reports whether id is a free model by its id alone: a
// cline-free/ one, or one the fallback names.
func isClineFree(id string) bool {
	if strings.HasPrefix(id, clineFreePrefix) {
		return true
	}
	for _, m := range clineFree {
		if m.ID == id {
			return true
		}
	}
	return false
}

// clineFreeModel reports whether model, Cline's own id, is one of Cline's
// free models on p: one the fetched list marks free, else one free by its
// id.
func (p *Provider) clineFreeModel(model string) bool {
	return p.IsCline() && p.clineFree(model)
}

// clineFree is clineFreeModel on a provider known to be Cline's.
func (p *Provider) clineFree(model string) bool {
	if strings.HasPrefix(model, clineFreePrefix) {
		return true
	}
	if ms := p.liveByOwnID(model); len(ms) > 0 {
		return ms[0].Free
	}
	return isClineFree(model)
}

// ClinePinnable reports whether p's requests reach Cline's API and can be
// pinned to an upstream (PinUpstream): the ClinePass provider, one on
// cline.bot, or the Cline plugin's (@magpie-community/opencode-cline-auth),
// whose requests magpie writes before the plugin sends them on.
func (p *Provider) ClinePinnable() bool {
	return p.IsCline() || p.PluginProvider() == "cline"
}

// clineMakers maps a model name to its maker's own upstream on the
// router Cline sends it through. Most go through Vercel's AI Gateway,
// pinned by providerOptions.gateway.only with Vercel's provider slug
// (ai-gateway.vercel.sh/v1/models/<model>/endpoints lists "deepseek" for
// deepseek/deepseek-v4-pro and "zai" for zai/glm-5.3). Some go through
// OpenRouter directly, which reads only a top-level provider.only with
// OpenRouter's slug (openrouter.ai/api/v1/providers: Z.AI is "z-ai"):
// sdytman (#feedback, 10-20) found glm-5.3-flash among them, and
// deepseek-v4.1-flash and deepseek-v4.1-flash-1017 going through Vercel.
// An exact entry is a model name; the others match a name's start, the
// first match winning. Only the OpenRouter entries are pinned now: Cline
// refuses providerOptions since 2026-11-06 (ClinePin).
var clineMakers = []struct {
	name       string
	exact      bool
	upstream   string
	openRouter bool
}{
	{name: "glm-5.3-flash", exact: true, upstream: "z-ai", openRouter: true},
	{name: "deepseek", upstream: "deepseek"},
	{name: "glm", upstream: "zai"}, // sdytman on Discord: GLM only through Z.ai
}

// ClinePin is the upstream a request for model is pinned to on p
// (PinUpstream), and whether Cline sends the model through OpenRouter:
// "z-ai" through OpenRouter for glm-5.3-flash, "" for anything else.
// Since 2026-11-06 the Cline API answers a request carrying
// providerOptions with 403 "client-supplied \"providerOptions\" model
// routing is not supported" (#5442: the same request, the same key, 403
// with the field and 200 without), so a model Cline sends through
// Vercel's AI Gateway (DeepSeek's, GLM's but glm-5.3-flash), which only
// providerOptions.gateway.only could pin, goes unpinned whatever the
// tick says: the tick would fail every such request. OpenRouter's
// top-level provider.only is still taken, so glm-5.3-flash keeps it.
// Cline's free models are served where Cline puts them, so they never
// are.
func (p *Provider) ClinePin(model string) (upstream string, openRouter bool) {
	if !p.PinUpstream || !p.ClinePinnable() || strings.HasPrefix(model, clineFreePrefix) {
		return "", false
	}
	name := strings.ToLower(model[strings.LastIndex(model, "/")+1:])
	for _, m := range clineMakers {
		if m.exact && name == m.name || !m.exact && strings.HasPrefix(name, m.name) {
			if !m.openRouter {
				return "", false
			}
			return m.upstream, true
		}
	}
	return "", false
}

// ClinePassAsked is the upstream a request for model asked the Cline
// API to serve it from on p, "" when it asked for none: what magpie
// wrote into it (ClinePin). The Routing page says it beside a reply that
// names no provider, so a route ClinePass picked reads as asked for an
// upstream or not (zRain on Discord, 10-24). The Cline plugin's own
// pinUpstream option is not counted: 0.1.13 pins nothing without it,
// and a pin it writes (0.1.12 by default, or the option on) is
// providerOptions, which Cline refuses with a 403, so no reply is ever
// served on it.
func (p *Provider) ClinePassAsked(model string) string {
	up, _ := p.ClinePin(model)
	return up
}
