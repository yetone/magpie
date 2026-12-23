package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// KindDecision is the kind of model OpenAI's Decisions API is asked of
// (serveRetrieval's "decisions"): a group of it is the providers that
// can serve the API and list the model (servesKind), and an OpenAI key's
// are listed as /v1/models?kind=decision and on the Gateway page
// (retrievalObjects).
const KindDecision = "decision"

// decide serves POST /v1/decisions, OpenAI's Decisions API: a model, an
// input shared by every question (text, images, a conversation's items)
// and up to 400 questions, each answered with a probability, a choice or
// a score. Like embeddings it is no chat, so it is not translated: the
// body goes as the agent sent it to a provider that can serve the API
// (canDecide), at its OpenAI-style base + /decisions (Azure's
// /openai/v1/decisions), and the answer comes back as it said it. The
// API isn't streamed, and bills input tokens only. A model that answers
// System One instead is asked there, translated (decideBySystemOne).
func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	body, admitted := s.requestBody(w, r, provider.Chat)
	if !admitted {
		return
	}
	start := time.Now()
	var req map[string]json.RawMessage
	if json.Unmarshal(body, &req) != nil || req == nil {
		writeError(w, provider.Chat, 400, "the body isn't a JSON object")
		return
	}
	// System One's own body, a state and a map of questions (leon38998 on
	// Discord, #4157): Perplexity's and NVIDIA's /v1/decisions take it as
	// it is, and their SDKs send it here. It is a System One request, not
	// one to translate; OpenAI's has an input and a list of questions
	if systemOneShaped(req) {
		s.serveSystemOneBody(w, r, body)
		return
	}
	var asked string
	json.Unmarshal(req["model"], &asked)
	if asked == "" {
		writeError(w, provider.Chat, 400, "name the model: \"model\" is a magpie model id, as /v1/models lists them (OpenAI's Decisions API takes gpt-6-luna)")
		return
	}
	// a decision model that answers System One, not this API (Bailian's
	// decision-model, Ark's, a Jev, a Clef, a plugin's, or a
	// group of them): asked there, the request and its answer
	// translated (decisions_systemone.go). One that serves this API
	// itself (another magpie) is asked here, as it was.
	if ts, ok := systemOneTargets(asked); ok && !slices.ContainsFunc(ts, func(t systemOneTarget) bool { return canDecide(t.p) }) {
		s.decideBySystemOne(w, r, req, asked, ts)
		return
	}
	// a model its plugin marks without saying decide (#10344) is told
	// what the plugin leaves out, not that the Decisions API isn't served
	if msg := pluginDecideUnsaid(asked); msg != "" && nameTold(r, asked) {
		writeError(w, provider.Chat, http.StatusBadRequest, msg)
		return
	}
	s.serveRetrieval(w, r, "/decisions", "decisions", start, asked, &decisionRequest{jsonRetrieval{req: req}})
}

// pluginDecideUnsaid is the 400's message for a model its plugin marks a
// decision model without saying decide on its provider
// (provider.PluginDecideUnsaid, #10344), "" for any other model.
func pluginDecideUnsaid(asked string) string {
	if p, model, ok := provider.Resolve(asked); ok {
		return p.PluginDecideUnsaid(model)
	}
	// a model the plugin says gives no text is in no list Resolve reads
	if pid, model, ok := strings.Cut(strings.TrimSpace(asked), "/"); ok && model != "" {
		if p, err := provider.Find(pid); err == nil {
			return p.PluginDecideUnsaid(model)
		}
	}
	return ""
}

// systemOneShaped reports whether a /v1/decisions body is System One's
// (model, state, questions as a map by name) rather than OpenAI's (model,
// input, questions as a list): it has no input, and a state or its
// questions as an object.
func systemOneShaped(req map[string]json.RawMessage) bool {
	if _, ok := req["input"]; ok {
		return false
	}
	if _, ok := req["state"]; ok {
		return true
	}
	q := bytes.TrimSpace(req["questions"])
	return len(q) > 0 && q[0] == '{'
}

// decisionRequest is a Decisions API body: a JSON object, sent only to
// a provider that can serve the API, and counted by its own usage.
type decisionRequest struct{ jsonRetrieval }

// refuses is why p can't be sent the request, "" when it can.
func (d *decisionRequest) refuses(p provider.Provider) string {
	if canDecide(p) {
		return ""
	}
	return fmt.Sprintf("%s can't serve OpenAI's Decisions API (/v1/decisions): only an OpenAI API key, Azure OpenAI, Vercel AI Gateway and another magpie serve it", p.Name)
}

// counted is what the answer's usage says: input_tokens has the cached
// and cache-written tokens in it (input_tokens_details), told apart so
// each is priced at its rate; no output is billed.
func (d *decisionRequest) counted(b []byte) Usage {
	var a struct {
		Usage struct {
			Input   int `json:"input_tokens"`
			Details struct {
				Cached int `json:"cached_tokens"`
				Write  int `json:"cache_write_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal(b, &a) != nil {
		return Usage{}
	}
	u := a.Usage
	read, write := max(u.Details.Cached, 0), max(u.Details.Write, 0)
	return Usage{Input: max(u.Input-read-write, 0), CacheRead: read, CacheWrite: write}
}

// canDecide is whether p can serve OpenAI's Decisions API: OpenAI's own
// API with a key (a ChatGPT sign-in's backend has no such route), Azure
// OpenAI, Vercel AI Gateway, or another magpie, which routes it on.
func canDecide(p provider.Provider) bool {
	if p.IsPlugin() {
		return false
	}
	if p.IsRemoteMagpie() || p.IsAzure() {
		return true
	}
	base := p.Base(provider.Chat)
	// a key with a Decisions URL of its own (#5749) is asked there
	return p.Account == nil && p.Key != "" && (p.Decisions != "" || provider.HostOf(base) == "api.openai.com" || catalog.VercelGateway(base))
}

// servesDecision is servesKind's for the Decisions API: a provider that
// can serve it with the model on its list, or an OpenAI key asked for one
// of the Decisions models its editor's Decisions row lists (gpt-6-luna,
// the one OpenAI's API takes, and those the user added by hand,
// new_niu_ma on X) and leaves ticked, even when its list of models to
// chat with leaves them out; one unticked there is not served. Azure's
// ids are its deployments' and another magpie's are its own, so each has
// the model when its list says so.
func servesDecision(p provider.Provider, model string) bool {
	if !canDecide(p) {
		return false
	}
	if catalog.VercelGateway(p.Base(provider.Chat)) {
		return p.DecidesModel(model)
	}
	ids := p.OpenAIDecisionModels()
	if slices.Contains(ids, model) {
		return p.OpenAIDecides(model)
	}
	if !offChatList(p, model) {
		return true
	}
	// a key whose Decisions API isn't OpenAI's as a decider (a System One
	// base of another vendor's set beside it) takes gpt-6-luna as before
	return ids == nil && model == provider.OpenAIDecision && !p.IsAzure() && !p.IsRemoteMagpie()
}
