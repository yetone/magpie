package provider

// A provider with a decision API (Provider.Decide) — TypeSafe's System One,
// which Jev answers, or Jev as Vercel's AI Gateway or Cloudflare's Workers
// AI serve it — answers typed questions about a message with a choice and
// how likely each option was, so a
// routing group can ask it, as a user's turn begins, which of its rules'
// intents the message is and how hard the turn is to think about (see
// gateway/decide.go). A provider may also serve conversations; only its
// decision models are excluded from agents' lists and group members.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/probelog"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/urlmemo"
)

// JevLatest is the Jev a decision provider is asked with when the user
// picked none: TypeSafe's latest stable one.
const JevLatest = "jev-latest"

// BailianDecision is Alibaba Cloud Bailian's decision model, asked on the
// same System One API as Jev (#647), and on the Qwen AI platform (#1506).
// Its API doc (help.aliyun.com/zh/model-studio/decision-model-api) says
// of the body's model "必选 设为 decision-model", as the Token Plan's and
// the Qwen AI platform's docs do.
const BailianDecision = "decision-model"

// bailianDecisionPreview is the id the decision model had in its preview,
// which magpie asked until 12-15 (hoky on X: Bailian answered 404). An
// account's saved models, its cached list and a routing group's classifier
// may still name it: at a Bailian or Qwen AI platform host it is the
// decision model, and is asked as BailianDecision (DecideModelSent).
const bailianDecisionPreview = "decision-model-preview"

// isBailianDecision is whether id names Alibaba's decision model: its own
// id, its preview's or a dated snapshot's.
func isBailianDecision(id string) bool {
	id = strings.ToLower(id[strings.LastIndex(id, "/")+1:])
	return id == BailianDecision || strings.HasPrefix(id, BailianDecision+"-")
}

// DecideModelSent is the id p's decision API is sent for model: Bailian's
// and the Qwen AI platform's decision model named by its preview id is
// sent as the id their docs give (BailianDecision); any other as it is.
// A dated snapshot or a fine-tune of it is the user's own id, and goes as
// written.
//
// Google's decision model named as AI Studio's model lists name it,
// models/gemini-decision-2, is sent by its bare id, as the Decisions API's
// reference gives it (xjdata on X: google/models/gemini-decision-2 was
// refused by magpie as no model of Google's).
func (p *Provider) DecideModelSent(model string) string {
	if strings.EqualFold(strings.TrimSpace(model), bailianDecisionPreview) && bailianDecides(p.Decide) {
		return BailianDecision
	}
	if bare, ok := strings.CutPrefix(model, "models/"); ok && googleDecides(p.Decide) && googleDecisionID(bare) {
		return bare
	}
	return model
}

// currentDecisions is ms with Bailian's preview id read as its decision
// model (DecideModelSent), once: a list saved before 12-15 names the one
// it lists now.
func (p *Provider) currentDecisions(ms []catalog.Model) []catalog.Model {
	if !bailianDecides(p.Decide) && !googleDecides(p.Decide) || !slices.ContainsFunc(ms, func(m catalog.Model) bool { return p.DecideModelSent(m.ID) != m.ID }) {
		return ms
	}
	out := make([]catalog.Model, 0, len(ms))
	for _, m := range ms {
		if id := p.DecideModelSent(m.ID); id != m.ID {
			m.ID = id
			if m.Name == "Decision model (preview)" {
				m.Name = bailianDecisionName
			}
		}
		if !slices.ContainsFunc(out, func(o catalog.Model) bool { return o.ID == m.ID }) {
			out = append(out, m)
		}
	}
	return out
}

// currentPicks is ids with the Bailian decision model's former id as it
// is now (currentDecisions), each once: a decision-only provider's picks
// as they read back from a file saved before 12-15. The slice is new
// only when one changed.
func (p *Provider) currentPicks(ids []string) []string {
	if !bailianDecides(p.Decide) || !slices.ContainsFunc(ids, func(id string) bool { return p.DecideModelSent(id) != id }) {
		return ids
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = p.DecideModelSent(id); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// bailianDecisionName is what Bailian's model page calls BailianDecision.
const bailianDecisionName = "Decision model"

// bailianDecides reports whether base is Bailian's: a workspace's host or
// the Token Plan's, <x>.<region>.maas.aliyuncs.com, or the Qwen AI
// platform's, maas.qianwenaiapi.com and its plan's under it (#1506). Its
// /models lists Qwen's chat models, never the decision model.
func bailianDecides(base string) bool {
	h := HostOf(base)
	return strings.HasSuffix(h, ".maas.aliyuncs.com") || h == "maas.qianwenaiapi.com" || strings.HasSuffix(h, ".maas.qianwenaiapi.com")
}

// ArkDecision is the model Volcengine Ark answers System One with, in its
// beta (axelburks on Discord): doubao-seed-2-1-lite-260915. Asked on
// 11-01, Ark's other Seed models it serves the account
// (doubao-seed-2-1-pro-260628, doubao-seed-2-0-lite-260428) and
// deepseek-v4-1-flash were each refused 400 "does not support the
// SystemOne API".
const ArkDecision = "doubao-seed-2-1-lite-260915"

// ArkSystemOneHeader is the header Ark's System One API is turned on by
// while it is in beta: without it, POST …/systemone is a bare 404.
const ArkSystemOneHeader = "ark-beta-systemone-api"

// arkDecides reports whether base is Volcengine Ark's own API host,
// ark.<region>.volces.com, whose pay-as-you-go /api/v1 and /api/v3 answer
// System One at …/systemone. Its Coding and Agent Plans' paths
// (/api/coding/v3, /api/plan/v3) answer it nothing (404), and neither
// /models lists the decision model.
func arkDecides(base string) bool {
	h := HostOf(base)
	return strings.HasPrefix(h, "ark.") && strings.HasSuffix(h, ".volces.com")
}

// arkSystemOne is the System One base of a key's provider asked at
// Volcengine Ark's pay as you go (ark.<region>.volces.com/api/v3, as chat
// completions or Responses): …/api/v1 on the same host, where
// volcengine-decision asks it; "" for any other provider. The Coding and
// Agent Plans' paths answer System One nothing, and a signed-in account,
// a plugin, a remote magpie and Vertex say their own.
func (p *Provider) arkSystemOne() string {
	if p.Account != nil || p.IsRemoteMagpie() || p.IsVertex() {
		return ""
	}
	for _, raw := range []string{p.Chat, p.Responses} {
		if !arkDecides(raw) {
			continue
		}
		u, err := url.Parse(raw)
		if err == nil && strings.TrimRight(u.Path, "/") == "/api/v3" {
			return u.Scheme + "://" + u.Host + "/api/v1"
		}
	}
	return ""
}

// GoogleDecision is Google's decision model, gemini-decision-1, which the
// Gemini Developer API answers at its Decisions API (POST
// /v1beta/decisions) on an AI Studio key: typed noul, choice and score
// questions, as System One asks them, over an input (Google's docs,
// aistudio.google.com/docs/decisions-api, 2026-11-11).
const GoogleDecision = "gemini-decision-1"

// GoogleDecision2 is Google's later decision model, on the same API
// ("Model ID (gemini-decision-2 or gemini-decision-1)", its docs on
// 12-16; "Latest multimodal decision model" in its models list), with
// the same limit of 262,144 tokens and the same inputs.
const GoogleDecision2 = "gemini-decision-2"

// googleDecisionID reports whether model, as Google names it (models/
// before it, as AI Studio's lists do, or not), is one of its decision
// models: gemini-decision-<n>, a later one too, so one Google lists after
// a release of magpie is asked on its Decisions API once the provider's
// list is fetched again (xjdata on X: gemini-decision-2, listed by Google,
// was no model of the provider's in magpie).
func googleDecisionID(model string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(strings.TrimPrefix(strings.TrimSpace(model), "models/")), "gemini-decision-")
	return ok && rest != "" && !strings.Contains(rest, "/")
}

// googleDecides reports whether base is the Gemini Developer API's,
// generativelanguage.googleapis.com, AI Studio keys' host: the one host
// Google serves its Decisions API at ("Available on the Gemini Developer
// API (v1beta) … only"; Vertex AI has none).
func googleDecides(base string) bool {
	return HostOf(base) == "generativelanguage.googleapis.com"
}

// googleDecisions is the decision base of a key's provider asked at the
// Gemini Developer API (the google preset, AI Studio's OpenAI-compatible
// …/v1beta/openai or its own …/v1beta): AIStudioGemini, whose
// /decisions answers gemini-decision-1 on the same key (WangYeruo on X:
// google/gemini-decision-1 was asked at OpenRouter, the google provider
// having no decision API); "" for any other. A signed-in account, a
// plugin, a remote magpie and Vertex say their own.
func (p *Provider) googleDecisions() string {
	if p.Account != nil || p.IsRemoteMagpie() || p.IsVertex() {
		return ""
	}
	if googleDecides(p.Chat) || googleDecides(p.Gemini) {
		return AIStudioGemini
	}
	return ""
}

// PerplexityDecision and PerplexityDecisionFlash are Perplexity's
// decision models (docs.perplexity.ai/docs/decisions, leon38998 on
// Discord, #4157): Perplexity Decider v1.3 and its Flash, asked at POST
// https://api.perplexity.ai/v1/decisions with System One's own body
// (model, state, questions) and answering in its shape. Its state may hold
// images, as image_url parts of a list (perplexityAsk); its window is
// 256K tokens. No list of them is served, so the key is checked by
// asking the first.
const (
	PerplexityDecision      = "pplx-decider-v1.3"
	PerplexityDecisionFlash = "pplx-decider-flash-v1.3"
)

// perplexityDecides reports whether base is Perplexity's API host,
// api.perplexity.ai, whose /v1/decisions answers its decision models.
func perplexityDecides(base string) bool {
	return HostOf(base) == "api.perplexity.ai"
}

// NVIDIADecision is Perplexity Decider v1.3 as NVIDIA NIM's hosted API
// names it (build.nvidia.com/perplexity-ai/pplx-decider-v1-3, #9634):
// asked at POST https://integrate.api.nvidia.com/v1/decisions on an NVIDIA
// API key, with System One's body, but its "hosted text-decision API"
// takes a text state alone (nvidiaAsk), and no images.
const NVIDIADecision = "perplexity-ai/pplx-decider-v1.3"

// nvidiaDecides reports whether base is NVIDIA NIM's hosted API,
// integrate.api.nvidia.com, the nvidia preset's.
func nvidiaDecides(base string) bool {
	return HostOf(base) == "integrate.api.nvidia.com"
}

// nvidiaDecisions is the decision base of a key's provider asked at
// NVIDIA NIM's hosted API (the nvidia preset, or a custom one at its
// host): its /v1, whose /decisions answers NVIDIADecision on the same key
// (#9634); "" for any other. A signed-in account, a plugin, a remote
// magpie and Vertex say their own.
func (p *Provider) nvidiaDecisions() string {
	if p.Account != nil || p.IsRemoteMagpie() || p.IsVertex() || p.IsPlugin() {
		return ""
	}
	if nvidiaDecides(p.Chat) || nvidiaDecides(p.Responses) {
		return "https://integrate.api.nvidia.com/v1"
	}
	return ""
}

// OpenAIDecision is the model OpenAI's Decisions API answers (POST
// /v1/decisions, "Only `gpt-6-luna` is supported", openai-openapi's
// DecisionRequest): predicate, choice and score questions over an input,
// as System One asks noul, choice and score ones. gpt-6-luna holds
// conversations too, on chat completions and Responses.
const OpenAIDecision = "gpt-6-luna"

// openaiDecides reports whether base is OpenAI's own API host,
// api.openai.com, where an API key is answered at /v1/decisions.
func openaiDecides(base string) bool {
	return HostOf(base) == "api.openai.com"
}

// OpenAIDecider is p as the decision provider a routing rule's
// classifier set to model asks, when p is an OpenAI API key's provider
// and model is one of its ticked Decisions models (OpenAIDecides:
// gpt-6-luna, or one the user added in its editor's Decisions row,
// new_niu_ma on X): p with OpenAI's API as its decision base, asked at
// /v1/decisions (ViaOpenAI) rather than through chat (zyh6036 on X).
// false for any other model or provider: a signed-in account (ChatGPT's
// backend has no Decisions route), a plugin, a remote magpie, Azure, a
// relay that lists gpt-6-luna, and a provider with another decision API
// of its own keep how they were asked; one whose decision base the user
// set to api.openai.com (#4316) is p as it is, and one with a Decisions
// URL (#5749) is asked there whatever its Chat host. p itself is
// unchanged, so gpt-6-luna stays a conversation model everywhere else,
// and in groups.
func (p Provider) OpenAIDecider(model string) (Provider, bool) {
	base, ok := p.openAIDecisionsAt()
	if !ok || !p.OpenAIDecides(model) {
		return Provider{}, false
	}
	if p.Decides() {
		return p, true
	}
	p.Decide = base
	return p, true
}

// openAIDecisionsAt is the base p's OpenAI Decisions API is asked under
// as a decider (OpenAIDecider), and whether p has one: an API key's
// provider whose decision base is OpenAI's (#4316), whose Decisions URL
// is set (#5749), or whose Chat URL is at api.openai.com.
func (p *Provider) openAIDecisionsAt() (string, bool) {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() || p.IsAzure() || p.IsVertex() {
		return "", false
	}
	if p.Decides() {
		return p.Decide, p.DecideVia() == ViaOpenAI
	}
	// the Decisions URL the user gave the key (#5749) is where
	// /v1/decisions asks it too (DecisionsBase), whatever host Chat is on
	if p.Decisions != "" {
		return p.Decisions, true
	}
	base := strings.TrimRight(p.Base(Chat), "/")
	return base, openaiDecides(base)
}

// OpenAIDecisionModels are the models p's editor lists in its Decisions
// row (new_niu_ma on X: an OpenAI key had rows for its image, embedding
// and audio models and none for Decisions): gpt-6-luna, the one OpenAI
// answers, those p's fetched list marks decision models, and those the
// user added by hand (DecisionIDs), ticked or not (APIModelHidden). Never
// empty for an OpenAI key, so a list not read yet leaves gpt-6-luna as
// it always was; nil for a provider that has no OpenAI Decisions API.
func (p *Provider) OpenAIDecisionModels() []string {
	if _, ok := p.openAIDecisionsAt(); !ok {
		return nil
	}
	ids := []string{OpenAIDecision}
	if live, _, ok := catalog.LiveShared(p.ID); ok { // only read: no copy
		for _, m := range live {
			if m.Decides && !slices.Contains(ids, m.ID) {
				ids = append(ids, m.ID)
			}
		}
	}
	for _, id := range p.DecisionIDs {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// OpenAIDecides reports whether p asks OpenAI's Decisions API with
// model: one of its OpenAIDecisionModels the user left ticked in its
// editor's Decisions row. What /v1/decisions, System One and a routing
// rule's classifier ask p with (OpenAIDecider, the gateway's
// servesDecision), and what the classifier picker's System One section
// lists of it (OpenAIDeciders).
func (p *Provider) OpenAIDecides(model string) bool {
	return model != "" && slices.Contains(p.OpenAIDecisionModels(), model) && !p.APIModelHidden(model)
}

// OpenAIDecisionRef is one of OpenAIDeciders: a provider and the
// Decisions model it is asked with.
type OpenAIDecisionRef struct {
	Provider Provider
	Model    string
}

// OpenAIDeciders are the OpenAI API keys' Decisions models a routing
// rule's classifier may ask (OpenAIDecides), each provider that is on and
// not a decision API itself (one is among the deciders already), in the
// providers' order, a disabled model left out. Apart from the deciders: these providers chat too,
// so a member picker or another magpie that read them as decision models
// would refuse to chat with them.
func OpenAIDeciders() []OpenAIDecisionRef {
	off := disabledNow()
	var out []OpenAIDecisionRef
	for _, p := range All() {
		if !p.On() || p.Decides() {
			continue
		}
		for _, id := range p.OpenAIDecisionModels() {
			// a disabled one isn't offered, as a decider's isn't (#1867)
			if !p.APIModelHidden(id) && !off(p.ID, id) {
				out = append(out, OpenAIDecisionRef{p, id})
			}
		}
	}
	return out
}

// DecisionsBase is the base p's OpenAI Decisions API is asked under
// (/decisions after it): the Decisions URL the user set (#5749), else
// OpenAIBase, where it was asked before there was one. A signed-in
// account, a plugin, Azure, a remote magpie and Vertex keep their own.
// The gateway's /v1/decisions, a routing rule's classifier (DecideURL) and
// the editor's Test all ask here, OpenAI's bare host under its /v1
// (underV1): the classifier and Test asked https://api.openai.com/v1/decisions
// while /v1/decisions went to https://api.openai.com/decisions, a 404.
func (p *Provider) DecisionsBase() string {
	base := p.OpenAIBase()
	if p.Decisions != "" && p.decisionsOwn() {
		base = p.Decisions
	}
	if openaiDecides(base) {
		return underV1(base)
	}
	return base
}

// underV1 is base with the /v1 its API is under, when it was given as the
// bare host.
func underV1(base string) string {
	if u, err := url.Parse(base); err == nil && strings.Trim(u.Path, "/") == "" {
		return strings.TrimRight(base, "/") + "/v1"
	}
	return base
}

// decisionsOwn reports whether p is a provider a Decisions URL of its own
// is for: an API key's, not a plugin's (its fetch serves it), Azure's
// (asked at its deployment's /openai/v1), a remote magpie's or Vertex's.
func (p *Provider) decisionsOwn() bool {
	return p.Account == nil && !p.IsPlugin() && !p.IsRemoteMagpie() && !p.IsVertex() && !p.IsAzure()
}

// TakesDecisions reports whether p's editor shows its Decisions URL: an
// OpenAI API key's, by its preset or its Chat URL at api.openai.com, or
// one that has a Decisions URL set already.
func (p *Provider) TakesDecisions() bool {
	return p.decisionsOwn() && (p.Preset == "openai" || openaiDecides(p.OpenAIBase()) || p.Decisions != "")
}

// decidesAtDecisions reports whether p's decision base is the Decisions
// URL the user set (OpenAIDecider's): OpenAI's API, asked there as it is.
func (p *Provider) decidesAtDecisions() bool {
	return p.Decisions != "" && strings.TrimRight(p.Decide, "/") == p.Decisions
}

// vendorDecisions are the decision models of the vendor whose decision
// API base is, Bailian's, Ark's, Google's, Perplexity's or NVIDIA's, which
// its model list may not name (Bailian's and Ark's list their chat models
// alone; Perplexity serves none). nil for any other base. Google's and
// NVIDIA's lists name theirs beside their chat models, and a later one
// of the same family is one of them too (vendorNamesDecision).
func vendorDecisions(base string) []catalog.Model {
	switch {
	case googleDecides(base):
		return []catalog.Model{{ID: GoogleDecision, Name: "Gemini Decision 1"}, {ID: GoogleDecision2, Name: "Gemini Decision 2"}}
	case bailianDecides(base):
		return []catalog.Model{{ID: BailianDecision, Name: bailianDecisionName}}
	case arkDecides(base):
		return []catalog.Model{{ID: ArkDecision, Name: "Doubao Seed 2.1 Lite"}}
	case perplexityDecides(base):
		return []catalog.Model{{ID: PerplexityDecision, Name: "Perplexity Decider v1.3"},
			{ID: PerplexityDecisionFlash, Name: "Perplexity Decider Flash v1.3"}}
	case nvidiaDecides(base):
		return []catalog.Model{{ID: NVIDIADecision, Name: "Perplexity Decider v1.3"}}
	}
	return nil
}

// vendorDecides reports whether model is one of vendorDecisions(base).
// Bailian's preview id, which a routing group saved before 12-15 names,
// is its decision model too, and so is one its vendor's list names by its
// family (vendorNamesDecision).
func vendorDecides(base, model string) bool {
	if bailianDecides(base) && strings.EqualFold(strings.TrimSpace(model), bailianDecisionPreview) {
		return true
	}
	return vendorNamesDecision(base, model) || slices.ContainsFunc(vendorDecisions(base), func(m catalog.Model) bool { return m.ID == model })
}

// vendorNamesDecision reports whether model is a decision model of the
// vendor whose decision API base is by its family's name, as the vendor's
// own model list names it beside its chat models: Google's
// gemini-decision-<n> (models/gemini-decision-<n> in AI Studio's lists),
// NVIDIA's perplexity-ai/pplx-decider-<version> (its /v1/models lists
// perplexity-ai/pplx-decider-v1.3). A later model of the family is one,
// asked on the vendor's decision API once its list names it, and never
// offered to an agent as a chat model.
func vendorNamesDecision(base, model string) bool {
	switch {
	case googleDecides(base):
		return googleDecisionID(model)
	case nvidiaDecides(base):
		rest, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(model)), "perplexity-ai/pplx-decider-")
		return ok && rest != "" && !strings.Contains(rest, "/")
	}
	return false
}

// DecideHeaders sets on h what p's decision API needs besides its key:
// Ark's beta switch (ArkSystemOneHeader) on Ark's host.
func (p *Provider) DecideHeaders(h http.Header) {
	if arkDecides(p.Decide) {
		h.Set(ArkSystemOneHeader, "true")
	}
}

// bailianApart reports whether p serves conversations and a vendor's own
// decision model both (Bailian's Token Plan, #1506, or Ark's pay as you
// go with its decision URL given): its chat models' list never names the
// decision model, which is kept apart from it.
func (p *Provider) bailianApart() bool {
	return !p.DecideOnly() && len(vendorDecisions(p.Decide)) > 0
}

// ownDecideModels are a System One provider's models that its vendor's
// list may not name: the ones picked for a decision-only provider (a
// vendor's own decision model needn't be called jev-…), else Bailian's
// or Ark's.
func (p *Provider) ownDecideModels() []catalog.Model {
	var out []catalog.Model
	if p.DecideOnly() {
		for _, m := range p.Models {
			if m = strings.TrimSpace(m); m != "" {
				out = append(out, catalog.Model{ID: m})
			}
		}
	}
	if len(out) == 0 {
		out = append(vendorDecisions(p.Decide), p.listedDecisions()...)
	}
	return p.currentDecisions(out)
}

// listedDecisions are the decision models p's own fetched list names by
// their family (vendorNamesDecision) that vendorDecisions doesn't: a
// later one of Google's or NVIDIA's, as the vendor lists it.
func (p *Provider) listedDecisions() []catalog.Model {
	if p.DecideOnly() || !googleDecides(p.Decide) && !nvidiaDecides(p.Decide) {
		return nil
	}
	live, _, ok := catalog.LiveShared(p.ID) // only read
	if !ok {
		return nil
	}
	known := vendorDecisions(p.Decide)
	var out []catalog.Model
	for _, m := range live {
		if !vendorNamesDecision(p.Decide, m.ID) {
			continue
		}
		id := p.DecideModelSent(m.ID)
		if slices.ContainsFunc(known, func(v catalog.Model) bool { return v.ID == id }) {
			continue // magpie knows it already
		}
		if m.Name == "" || m.Name == m.ID {
			m.Name = id
		}
		m.ID, m.Decides = id, true
		out = append(out, m)
	}
	return out
}

// ChatsToo reports whether model, a decision model of p's, is one of its
// conversation models as well: Ark's pay as you go answers
// doubao-seed-2-1-lite-260915 (ArkDecision) on chat completions and
// Responses, as it does on System One (solider1394 on X: that model,
// asked by Immersive Translate and FluentRead, was "not found", though
// another gateway served it on the same id), while Bailian's and Google's
// decision models answer nothing else. One the user set to be asked on
// System One is a decision model alone.
func (p *Provider) ChatsToo(model string) bool {
	return model == ArkDecision && !p.DecideOnly() && arkDecides(p.Decide) &&
		(arkDecides(p.Chat) || arkDecides(p.Responses)) && !p.IsPlugin() && !p.decideSet(model)
}

// OnlyDecides reports whether model is a decision model of p's that holds
// no conversation (DecidesModel, less ChatsToo): one a conversation is
// refused on and agents aren't offered.
func (p *Provider) OnlyDecides(model string) bool {
	return p.DecidesModel(model) && !p.ChatsToo(model)
}

// Decides reports whether the provider is a decision API.
func (p *Provider) Decides() bool { return p.Decide != "" }

// DecideOnly reports whether the provider has no conversation endpoint.
func (p *Provider) DecideOnly() bool {
	return p.Decides() && p.Chat == "" && p.Responses == "" && p.Anthropic == "" && p.Gemini == ""
}

// DecidesModel distinguishes Jev from the conversation models a gateway
// also serves. A dedicated decision API may use any model name, and a
// plugin's are the ones it marks besides Jev's (#1514).
func (p *Provider) DecidesModel(model string) bool {
	return p.decidesModel(model, func() bool {
		return slices.ContainsFunc(catalog.LiveByID(p.ID, model), func(m catalog.Model) bool { return m.Decides })
	})
}

// decidesModel is DecidesModel, marked saying whether p's own list marks
// model a decision model (OpenCode Go's "type": "decision").
func (p *Provider) decidesModel(model string, marked func() bool) bool {
	if !p.Decides() {
		return false
	}
	if p.IsPlugin() {
		return p.pluginMarks(model) || jevID(model)
	}
	if p.DecideOnly() {
		return true
	}
	// one the user set to be asked on System One (DecideAPI)
	if p.decideSet(model) {
		return true
	}
	if p.bailianApart() {
		return vendorDecides(p.Decide, model)
	}
	// decideListed's answer, without its list copied for each model
	// asked about: a provider's every model was asked, a copy of the whole
	// list each time (0.4 GB of a real config's 4 GB over 20 polls)
	if p.IsRemoteMagpie() {
		return slices.ContainsFunc(catalog.LiveByID(p.ID, model), func(m catalog.Model) bool { return m.Decides })
	}
	if p.listsDecisions() {
		// OpenRouter's Jev Router (typesafe/jev-router) is a chat model
		if id := decisionsID(p.ID); catalog.LiveListed(id) {
			return len(catalog.LiveByID(id, model)) > 0 || p.openRouterVariant(model)
		}
		return !p.serverMarksDecisions() && model == OpenRouterJev
	}
	// a provider that marks decision models in the same list as its chat
	// models (OpenCode Go's "type": "decision")
	if marked() {
		return true
	}
	return jevID(model) || p.DecideVia() == ViaCloudflare && CloudflareClef(model)
}

// ownIsDecision is isDecision with a provider of its own: the func outlives
// the call, and p stays its caller's.
func (p *Provider) ownIsDecision() func(m catalog.Model) bool {
	on := *p
	return on.isDecision
}

// isDecision uses a listed remote model's marker without reading its whole
// list again. Other providers keep their endpoint and name-based rules.
func (p *Provider) isDecision(m catalog.Model) bool {
	if p.IsRemoteMagpie() {
		return m.Decides
	}
	if p.IsPlugin() && p.Decides() && m.Decides {
		return true
	}
	return p.DecidesModel(m.ID)
}

// pluginMarks reports whether p's plugin marks model as a decision model
// (plugin.Model.Decides), as it last listed its models.
func (p *Provider) pluginMarks(model string) bool {
	pp := *p.Account.plugin
	if cur, ok := PluginOf(p.ID); ok {
		pp = cur
	}
	m, ok := pluginModel(pp, model)
	return ok && m.Decides
}

// PluginDecideUnsaid is why a System One or Decisions request for model
// on p gets no answer, when p's plugin marks it a decision model but
// doesn't say decide on its provider (#10344): the mark is ignored, as the
// plugin docs say, so the request is told what is missing rather than
// that OpenAI's Decisions API isn't served. "" for any other model.
func (p *Provider) PluginDecideUnsaid(model string) string {
	if !p.IsPlugin() || p.Decides() || !p.pluginMarks(model) {
		return ""
	}
	return fmt.Sprintf("%s's plugin marks %s a decision model (decides: true), but its config hook doesn't say decide: true on the provider (cfg.provider[%q].decide = true), so magpie has no System One to ask it on. The plugin sets it, and magpie asks POST {baseURL}/systemone through its fetch", p.Name, model, p.PluginProvider())
}

// pluginDecisions are the decision models a plugin's account lists, in
// its order: the ones it marks, and Jev's by name.
func (p *Provider) pluginDecisions() []catalog.Model {
	var out []catalog.Model
	for _, m := range p.available() {
		if p.isDecision(m) {
			out = append(out, m)
		}
	}
	return out
}

// OpenRouter lists its decision models apart from its chat models (ARNO
// on Discord): its /models has the chat ones alone, Jev Router among them
// (typesafe/jev-router, a chat model that picks one), and
// /models?output_modalities=decisions the ones that answer System One's
// questions at /systemone (liquid/d1, cloudflare/clef, ~typesafe/jev-latest
// …), each with its context_length and input_modalities.
func openRouterDecisions(base string) string {
	if HostOf(base) != "openrouter.ai" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/models?output_modalities=decisions"
}

// listsDecisions reports whether p's decision models are a list of their
// own, OpenRouter's or a server's that marks them (serverMarksDecisions),
// rather than Jev's ids among its chat models.
func (p *Provider) listsDecisions() bool {
	return openRouterDecisions(p.Decide) != "" || p.serverMarksDecisions()
}

// serverMarksDecisions reports whether p's server says which of the models
// it serves are decision models, oMLX's (omlxDecides), MLX-Serve's
// (mlxServeDecides), Ollama's (ollamaDecides) or llama.cpp's
// (llamaCppDecides): it has no Jev of its own, and lists none while it has
// none.
func (p *Provider) serverMarksDecisions() bool {
	return p.omlxDecides() || p.mlxServeDecides() || p.ollamaDecides() || p.llamaCppDecides()
}

// openRouterVariant reports whether model is one of the decision models
// OpenRouter lists with a variant after it (inception/mercury-decide:free,
// …:nitro): OpenRouter's list names the model once, and a variant goes to
// the same decisions endpoint, never chat/completions (coeo91 on Discord:
// inception/mercury-decide:free, picked by hand, was sent as a chat model
// and refused 400 "is a decisions model"). Only OpenRouter's ids take a
// variant so; an Ollama decision model's :tag is a name of its own.
func (p *Provider) openRouterVariant(model string) bool {
	if openRouterDecisions(p.Decide) == "" {
		return false
	}
	base, ok := variantBase(model)
	return ok && len(catalog.LiveByIDShared(decisionsID(p.ID), base)) > 0
}

// variantBase is the model a variant of OpenRouter's names
// (openRouterVariant): inception/mercury-decide for …:free.
func variantBase(model string) (string, bool) {
	i := strings.LastIndexByte(model, ':')
	if i <= 0 || i == len(model)-1 || strings.Contains(model[i:], "/") {
		return "", false
	}
	return model[:i], true
}

// decisionTest is isDecision for every model of a list of p's: what
// DecidesModel reads again for each model, the user's settings and the
// decision list (three reads of it for one of OpenRouter's :free ids),
// is read once. A provider that keeps no decision list beside its chat
// models is asked as before.
func (p *Provider) decisionTest() func(m catalog.Model) bool {
	if !p.Decides() || p.IsRemoteMagpie() || p.IsPlugin() || p.DecideOnly() || p.bailianApart() || !p.listsDecisions() {
		return p.ownIsDecision()
	}
	byID := catalog.LiveByIDs(decisionsID(p.ID))
	if len(byID) == 0 {
		return p.ownIsDecision()
	}
	var set map[string]bool
	for _, m := range p.decideSetModels() {
		if set == nil {
			set = map[string]bool{}
		}
		set[m.ID] = true
	}
	variants := openRouterDecisions(p.Decide) != ""
	return func(m catalog.Model) bool {
		if set[m.ID] || len(byID[m.ID]) > 0 {
			return true
		}
		base, ok := variantBase(m.ID)
		return variants && ok && len(byID[base]) > 0
	}
}

// decisionsID is where a provider that serves conversations too keeps the
// list of its decision models, beside its chat models' list.
func decisionsID(id string) string { return id + ".decisions" }

// DecisionModels are the decision models listed separately from a provider's
// conversations: OpenRouter's own list, a Bailian Token Plan's decision
// model, or a remote magpie's or a plugin's marked models.
func (p *Provider) DecisionModels() []catalog.Model {
	if p.IsPlugin() {
		if !p.Decides() {
			return nil
		}
		return p.decideModels()
	}
	if !p.IsRemoteMagpie() && (p.DecideOnly() || !p.listsDecisions() && !p.bailianApart() && !p.liveMarksDecisions()) {
		return nil
	}
	return p.decideModels()
}

// liveMarksDecisions reports whether p's fetched model list marks any of
// its conversation provider's models as decision models.
func (p *Provider) liveMarksDecisions() bool {
	live, _, ok := catalog.LiveShared(p.ID) // only read: no copy
	return ok && slices.ContainsFunc(live, func(m catalog.Model) bool { return m.Decides })
}

// decideListDue reports whether p's list of decision models at OpenRouter
// is still to be fetched, or was fetched before magpie kept each model's
// window and input (they show on the Providers page and the Gateway list
// only once it is fetched again).
func (p *Provider) decideListDue() bool {
	if !p.On() || !p.Decides() {
		return false
	}
	id := p.ID
	if p.DecideOnly() {
		if !p.listsDecisions() && HostOf(strings.TrimSpace(p.ModelsURL)) != "openrouter.ai" {
			return false
		}
	} else if p.listsDecisions() {
		id = decisionsID(p.ID)
	} else {
		return false
	}
	// only read, every minute (KeepNewListed): the list as read, no copy
	live, _, ok := catalog.LiveShared(id)
	if p.serverMarksDecisions() {
		// a server with no decision model loaded lists none, for good
		return !ok
	}
	return !ok || !slices.ContainsFunc(live, func(m catalog.Model) bool { return m.Context > 0 || m.ImageInput != nil })
}

// Cloudflare's own decision models on Workers AI (ARNO on Discord): Clef
// and Clef Flash answer System One's questions as Jev does, but each is
// run at its own address (…/ai/run/@cf/cloudflare/clef) and takes the
// request as it is, its model named "clef" or "clef-flash", where Jev is
// a run of typesafe/jev with the questions as its input.
// OpenRouterJev is Jev as OpenRouter names it, the latest one.
const OpenRouterJev = "~typesafe/jev-latest"

const (
	CloudflareJev       = "typesafe/jev"
	CloudflareClefModel = "@cf/cloudflare/clef"
	CloudflareClefFlash = "@cf/cloudflare/clef-flash"
)

// CloudflareClefOmni is the Clef that hears: it takes "audio" beside
// "images", as data: URLs.
// https://developers.cloudflare.com/ai/models/@cf/cloudflare/clef-omni/
const CloudflareClefOmni = "@cf/cloudflare/clef-omni"

// CloudflareClef reports whether model is one of Cloudflare's Clef models,
// each asked alike: Clef, Clef Flash, Clef 2, Clef Omni, and one its list
// names after them.
func CloudflareClef(model string) bool {
	return model == CloudflareClefModel || cloudflareNamed(model, CloudflareClefModel+"-")
}

// cloudflareClefName is how a Clef is called: "Clef 2", "Clef Omni".
func cloudflareClefName(model string) string {
	name := "Clef"
	for _, w := range strings.Split(strings.TrimPrefix(model, CloudflareClefModel), "-") {
		if w != "" {
			name += " " + strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return name
}

// cloudflareDecideModels are the decision models Workers AI serves.
var cloudflareDecideModels = []catalog.Model{
	{ID: CloudflareJev, Name: "Jev"},
	{ID: CloudflareClefModel, Name: "Clef"},
	{ID: CloudflareClefFlash, Name: "Clef Flash"},
}

// The ways a decision API is asked, by where it is (DecideVia): TypeSafe's
// own System One; Vercel's AI Gateway, at its TypeSafe API (System One's
// questions and answers, with its own name for Jev) or, where an older
// setup points, at the AI SDK's evaluation models (a boolean for a noul
// and probabilities for a confidence); or Workers AI (System One's
// questions and answers, in Cloudflare's envelope and at an account's
// address); or Google's Decisions API (System One's questions over an
// input, at the Gemini API's /decisions, its key as x-goog-api-key); or
// OpenAI's (System One's questions as predicate, choice and score ones in
// a list, at /v1/decisions on OpenAI or Vercel, SystemOneAsDecisions).
const (
	ViaSystemOne  = "systemone"
	ViaVercel     = "vercel"
	ViaVercelEval = "vercel-eval"
	ViaCloudflare = "cloudflare"
	ViaGoogle     = "google"
	ViaOpenAI     = "openai"
	// Perplexity's /v1/decisions: System One's body, its images in the
	// state (perplexityAsk)
	ViaPerplexity = "perplexity"
	// NVIDIA NIM's /v1/decisions: System One's body, its state as text
	// (nvidiaAsk)
	ViaNVIDIA = "nvidia"
)

// DecideVia is the way p's decision API is asked, known by its host or by
// the gateway's own path (Vercel's /typesafe or /v4/ai, Cloudflare's
// /client/v4).
func (p *Provider) DecideVia() string {
	if p.IsRemoteMagpie() {
		return ViaSystemOne
	}
	base := strings.TrimRight(p.Decide, "/")
	u, uerr := urlmemo.Parse(base)
	switch h := HostOf(base); {
	case p.decidesAtDecisions():
		return ViaOpenAI
	case googleDecides(base):
		return ViaGoogle
	case openaiDecides(base):
		return ViaOpenAI
	case perplexityDecides(base):
		return ViaPerplexity
	case nvidiaDecides(base):
		return ViaNVIDIA
	// Vercel's OpenAI-compatible Decisions API, named as such: its bare
	// /v1 stays the TypeSafe API it always was, a value a user may have set
	case catalog.VercelGateway(base) && uerr == nil && u.Path == "/v1/decisions":
		return ViaOpenAI
	case strings.HasSuffix(base, "/v4/ai"):
		return ViaVercelEval
	case h == "ai-gateway.vercel.sh" || strings.HasSuffix(base, "/typesafe") || strings.Contains(base, "/typesafe/v1"):
		return ViaVercel
	case h == "api.cloudflare.com" || strings.Contains(base+"/", "/client/v4/"):
		return ViaCloudflare
	}
	return ViaSystemOne
}

// Jev is the model a decision provider is asked with when the user picked
// none: TypeSafe's latest stable one, or the one Jev a gateway serves.
func (p *Provider) Jev() string {
	if p.IsRemoteMagpie() || p.IsPlugin() {
		if models := p.decideListed(); len(models) > 0 {
			return models[0].ID
		}
		return ""
	}
	switch p.DecideVia() {
	case ViaVercel, ViaVercelEval:
		return "typesafe-ai/jev"
	case ViaCloudflare:
		return CloudflareJev
	}
	if own := p.ownDecideModels(); len(own) > 0 {
		return own[0].ID
	}
	// OpenRouter's Jev is ~typesafe/jev-latest, in its list of decision
	// models; its Jev Router is a chat model
	if p.serverMarksDecisions() {
		// oMLX, MLX-Serve, Ollama and llama.cpp have no Jev of their own: their first decision
		// model, if any
		if ms := p.decideListed(); len(ms) > 0 {
			return ms[0].ID
		}
		return ""
	}
	if p.listsDecisions() || p.DecideOnly() && HostOf(strings.TrimSpace(p.ModelsURL)) == "openrouter.ai" {
		ms := p.decideListed()
		if i := slices.IndexFunc(ms, func(m catalog.Model) bool { return jevID(m.ID) }); i >= 0 {
			return ms[i].ID
		}
		return OpenRouterJev
	}
	// a gateway that serves conversations too names its Jev its own way
	// (OpenCode Zen's jev-1.13): the one its list has, the free one where
	// it is asked with no key of the user's
	if !p.DecideOnly() {
		if live, _, ok := catalog.LiveShared(p.ID); ok { // only read
			var jevs []string
			for _, m := range live {
				if jevID(m.ID) {
					jevs = append(jevs, m.ID)
				}
			}
			if len(jevs) > 0 {
				if p.IsOpenCode() && p.Key == OpenCodeAnonymousKey {
					if i := slices.IndexFunc(jevs, func(id string) bool { return strings.HasSuffix(id, "-free") }); i >= 0 {
						return jevs[i]
					}
				}
				return jevs[0]
			}
		}
	}
	return JevLatest
}

// decideModels are the models a decision provider offers: the vendor's
// list when fetched, else Jev's aliases (a gateway's one Jev), each with
// its window and whether it takes images where its vendor's docs say.
func (p *Provider) decideModels() []catalog.Model {
	ms := p.decideListed()
	// and the ones the user set to be asked on System One, first
	if set := p.decideSetModels(); len(set) > 0 {
		set = slices.DeleteFunc(set, func(m catalog.Model) bool {
			return slices.ContainsFunc(ms, func(l catalog.Model) bool { return l.ID == m.ID })
		})
		ms = append(set, ms...)
	}
	return withDecideFacts(p.currentDecisions(ms))
}

// A decision model's window and whether it reads images, as its vendor's
// docs give them where its list doesn't (ARNO on Discord: decision models
// showed neither on the Gateway list): Jev holds 32k tokens of state and
// reads text alone (TypeSafe's docs; OpenRouter's and Vercel's lists say
// 32000 too), Cloudflare's Clef and Clef 2 65,536, Clef Flash 24,576 and
// Clef Omni 64,000, all with images (their model pages),
// Bailian's decision model 268,288.
type decideFact struct {
	context int
	images  bool
}

func decideFactOf(id string) (decideFact, bool) {
	last := strings.ToLower(id[strings.LastIndex(id, "/")+1:])
	last = strings.TrimPrefix(last, "~")
	switch {
	case jevID(id):
		return decideFact{context: 32_000}, true
	case last == "clef" || last == "clef-2":
		return decideFact{context: 65_536, images: true}, true
	case last == "clef-flash":
		return decideFact{context: 24_576, images: true}, true
	case last == "clef-omni":
		return decideFact{context: 64_000, images: true}, true
	case last == BailianDecision || last == bailianDecisionPreview:
		// "上下文长度 268,288" (its model page, decision-model-stable);
		// it reads images at the top of a request (image, images), which
		// magpie's System One carries to no Bailian model yet
		return decideFact{context: 268_288}, true
	case googleDecisionID(last):
		// "up to 262,144 tokens" of text, images, video, audio and PDFs
		// (gemini-decision-1's model page); the Decisions API's limit
		// of 262,144 tokens and its inputs are the same for every one of
		// them (its docs on 12-16 name gemini-decision-2 too)
		return decideFact{context: 262_144, images: true}, true
	case strings.HasPrefix(strings.ToLower(id), "perplexity-ai/"):
		// Perplexity's decider as NVIDIA NIM hosts it: "the hosted
		// Preview API … accepts text state" alone, its window not given
		// (build.nvidia.com's model card)
		return decideFact{}, true
	case strings.HasPrefix(last, "pplx-decider"):
		// Perplexity's: "256K-token context; text and images" (its docs;
		// OpenRouter's list says 262,144 and images too)
		return decideFact{context: 262_144, images: true}, true
	case last == ArkDecision:
		// its window on System One is not documented; an image in the
		// request was left unread on 11-01 (a red square asked "is it
		// red?" came back 0.48, its input tokens as for no image)
		return decideFact{}, true
	}
	return decideFact{}, false
}

// withDecideFacts fills in the window and images of the decision models
// it knows that a list left unsaid; what a list said is kept.
func withDecideFacts(ms []catalog.Model) []catalog.Model {
	// in place: each caller hands it a list of its own (decideListed's are
	// built or copied for the call), and a copy of it was a third of what
	// the deciders cost each load of the Routing page
	for i, m := range ms {
		f, ok := decideFactOf(m.ID)
		if !ok {
			continue
		}
		if m.Context == 0 {
			ms[i].Context = f.context
		}
		if m.ImageInput == nil {
			in := f.images
			ms[i].ImageInput, ms[i].Images = &in, in
		}
	}
	return ms
}

func (p *Provider) decideListed() []catalog.Model {
	if p.IsRemoteMagpie() {
		live, _, _ := catalog.Live(p.ID)
		// Live returns a filtered copy, so it can be compacted in place.
		return slices.DeleteFunc(live, func(m catalog.Model) bool { return !m.Decides })
	}
	if p.bailianApart() {
		return p.ownDecideModels()
	}
	if p.IsPlugin() {
		// the plugin's list is the account's, never a guessed Jev alias
		return p.pluginDecisions()
	}
	if p.listsDecisions() && !p.DecideOnly() {
		if live, _, ok := catalog.Live(decisionsID(p.ID)); ok && len(live) > 0 {
			return live
		}
		if p.serverMarksDecisions() {
			return nil // none until its server says which
		}
		return []catalog.Model{{ID: OpenRouterJev, Name: "Jev"}}
	}
	if p.DecideOnly() {
		if live, _, ok := catalog.Live(p.ID); ok && len(live) > 0 {
			// a Bailian list fetched before 12-15 names the preview id
			return p.currentDecisions(live)
		}
	} else if live, _, ok := catalog.LiveShared(p.ID); ok && len(live) > 0 {
		// the few decision models among a gateway's chat ones, read from
		// the list as read: a copy of it all, and the list looked through
		// again for each model's marker, was ~3 MB each time the deciders
		// were listed for a gateway of 300 models
		marked := map[string]bool{}
		for _, m := range live {
			if m.Decides {
				marked[m.ID] = true
			}
		}
		var out []catalog.Model
		for _, m := range live {
			if p.decidesModel(m.ID, func() bool { return marked[m.ID] }) {
				out = append(out, m)
			}
		}
		return out
	}
	switch p.DecideVia() {
	case ViaCloudflare:
		return slices.Clone(cloudflareDecideModels)
	case ViaVercel, ViaVercelEval:
		return []catalog.Model{{ID: p.Jev(), Name: "Jev"}}
	}
	if own := p.ownDecideModels(); len(own) > 0 {
		return own
	}
	return []catalog.Model{{ID: JevLatest, Name: "Jev"}, {ID: "jev-preview", Name: "Jev (preview)"}}
}

// vercelTypeSafe is the root of Vercel's TypeSafe API that p's base names,
// as its docs give it (…/typesafe) or with /v1 or /v1/systemone after it;
// the gateway's bare host, or its OpenAI /v1, is taken for its /typesafe.
func (p *Provider) vercelTypeSafe() string {
	base := strings.TrimRight(p.Decide, "/")
	for _, s := range []string{"/systemone", "/models", "/v1"} {
		base = strings.TrimSuffix(base, s)
	}
	if u, err := url.Parse(base); err == nil && strings.Trim(u.Path, "/") == "" {
		base = strings.TrimRight(base, "/") + "/typesafe"
	}
	return base
}

// DecideURL is where a question for p's decision API is posted. Workers
// AI's is under an account: the one its base names, else the one the
// token belongs to, looked up once.
func (p *Provider) DecideURL(ctx context.Context) (string, error) {
	ctx = p.Via(ctx)
	switch p.DecideVia() {
	case ViaVercel:
		return p.vercelTypeSafe() + "/v1/systemone", nil
	case ViaVercelEval:
		return strings.TrimRight(p.Decide, "/") + "/evaluation-model", nil
	case ViaCloudflare:
		api, acct := p.cloudflareBase()
		if acct == "" {
			var err error
			if acct, err = p.cloudflareAccount(ctx); err != nil {
				return "", err
			}
		}
		return api + "/accounts/" + acct + "/ai/run", nil
	case ViaGoogle:
		return strings.TrimSuffix(strings.TrimRight(p.Decide, "/"), "/decisions") + "/decisions", nil
	case ViaOpenAI:
		if p.decidesAtDecisions() {
			// the user's Decisions URL, as /v1/decisions asks it
			return p.DecisionsBase() + "/decisions", nil
		}
		// OpenAI's API is under /v1; a base given as the bare host is too
		return underV1(strings.TrimSuffix(strings.TrimRight(p.Decide, "/"), "/decisions")) + "/decisions", nil
	case ViaPerplexity, ViaNVIDIA:
		// both under /v1, a base given as the bare host too
		return underV1(strings.TrimSuffix(strings.TrimRight(p.Decide, "/"), "/decisions")) + "/decisions", nil
	}
	// a base given as the endpoint itself (a vendor's …/v1/decisions,
	// leon38998 on Discord: Perplexity's was asked at
	// …/v1/decisions/systemone, a 404) is asked there
	if decideEndpoint(p.Decide) {
		return strings.TrimRight(p.Decide, "/"), nil
	}
	return p.Decide + "/systemone", nil
}

// decideEndpoint reports whether a System One base is given as the
// endpoint itself, its path ending in /decisions or /systemone (any case):
// posted to as it is, never with /systemone after it. DecideBase takes a
// /systemone off as a base is saved; one saved before, or a /decisions,
// is kept.
func decideEndpoint(base string) bool {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		return false
	}
	path := strings.ToLower(u.Path)
	return strings.HasSuffix(path, "/decisions") || strings.HasSuffix(path, "/systemone")
}

// decideRoot is p's decision base without the endpoint a user may have
// given it as (decideEndpoint): what GET …/models is asked under.
func (p *Provider) decideRoot() string {
	base := strings.TrimRight(p.Decide, "/")
	if !decideEndpoint(base) {
		return p.Decide
	}
	return base[:strings.LastIndex(base, "/")]
}

// DecideProtocol is the protocol p's decision API is signed as: Google's
// as its Gemini API (x-goog-api-key, where a key as a Bearer token is
// turned away, "Expected OAuth 2 access token"), every other as chat
// completions.
func (p *Provider) DecideProtocol() Protocol {
	if p.DecideVia() == ViaGoogle {
		return Gemini
	}
	return Chat
}

// DecideModelURL is where a question for model is posted: DecideURL, or,
// for a Clef on Workers AI, its own run under it.
func (p *Provider) DecideModelURL(ctx context.Context, model string) (string, error) {
	u, err := p.DecideURL(ctx)
	if err == nil && p.DecideVia() == ViaCloudflare && CloudflareClef(model) {
		u += "/" + model
	}
	return u, err
}

// cloudflareBase splits p's Workers AI base into Cloudflare's API
// (…/client/v4) and the account it names, if any. Cloudflare's docs give
// …/client/v4/accounts/$CLOUDFLARE_ACCOUNT_ID/ai/run, and a token made
// for Workers AI alone may not list /accounts, so a base with an account
// in it, /ai/run after it or not, is asked there as it is. A placeholder
// left in ($CLOUDFLARE_ACCOUNT_ID, {account_id}, <id>, :id) names none.
//
// The account may be named in the chat address instead (cloudflare_ai.go).
func (p *Provider) cloudflareBase() (api, account string) {
	split := func(base string) (string, string) {
		base = strings.TrimRight(base, "/")
		i := strings.Index(base, "/accounts")
		if i < 0 {
			return base, ""
		}
		rest := strings.TrimPrefix(strings.TrimPrefix(base[i:], "/accounts"), "/")
		account, _, _ := strings.Cut(rest, "/")
		if noAccountNamed(account) {
			account = ""
		}
		return base[:i], account
	}
	api, account = split(p.Decide)
	if p.IsCloudflareAI() && p.Chat != "" && (api == "" || account == "") {
		chatAPI, named := split(p.Chat)
		if api == "" {
			api = chatAPI
		}
		if api == chatAPI {
			account = cmp.Or(account, named)
		}
	}
	return api, account
}

// cfAccounts are the Cloudflare accounts found for each token.
var cfAccounts = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

// cfNoAccount says how to name the account when the token can't list it.
const cfNoAccount = "put your account ID in the endpoint: https://api.cloudflare.com/client/v4/accounts/<account ID>/ai/run"

// cloudflareAccount is the account p's API token works in: the first it
// can see, which for a token made for one account is that one.
func (p *Provider) cloudflareAccount(ctx context.Context) (string, error) {
	api, _ := p.cloudflareBase()
	cfAccounts.Lock()
	id, ok := cfAccounts.m[api+"\x00"+p.Key]
	cfAccounts.Unlock()
	if ok {
		return id, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/accounts", nil)
	if err != nil {
		return "", err
	}
	if err := p.Sign(ctx, req, Chat, nil); err != nil {
		return "", err
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %v", p.Name, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusForbidden {
		// a token that may not list accounts, as one for Workers AI alone
		return "", fmt.Errorf("%s: %s; for a token only for Workers AI, %s", p.Name, APIError(b, res.Status), cfNoAccount)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", p.Name, APIError(b, res.Status))
	}
	var out struct {
		Result []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if json.Unmarshal(b, &out) != nil || len(out.Result) == 0 || out.Result[0].ID == "" {
		return "", fmt.Errorf("%s: the API token lists no account; make one with Workers AI access, or %s", p.Name, cfNoAccount)
	}
	id = out.Result[0].ID
	cfAccounts.Lock()
	cfAccounts.m[api+"\x00"+p.Key] = id
	cfAccounts.Unlock()
	return id, nil
}

// Deciders are the models of the decision providers ready now, as a
// group's classifier names them: every one the gateway answers.
func Deciders() []Entry {
	return deciders(nil)
}

// OfferedDeciders are the Deciders a routing group's pickers and templates
// offer: of a provider whose decision models are listed beside its chat
// models (OpenRouter's, a plugin's, a remote magpie's), with picks saved,
// those among the picks alone, as its editor shows the
// rest unpicked (coeo91 on Discord: two OpenRouter models picked, and a
// new group's picker listed OpenRouter's twenty-odd decision models after
// them). With none picked every one is offered, as before, or on Free only
// (Provider.FreeOnly) every one its list marks free. keep, when
// given, says a decision model a group names already, offered whatever
// the picks, so a group made of one before reads as it did. A vendor's
// own one decision model beside its chat models (a Bailian plan's, Ark's
// pay as you go) is offered whatever the picks.
func OfferedDeciders(keep func(id string) bool) []Entry {
	if keep == nil {
		keep = func(string) bool { return false }
	}
	return deciders(keep)
}

// ListedDeciders are the OfferedDeciders given out by a list of them: to
// another magpie (DecidersHeader), to Pi's extension and to an agent
// plugin's connect. A provider kept for routing groups alone
// (Provider.Unlisted) is left out, as it is of an agent's list of chat
// models (Mahiro on Discord: "Only through routing groups" ticked, and its
// decision models in the other magpie's list still). magpie's own pickers
// take OfferedDeciders: a group is where such a provider is used.
func ListedDeciders() []Entry {
	return slices.DeleteFunc(OfferedDeciders(nil), func(e Entry) bool { return e.Provider.Unlisted })
}

// PickerDeciders are the OfferedDeciders a picker of a decision model
// offers: a routing group's, and a model's Effort in its Model settings
// (ModelEffortBy). One a group names already, as a member or a
// classifier, or that decides a model's effort, is offered whatever the
// picks, so what was picked before still reads as a decision model. It is
// the one list both pickers take (GoldenLoaf12h on X: Effort made its own
// in the page and missed a Jev the routing groups offered).
func PickerDeciders() []Entry {
	named := map[string]bool{}
	for _, g := range sharedGroups() {
		for _, m := range g.Members {
			named[m] = true
		}
		for _, c := range g.Classifiers() {
			named[c] = true
		}
	}
	for _, by := range heldSettings().ModelEffortDeciders {
		named[by] = true
	}
	return OfferedDeciders(func(id string) bool { return named[id] })
}

// deciders are Deciders, less the unpicked ones keep doesn't name when
// keep is given.
func deciders(keep func(id string) bool) []Entry {
	var out []Entry
	s := settings.Load()
	off := disabledNow()
	for _, p := range All() {
		if !p.Decides() || !p.On() || p.ServesNone() && !p.DecideOnly() {
			continue
		}
		// Exposed only where it is what's offered: built for a provider
		// whose decideModels are offered instead, it was its whole list
		// decorated for nothing, twice a load of the Routing page
		var ms []catalog.Model
		if p.DecideOnly() || !(!p.picking() || p.listsDecisions() || p.bailianApart() || p.IsRemoteMagpie() || p.IsPlugin()) {
			ms = p.Exposed()
		} else {
			ms = p.decideModels() // the conversation picker's limit does not hide Jev
			// a vendor's own one decision model (Bailian's, Ark's) is no
			// list to pick from: its chat models picked, it is offered
			// still, as nothing in the picks says it isn't wanted
			if keep != nil && p.picking() && !p.bailianApart() {
				chosen := p.Models
				if len(p.Match) > 0 {
					chosen = append(slices.Clone(p.Models), p.MatchedOf(ms, p.Models)...)
				}
				ms = slices.DeleteFunc(ms, func(m catalog.Model) bool { // decideModels' own list
					return !slices.Contains(chosen, m.ID) && !keep(p.ID+"/"+m.ID)
				})
			} else if keep != nil && !p.picking() && p.FreeOnly {
				// Free only says it of every model the vendor lists: a paid
				// decision model is no more offered than a paid chat model
				// (Mahiro on Discord: OpenRouter on Free only, and its paid
				// decision models listed to another magpie)
				free := p.FreeOf(&s, ms)
				ms = slices.DeleteFunc(ms, func(m catalog.Model) bool {
					return !slices.ContainsFunc(free, func(f catalog.Model) bool { return f.ID == m.ID }) && !keep(p.ID+"/"+m.ID)
				})
			}
		}
		for _, m := range ms {
			if p.isDecision(m) && !off(p.ID, m.ID) { // a disabled one isn't offered (#1867)
				if p.IsRemoteMagpie() {
					out = append(out, sharedEntry(&p, m, &s))
				} else {
					// what it takes as an agent's list gives it (Pi's
					// classifiers, #7521): Google's and a Clef's images too
					images, imageInput := imagesIn(&p, m, &s)
					out = append(out, Entry{ID: p.ID + "/" + m.ID, Model: m.ID, Name: m.Name, Provider: &p,
						Images: images, ImageInput: imageInput, Inputs: InputsOf(m)})
				}
			}
		}
	}
	return out
}

// IsDecider reports whether a classifier ("provider/model") is a decision
// provider's model.
func IsDecider(id string) bool {
	p, model, _, ok := resolveRef(id) // only read
	return ok && p.DecidesModel(model)
}

// RouteDecider is the decision provider a System One model names, and the
// model that provider is asked with. The name's prefix is the provider
// (gptload-jev/jev-latest, vercel-jev/typesafe-ai/jev). A bare Jev id goes
// to the only provider that can answer it, as that provider names Jev.
func RouteDecider(model string) (Provider, string, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return Provider{}, "", decideBadRequest("a System One request names no model")
	}
	var on []Provider
	for _, p := range All() {
		if p.Decides() && p.On() {
			on = append(on, p)
		}
	}
	if pid, rest, ok := strings.Cut(model, "/"); ok && rest != "" {
		if p, ok := deciderByID(pid); ok {
			if !p.On() {
				return Provider{}, "", decideBadRequest("%s is switched off in magpie", p.Name)
			}
			m, ok := resolveDecideModel(p, rest)
			if !ok {
				return Provider{}, "", decideBadRequest("%s is not a model of %s", rest, p.Name)
			}
			return p, m, nil
		}
	}
	if p, ok := deciderByID(model); ok {
		if !p.On() {
			return Provider{}, "", decideBadRequest("%s is switched off in magpie", p.Name)
		}
		if m := p.Jev(); m != "" {
			return p, m, nil
		}
		return Provider{}, "", decideBadRequest("%s lists no decision models", p.Name)
	}
	var listed []Provider
	for _, p := range on {
		for _, m := range p.decideModels() {
			if m.ID == model {
				listed = append(listed, p)
				break
			}
		}
	}
	switch len(listed) {
	case 1:
		return listed[0], model, nil
	case 0:
	default:
		return Provider{}, "", decideAmbiguous(model, listed)
	}
	type hit struct {
		p Provider
		m string
	}
	var hits []hit
	for _, p := range on {
		if m, ok := resolveDecideModel(p, model); ok {
			hits = append(hits, hit{p, m})
		}
	}
	switch len(hits) {
	case 1:
		return hits[0].p, hits[0].m, nil
	case 0:
		if len(on) == 0 {
			return Provider{}, "", decideNotFound("magpie has no Jev provider")
		}
		return Provider{}, "", decideNotFound("magpie knows no Jev model %q; name the provider before it, like %s/%s", model, on[0].ID, on[0].Jev())
	default:
		ps := make([]Provider, len(hits))
		for i, h := range hits {
			ps[i] = h.p
		}
		return Provider{}, "", decideAmbiguous(model, ps)
	}
}

func decideAmbiguous(model string, ps []Provider) error {
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.ID + "/" + model
	}
	sort.Strings(names)
	return decideBadRequest("%s is served by more than one Jev provider; name it %s", model, strings.Join(names, " or "))
}

// decideRouteError is a System One routing failure, with the HTTP status
// magpie answers.
type decideRouteError struct {
	msg    string
	status int
}

func (e *decideRouteError) Error() string { return e.msg }

func decideBadRequest(format string, a ...any) error {
	return &decideRouteError{fmt.Sprintf(format, a...), http.StatusBadRequest}
}

func decideNotFound(format string, a ...any) error {
	return &decideRouteError{fmt.Sprintf(format, a...), http.StatusNotFound}
}

// DecideRouteStatus is the HTTP status a System One request gets for err
// from RouteDecider: 400 when the model is named badly, 404 when magpie
// has no such Jev provider.
func DecideRouteStatus(err error) int {
	var e *decideRouteError
	if errors.As(err, &e) {
		return e.status
	}
	if err == nil {
		return http.StatusOK
	}
	return http.StatusNotFound
}

// resolveDecideModel is the model p is asked with for name: one it lists,
// else the one name a gateway serves Jev as when the request used TypeSafe's
// jev-latest (Vercel: typesafe-ai/jev, Cloudflare: typesafe/jev). Preview
// and other unlisted names are none: the channel has no such model.
func resolveDecideModel(p Provider, name string) (string, bool) {
	if !p.DecidesModel(name) {
		return "", false
	}
	if sent := p.DecideModelSent(name); sent != name {
		return sent, true // Bailian's preview id, as saved before 12-15
	}
	for _, m := range p.decideModels() {
		if m.ID == name {
			return name, true
		}
	}
	if name == p.Jev() || p.openRouterVariant(name) || vendorNamesDecision(p.Decide, name) {
		// a later decision model of Google's family, asked by its name
		// before the provider's list is fetched again, is Google's to
		// answer
		return name, true
	}
	// a gateway lists one Jev, named its own way; jev-latest is that model
	if p.DecideVia() != ViaSystemOne && strings.EqualFold(name, JevLatest) {
		return p.Jev(), true
	}
	return "", false
}

// deciderByID is the decision provider whose id is id, on or off.
func deciderByID(id string) (Provider, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, p := range All() {
		if p.Decides() && p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// fetchDecide lists the models a decision provider's key can use:
// {"models":[{"name":…,"description":…}]}. A gateway lists Jev among
// every other model, so its key is checked instead (Vercel's by its
// TypeSafe API's models, or its credits; Cloudflare's by the named
// account's Workers AI models, or by finding its account) and Jev is the
// model.
func (p *Provider) fetchDecide(ctx context.Context) ([]catalog.Model, error) {
	if p.IsRemoteMagpie() {
		if _, err := p.fetch(ctx); err != nil {
			return nil, err
		}
		return p.decideModels(), nil
	}
	if p.IsPlugin() {
		// a plugin lists its decision models with its others and answers
		// no list of its own at the decision base: the first is asked the
		// smallest question, through its fetch, which is what checks it
		ms := p.decideModels()
		if len(ms) == 0 {
			return nil, fmt.Errorf("%s's plugin lists no decision models", p.Name)
		}
		if err := p.AskSystemOne(ctx, ms[0].ID); err != nil {
			return nil, err
		}
		return ms, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// a provider that marks its decision models in the list of its chat
	// models (OpenCode Go's "type": "decision") answers no list of its own
	// at its decision base: Go's System One API gives an empty 404 to a GET
	// of its /models, which the provider's test took for the key's fault
	// (decide ✗ under a key that answers there). The models its list marks
	// are the ones, the first asked the smallest question, as a plugin's is
	// (Workers AI's key is checked at no cost, below)
	if !p.DecideOnly() && !p.listsDecisions() && !p.IsCloudflareAI() && p.liveMarksDecisions() {
		if ms := p.decideModels(); len(ms) > 0 {
			if err := p.AskSystemOne(ctx, ms[0].ID); err != nil {
				return nil, err
			}
			return ms, nil
		}
	}
	switch p.DecideVia() {
	case ViaVercel:
		if err := p.checkKey(ctx, p.vercelTypeSafe()+"/v1/models"); err != nil {
			return nil, err
		}
		return p.decideModels(), nil
	case ViaVercelEval:
		if err := p.checkKey(ctx, strings.TrimSuffix(strings.TrimRight(p.Decide, "/"), "/v4/ai")+"/v1/credits"); err != nil {
			return nil, err
		}
		return p.decideModels(), nil
	case ViaCloudflare:
		if api, acct := p.cloudflareBase(); acct != "" {
			if err := p.checkKey(ctx, api+"/accounts/"+acct+"/ai/models/search?per_page=1"); err != nil {
				return nil, err
			}
		} else if _, err := p.cloudflareAccount(ctx); err != nil {
			return nil, err
		}
		return p.decideModels(), nil
	}
	// the list where the user said its models are, asked as given, query
	// and all (ARNO on Discord: OpenRouter's decision models are at
	// …/models?output_modalities=decisions; its /models lists chat models
	// only, and only Jev's of those were kept): every model in it is one
	list, all := p.decideRoot()+"/models", false
	if u := strings.TrimSpace(p.ModelsURL); u != "" && p.DecideOnly() {
		list, all = u, true
	} else if u := openRouterDecisions(p.Decide); u != "" {
		list, all = u, true
	} else if p.omlxDecides() {
		list = omlxDecisions(p.Decide)
	} else if p.mlxServeDecides() {
		list = mlxServeDecisions(p.Decide)
	} else if p.ollamaDecides() {
		list = ollamaDecisions(p.Decide)
	} else if p.llamaCppDecides() {
		list = llamaCppDecisions(p.Decide)
	} else if len(vendorDecisions(p.Decide)) > 0 {
		// Bailian, Ark and NVIDIA list their chat models only, and
		// Perplexity none: the decision model is asked
		return p.decideAsked(ctx)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, list, nil)
	if err != nil {
		return nil, err
	}
	if err := p.Sign(ctx, req, p.DecideProtocol(), nil); err != nil {
		return nil, err
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	// a vendor's own decision model, picked by name, is asked when its
	// list isn't there or doesn't name it
	own := len(p.ownDecideModels()) > 0
	if res.StatusCode != http.StatusOK {
		if own && res.StatusCode != http.StatusUnauthorized && res.StatusCode != http.StatusForbidden {
			return p.decideAsked(ctx)
		}
		return nil, p.decideFailed(http.MethodGet, list, res.StatusCode, b)
	}
	if p.omlxDecides() {
		// none is an answer too: the server has no decision model now
		ms, err := listedOMLXDecide(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", p.Name, err)
		}
		return ms, catalog.SaveLive(decisionsID(p.ID), p.Decide, ms)
	}
	if p.mlxServeDecides() {
		// none is an answer too: the server has no decision model now
		ms, err := listedMLXServeDecide(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", p.Name, err)
		}
		return ms, catalog.SaveLive(decisionsID(p.ID), p.Decide, ms)
	}
	if p.ollamaDecides() {
		// none is an answer too: no model of the server's is one
		ms, err := listedOllamaDecide(p.Decide, b)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", p.Name, err)
		}
		return ms, catalog.SaveLive(decisionsID(p.ID), p.Decide, ms)
	}
	if p.llamaCppDecides() {
		// none is an answer too: no model loaded in the server is one
		ms, err := listedLlamaCppDecide(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", p.Name, err)
		}
		return ms, catalog.SaveLive(decisionsID(p.ID), p.Decide, ms)
	}
	ms, err := listedDecide(b, all)
	if (err != nil || len(ms) == 0) && own {
		return p.decideAsked(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %s", p.Name, err)
	}
	if len(ms) == 0 {
		return nil, fmt.Errorf("%s lists no models", p.Name)
	}
	if !p.DecideOnly() {
		if p.listsDecisions() {
			return ms, catalog.SaveLive(decisionsID(p.ID), p.Decide, ms)
		}
		return ms, nil // do not replace a mixed provider's full model list
	}
	return ms, catalog.SaveLive(p.ID, p.Decide, ms)
}

// decideAsked is a System One provider's own models once the first of
// them answered the smallest question, a yes-or-no, at POST …/systemone:
// what checks its key and model when no list names them.
func (p *Provider) decideAsked(ctx context.Context) ([]catalog.Model, error) {
	ms := p.ownDecideModels()
	if len(ms) == 0 {
		ms = []catalog.Model{{ID: p.Jev()}}
	}
	if err := p.AskSystemOne(ctx, ms[0].ID); err != nil {
		return nil, err
	}
	if !p.DecideOnly() {
		return ms, nil
	}
	return ms, catalog.SaveLive(p.ID, p.Decide, ms)
}

// AskSystemOne sends model the smallest System One question at p's
// decision API, and says why it wasn't answered.
func (p Provider) AskSystemOne(ctx context.Context, model string) error {
	// the model's own headers, and its own proxy (modelproxy.go)
	ctx = WithModel(ctx, p.ID, model)
	if ModelProxy(p.ID, model) != "" {
		ctx = p.Via(ctx)
	}
	if pat, off := ModelDisabled(&p, model); off { // never asked (#1867)
		return fmt.Errorf("model %s/%s is disabled in magpie (it matches %q)", p.ID, model, pat)
	}
	// Bailian's preview id, saved before 12-15, goes as decision-model,
	// and is held to the disabled list under that id too
	if sent := p.DecideModelSent(model); sent != model {
		if pat, off := ModelDisabled(&p, sent); off {
			return fmt.Errorf("model %s/%s is disabled in magpie (it matches %q)", p.ID, sent, pat)
		}
		model = sent
	}
	u, err := p.DecideModelURL(ctx, model)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"model": model,
		"state":     map[string]any{"text": "ping"},
		"questions": map[string]any{"ok": map[string]any{"type": "noul", "instructions": "Is this a test?"}}})
	via := p.DecideVia()
	body, names := DecideAskNamed(via, model, body)
	req, err := http.NewRequestWithContext(probelog.WithModel(ctx, model), http.MethodPost, u, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	p.DecideHeaders(req.Header)
	if err := p.Sign(ctx, req, p.DecideProtocol(), nil); err != nil {
		return err
	}
	// a plugin's goes through its fetch (Do), at plugin://<id>/v1/systemone
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		return fmt.Errorf("%s: %v", p.Name, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	status, b := DecideResult(via, model, res.StatusCode, b)
	if status < 300 {
		b = names.Answer(b)
	}
	if status != http.StatusOK {
		return p.decideFailed(http.MethodPost, u, status, b)
	}
	var out struct {
		Answers map[string]json.RawMessage `json:"answers"`
	}
	if json.Unmarshal(b, &out) != nil || len(out.Answers) == 0 {
		return fmt.Errorf("%s: no System One answers at POST %s", p.Name, shownURL(u))
	}
	return nil
}

// DecideError is a decision API's answer that wasn't 200, as a test shows
// it: Status is the vendor's, and the message names the request's method
// and URL (bbdzdll15 on X asked whether a model's test was a GET, its 404
// saying neither).
type DecideError struct {
	Status int
	msg    string
}

func (e *DecideError) Error() string { return e.msg }

// decideFailed is the DecideError for status and body b, from a request
// of method at u. A 404 or 405 that isn't the API's own JSON (none, a
// web page, a router's "404 page not found") is the URL's: it says where
// the System One URL should point. One in the vendor's JSON (a model it
// doesn't serve) is left to its words.
func (p Provider) decideFailed(method, u string, status int, b []byte) error {
	line := fmt.Sprintf("%d %s", status, http.StatusText(status))
	said := APIError(b, line)
	if strings.EqualFold(strings.TrimSpace(said), http.StatusText(status)) {
		said = line // a body that is its status's words alone
	} else if !strings.HasPrefix(said, line) {
		said = line + ": " + said
	}
	msg := fmt.Sprintf("%s: %s %s answered %s", p.Name, method, shownURL(u), said)
	if t := bytes.TrimSpace(b); (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) && !(len(t) > 0 && t[0] == '{' && json.Valid(t)) {
		msg += " — " + decideRootHint(u)
	}
	return &DecideError{Status: status, msg: msg}
}

// decideRootHint says what a System One URL is, for a 404 at u: the API's
// root, which POST …/systemone and GET …/models are asked under.
func decideRootHint(u string) string {
	h := "the System One URL is the API's root that POST …/systemone and GET …/models are asked under (most end in /v1), or the endpoint itself ending in /systemone or /decisions"
	if HostOf(u) == "openrouter.ai" {
		h += "; OpenRouter's is https://openrouter.ai/api/v1"
	}
	return h
}

// shownURL is u as an error shows it: no user, password or fragment, and
// its query only where every name in it is one magpie asks a list with,
// so a key typed into the URL is never shown.
func shownURL(u string) string {
	x, err := url.Parse(u)
	if err != nil {
		return HostOf(u)
	}
	x.User, x.Fragment, x.RawFragment = nil, "", ""
	for k := range x.Query() {
		if k != "output_modalities" && k != "per_page" {
			x.RawQuery = ""
			break
		}
	}
	return x.String()
}

// listedDecide reads a decision provider's model list. TypeSafe's is
// {"models":[{"name":…}]}. A gateway in front of Jev often answers
// OpenAI's instead, {"data":[{"id":…}]}, and that list is every model
// it serves, so an id counts only when it is Jev's: "jev…" or "…/jev…".
// Names, when the list has any, are kept as they are. With all, every id
// counts: a list the user pointed at is of decision models already.
func listedDecide(b []byte, all bool) ([]catalog.Model, error) {
	var out struct {
		Models []struct {
			Name string `json:"name"`
			listedFacts
		} `json:"models"`
		Data []listedFacts `json:"data"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("not a model list")
	}
	var ms []catalog.Model
	for _, m := range out.Models {
		if m.Name != "" {
			ms = append(ms, m.model(m.Name))
		}
	}
	if len(ms) > 0 {
		return ms, nil
	}
	seen := map[string]bool{}
	take := func(m listedFacts) {
		if m.ID == "" || seen[m.ID] || !all && !jevID(m.ID) {
			return
		}
		seen[m.ID] = true
		ms = append(ms, m.model(m.ID))
	}
	for _, m := range out.Data {
		take(m)
	}
	for _, m := range out.Models {
		take(m.listedFacts)
	}
	return ms, nil
}

// listedFacts is a decision model as an OpenAI-shaped list gives it, with
// its window and input as OpenRouter's (context_length,
// architecture.input_modalities) or Vercel's (context_window,
// modalities.input) say them, where they do.
type listedFacts struct {
	ID            string `json:"id"`
	ContextLength int    `json:"context_length"`
	ContextWindow int    `json:"context_window"`
	Architecture  struct {
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
	Modalities struct {
		Input []string `json:"input"`
	} `json:"modalities"`
}

func (f listedFacts) model(name string) catalog.Model {
	m := catalog.Model{ID: name, Name: name, Context: cmp.Or(f.ContextLength, f.ContextWindow)}
	if in := cmp.Or(len(f.Architecture.InputModalities), len(f.Modalities.Input)); in > 0 {
		images := slices.Contains(catalog.Kinds(f.Architecture.InputModalities), "image") || slices.Contains(catalog.Kinds(f.Modalities.Input), "image")
		m.ImageInput, m.Images = &images, images
	}
	return m
}

// jevID reports whether id names Jev: a path segment that is "jev" or
// "jev-…" (jev-latest, typesafe/jev, typesafe-ai/jev), not jevons or jevx.
func jevID(id string) bool {
	id = strings.ToLower(id)
	for {
		seg, rest, ok := strings.Cut(id, "/")
		if seg == "jev" || strings.HasPrefix(seg, "jev-") {
			return true
		}
		if !ok {
			return false
		}
		id = rest
	}
}

// checkKey gets u with p's key, which answers only a key that works.
func (p *Provider) checkKey(ctx context.Context, u string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if err := p.Sign(ctx, req, p.DecideProtocol(), nil); err != nil {
		return err
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return fmt.Errorf("%s: %v", p.Name, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return p.decideFailed(http.MethodGet, u, res.StatusCode, b)
	}
	return nil
}

// testDecide asks the decision API for its models (or checks its key),
// the one call it answers that costs nothing.
func (p *Provider) testDecide(ctx context.Context) []Result {
	t0 := time.Now()
	r := Result{Protocol: "decide", Model: p.Jev()}
	ms, err := p.fetchDecide(ctx)
	r.Millis = time.Since(t0).Milliseconds()
	if err != nil {
		r.Error = err.Error()
		if de := (*DecideError)(nil); errors.As(err, &de) {
			r.Status = de.Status
		}
		return []Result{r}
	}
	r.OK, r.Status = true, http.StatusOK
	if len(ms) > 0 {
		r.Model = ms[0].ID
	}
	return []Result{r}
}
