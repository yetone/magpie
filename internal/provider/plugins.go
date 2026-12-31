package provider

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/probelog"
)

// A plugin's provider (see internal/plugin) is a subscription like the
// built-in ones: signed in to through the plugin, its models the ones the
// plugin lists, its requests made by the plugin's fetch. It speaks what
// OpenCode would speak to each model, by the AI SDK package the model is
// spoken to with.

// pluginBase is where a plugin provider's requests seem to go, for the
// gateway: its transport takes them to where the plugin says instead.
const pluginBase = "plugin://"

// ConversationHeader carries the conversation a request belongs to, to a
// plugin's chat.headers hook as its session; it goes no further.
const ConversationHeader = "X-Magpie-Conversation"

// WorkDirHeader and WorkGitHeader tell a plugin's fetch where the agent
// that asked works, as the agent says it in its request: the folder,
// percent-encoded (decodeURIComponent reads it), and "yes" or "no" for
// whether it is in a git repository. Each is left off when it isn't
// known. The plugin host takes them off whatever the plugin sends on
// (host.js), so they reach no vendor as headers.
const (
	WorkDirHeader = "X-Magpie-Work-Dir"
	WorkGitHeader = "X-Magpie-Work-Git"
)

// FallbackHeader, "1", tells a plugin's fetch that magpie needn't have the
// answer waited for: a request its vendor queues (Qoder's free models)
// comes back at once with the queue's 503 and Retry-After instead of being
// waited out for minutes. Without it the plugin waits. A model's test
// sends it, so a queued model's test says it is queued instead of running
// out of time. The plugin host takes it off whatever the plugin sends on
// (host.js), as it does the two above.
const FallbackHeader = "X-Magpie-Fallback"

// WaitHeader tells a magpie's gateway how many seconds its client waits
// for the answer: a model test asking a remote magpie sends its own wait,
// and the gateway takes no retry pause or patience round that would end
// past it, so the test is told the error rather than running out of time
// (plugins#827). Like every X-Magpie- header it goes no further.
const WaitHeader = "X-Magpie-Wait"

// SessionToPluginHeader, SubagentToPluginHeader, and
// ParentSubagentToPluginHeader tell a plugin's fetch the session the
// agent named (sessionOf: Claude Code's x-claude-code-session-id and the
// rest; for an OpenCode 1 subagent that names no separate root session,
// its x-opencode-parent-session-id unless the caller set
// X-Magpie-Session), the subagent the request is of (Claude Code's
// x-claude-code-agent-id, Codex's spawn thread id for collab_spawn /
// thread_spawn / agent_job, or OpenCode's x-opencode-session-id when
// x-opencode-parent-session-id is set), and, for a nested subagent, the
// subagent that spawned it (Claude Code's x-claude-code-parent-agent-id,
// Codex's parent_thread_id / x-codex-parent-thread-id when distinct from
// the root session, or OpenCode's x-opencode-parent-session-id when
// distinct from the native session). The agent's own headers never reach a
// plugin, so a plugin that keeps state per conversation (Devin's cache
// keepalive) had only the request's text to go by, and Claude Code Auto's
// permission check, whose history grows in its one merged user message,
// looked like a new conversation each time
// (magpie-community/plugins#620). Each is left off when the agent named
// none, and ParentSubagentToPluginHeader is left off for the lead, direct
// children of the lead, non-spawn helper calls, and whenever
// SubagentToPluginHeader is left off. The plugin host takes them off
// whatever the plugin sends on, as it does the ones above.
const (
	SessionToPluginHeader        = "X-Magpie-Session"
	SubagentToPluginHeader       = "X-Magpie-Subagent"
	ParentSubagentToPluginHeader = "X-Magpie-Parent-Subagent"
)

// CallerAgentHeader, CallerNameHeader and CallerViaHeader tell a plugin's
// fetch the agent the request came from, as the gateway records it: its
// id (claude), the name people know it by (Claude Code), and, for a
// request another magpie passed on (a Remote magpie provider there), the
// computers it came through, the agent's first, comma-separated. Each
// value, and each computer, is percent-encoded UTF-8 (decodeURIComponent
// reads it). A request from this computer has no via. A plugin on the
// receiving magpie had only the request's text to go by, as the original
// agent stayed in the gateway (@febsincos on X). The plugin host gives
// them to chat.headers as input.caller too, and takes them off whatever
// the plugin sends on, as it does the ones above.
const (
	CallerAgentHeader = "X-Magpie-Caller-Agent"
	CallerNameHeader  = "X-Magpie-Caller-Name"
	CallerViaHeader   = "X-Magpie-Caller-Via"
)

// CallerElsewhereHeader, "1", tells a plugin's fetch that the agent the
// request came from doesn't connect to magpie directly on this computer:
// it is on another one, or came through a proxy. A folder or a system the
// plugin reads here is then not the agent's. Left off for an agent here.
// The plugin host takes it off whatever the plugin sends on, as it does
// the ones above.
const CallerElsewhereHeader = "X-Magpie-Caller-Elsewhere"

// CallerAPIHeader tells a plugin's fetch the API the agent itself speaks to
// magpie, a Protocol ("chat", "responses", "anthropic" or "gemini"): the
// request a plugin gets is often Chat that magpie made of another API's. A
// reply its vendor broke off can then end the way that agent takes it: one
// that speaks Messages or Responses asks again by itself on an error in the
// stream, where many Chat clients drop what was said (jjaychen1e,
// plugins#2685). Always sent, so a plugin that finds none is run by another
// host or an older magpie. The plugin host takes it off whatever the plugin
// sends on, as it does the ones above.
const CallerAPIHeader = "X-Magpie-Caller-Api"

// warmPlugin starts p's plugin host and runs its account's loader, which
// may renew the sign-in, under ctx and through the account's proxy: what
// a plugin's first fetch waits for besides its vendor. A failure is left
// for the fetch to meet and say.
func (p *Provider) warmPlugin(ctx context.Context) {
	if !p.IsPlugin() {
		return
	}
	id := p.Account.plugin.ID
	if cur, ok := PluginOf(p.ID); ok {
		id = cur.ID
	}
	_, _ = plugin.LoaderOptions(p.Via(ctx), id, p.Account.pluginKey)
}

// PluginID is the id magpie gives the provider OpenCode calls id: the same,
// unless a preset or a built-in subscription has it (google, openai,
// anthropic), or a provider of the user's own made before the plugin was
// installed (zenmux, #867), or "auto" or "group", which start the ids of
// routing groups, when it is id-plugin — but for a built-in moved
// onto the plugin, whose id the plugin has now.
func PluginID(id string) string {
	if PluginServes(id) {
		return id
	}
	if slices.Contains(accountIDs, id) || Preset(id) != nil || id == "magpie" || id == autoID || id == strings.TrimSuffix(GroupPrefix, "/") || customIDs()[id] {
		return id + "-plugin"
	}
	return id
}

// customIDs are the ids of the user's own providers, those with an endpoint
// in providers.json: a signed-in account with one of them would be hidden
// behind it, not listed (allProviders).
func customIDs() map[string]bool {
	return heldOf("customIDs", func() map[string]bool {
		ids := map[string]bool{}
		for _, p := range storedProviders() {
			if hasEndpoint(*p) {
				ids[p.ID] = true
			}
		}
		return ids
	})
}

// subscriptionID is whether id is a subscription's, a built-in's or an
// installed plugin's, signed in or not: a provider of the user's own never
// takes it, or it would hide that subscription once signed in.
func subscriptionID(id string) bool {
	if slices.Contains(accountIDs, id) {
		return true
	}
	_, ok := PluginOf(id)
	return ok
}

// IsPlugin is whether the provider is a plugin's.
func (p *Provider) IsPlugin() bool { return p.Account != nil && p.Account.plugin != nil }

// PluginForTest is the provider id served by the plugin's provider
// pluginID, for a test to build a candidate of.
func PluginForTest(id, pluginID string) Provider {
	pp := plugin.Provider{ID: pluginID}
	return Provider{ID: id, Account: &Account{Agent: "plugin", User: id, plugin: &pp}}
}

// PluginAccountForTest is PluginForTest for the plugin's account key
// (provider or provider#slot), as a candidate of one account is.
func PluginAccountForTest(id, pluginID, key string) Provider {
	p := PluginForTest(id, pluginID)
	p.Account.pluginKey = key
	return p
}

// PluginAtForTest is PluginForTest for a plugin whose provider says its
// requests go to api and whose models speak Code Assist.
func PluginAtForTest(id, pluginID, api string) Provider {
	p := PluginForTest(id, pluginID)
	p.Account.plugin.API = api
	p.Account.codeAssist = pluginBase + pluginID
	return p
}

// PluginTakesDeferred is whether p is a plugin's provider whose config
// hook says its upstream takes Claude Code's deferred tools on its
// Anthropic API as Anthropic's does (plugin.Provider.DeferredTools).
// Another plugin's provider is sent them declared (#7350).
func (p *Provider) PluginTakesDeferred() bool {
	return p.IsPlugin() && p.Account.plugin.DeferredTools
}

// PluginSeals is whether p is a plugin's provider whose config hook says
// its upstream seals a Codex lead's subagent tasks as the ChatGPT backend
// does and opens them again (plugin.Provider.Seals, #10456).
func (p *Provider) PluginSeals() bool {
	return p.IsPlugin() && p.Account.plugin.Seals
}

// PluginPassesThrough is whether p is a plugin's provider whose config
// hook says its upstream wants the agent's request as the agent sent it
// (plugin.Provider.Passthrough).
func (p *Provider) PluginPassesThrough() bool {
	return p.IsPlugin() && p.Account.plugin.Passthrough
}

// AnyPluginPassesThrough is whether a plugin's provider says so, for the
// gateway to keep a request's bytes as they came only then.
func AnyPluginPassesThrough() bool {
	for _, pp := range heldPlugins() {
		if pp.Passthrough {
			return true
		}
	}
	return false
}

// PluginProvider is the id OpenCode knows the plugin's provider p is by
// (grok, kiro), whatever magpie names it; "" for one no plugin gives.
func (p *Provider) PluginProvider() string {
	if !p.IsPlugin() {
		return ""
	}
	return p.Account.plugin.ID
}

// OfficialPlugin is whether p is served by one of the community's plugins,
// magpie's own (plugin.Official), whose code is read here, rather than
// somebody else's.
func (p *Provider) OfficialPlugin() bool {
	return p.IsPlugin() && plugin.Official(p.Account.plugin.Spec)
}

// DropsOutputCap says whether p's requests go without the reply limit
// the client named: a ChatGPT sign-in's backend refuses max_output_tokens
// (codexBody, siwcBody), so a reply asked for one token runs whole.
func (p *Provider) DropsOutputCap() bool { return p.Account != nil && p.Account.uncapped }

// OpenAIBase is where p takes the OpenAI-shaped requests that are no chat
// (embeddings, rerank, speech, transcriptions): its Chat base, or its
// Responses base for a key provider with no Chat URL and no protocol
// restriction (#10274), and a plugin's fetch under plugin://<id>/v1 whatever
// API its chat models are spoken on, for the plugin to answer or put in its
// vendor's shape (XYenon's Google AI Studio plugin: Gemini's embedContent,
// its TTS).
func (p *Provider) OpenAIBase() string {
	if p.IsPlugin() {
		return pluginBase + p.Account.plugin.ID + "/v1"
	}
	if b := p.Base(Chat); b != "" {
		return b
	}
	if p.Account == nil && p.KeyProtocol == "" {
		return p.Base(Responses)
	}
	return ""
}

// PluginOpenAICompatible is whether p is a plugin's provider that speaks
// model on an OpenAI-compatible API (@ai-sdk/openai-compatible), whose
// other routes, the images API among them, its fetch sends under the same
// base: SenseNova's plugin at token.sensenova.cn/v1. A plugin of a vendor
// with an API of its own (Cursor's, Kiro's) speaks another package.
func (p *Provider) PluginOpenAICompatible(model string) bool {
	if !p.IsPlugin() {
		return false
	}
	pp := *p.Account.plugin
	if cur, ok := PluginOf(p.ID); ok {
		pp = cur
	}
	m, ok := pluginModel(pp, model)
	return ok && firstOf(m.NPM, pp.NPM) == "@ai-sdk/openai-compatible"
}

// PluginOf is the plugin provider magpie's provider id is, when it is one.
func PluginOf(id string) (plugin.Provider, bool) {
	for _, pp := range heldPlugins() {
		if PluginID(pp.ID) == id {
			return pp, true
		}
	}
	return plugin.Provider{}, false
}

// pluginAccounts are the plugins' providers signed in to, each as its
// first account.
func pluginAccounts() []Provider {
	var out []Provider
	for _, pp := range heldPlugins() {
		if movingNow(pp.ID) {
			continue // shown once the move is through (migrate.go)
		}
		if ls := pluginLogins(pp); len(ls) > 0 {
			// the provider offers what any account switched on serves, as
			// the requests reach each through its own list (#2554)
			keys := []string{ls[0].acct.Key}
			for _, l := range ls[1:] {
				if l.On {
					keys = append(keys, l.acct.Key)
				}
			}
			out = append(out, pluginProviderServing(pp, ls[0], keys))
		}
	}
	return out
}

// pluginProtocol is the API model is spoken to on, as OpenCode's AI SDK
// package for it speaks: Anthropic's, OpenAI's Responses (and Copilot's
// for GPT-5 and after), Gemini's (as Code Assist's inner request), else
// chat completions.
func pluginProtocol(provider string, m plugin.Model) Protocol {
	switch m.NPM {
	case "@ai-sdk/anthropic", "@ai-sdk/google-vertex/anthropic":
		return Anthropic
	case "@ai-sdk/openai", "@ai-sdk/azure":
		return Responses
	case "@ai-sdk/google":
		return CodeAssist
	case "@ai-sdk/github-copilot":
		return copilotAPI(modelAPIID(m))
	}
	if strings.HasPrefix(provider, "github-copilot") {
		return copilotAPI(modelAPIID(m))
	}
	return Chat
}

// pluginProtocols are the APIs model is served on: its own
// (pluginProtocol) first, then each other one the plugin says its vendor
// serves it on (m.Also: Open Design's amr-link serves every model on chat
// completions, Responses and Anthropic's messages). A client's request on
// one of them is relayed as it was sent; an OpenDesign's Anthropic request
// to a model declared on chat completions was translated to it
// (gaubeebangeel on X).
func pluginProtocols(provider string, m plugin.Model) []Protocol {
	out := []Protocol{pluginProtocol(provider, m)}
	for _, npm := range m.Also {
		other := m
		other.NPM, other.Also = npm, nil
		if proto := pluginProtocol(provider, other); !slices.Contains(out, proto) {
			out = append(out, proto)
		}
	}
	return out
}

var gptN = lazyre.New(`^gpt-(\d+)`)

// copilotAPI is OpenCode's shouldUseCopilotResponsesApi: GPT-5 and after,
// but for gpt-5-mini, on Responses.
func copilotAPI(model string) Protocol {
	if m := gptN.FindStringSubmatch(model); m != nil {
		if n, _ := strconv.Atoi(m[1]); n >= 5 && !strings.HasPrefix(model, "gpt-5-mini") {
			return Responses
		}
	}
	return Chat
}

// npmBase is where the AI SDK package sends a model by default.
var npmBase = map[string]string{
	"@ai-sdk/anthropic":      "https://api.anthropic.com/v1",
	"@ai-sdk/openai":         "https://api.openai.com/v1",
	"@ai-sdk/google":         "https://generativelanguage.googleapis.com/v1beta",
	"@ai-sdk/github-copilot": "https://api.githubcopilot.com",
	"@ai-sdk/xai":            "https://api.x.ai/v1",
	"@ai-sdk/mistral":        "https://api.mistral.ai/v1",
	"@ai-sdk/groq":           "https://api.groq.com/openai/v1",
	"@ai-sdk/deepseek":       "https://api.deepseek.com/v1",
}

// pluginModel is the model of pp's list by the id id, which is the
// plugin's own or one the user lists it by at magpie's provider of pp
// (SetModelID): what the plugin says of its model (its API, tiers, price)
// holds under either.
func pluginModel(pp plugin.Provider, id string) (plugin.Model, bool) {
	if m, ok := pluginOwnModel(pp, id); ok {
		return m, true
	}
	if len(sharedModelIDs()) == 0 {
		return plugin.Model{}, false
	}
	if own := modelIDsOf(PluginID(pp.ID)).ownOf(id); own != id {
		for _, m := range pp.Models {
			if m.ID == own {
				return m, true
			}
		}
	}
	return plugin.Model{}, false
}

// pluginOwnModel is pluginModel by the plugin's own id alone, not one the
// user lists another of its models by: what a price is read by
// (listPriceAs).
func pluginOwnModel(pp plugin.Provider, id string) (plugin.Model, bool) {
	for _, m := range pp.Models {
		if m.ID == id {
			return m, true
		}
	}
	// an id the plugin listed a model by before (plugin_former.go): that
	// model, asked under the id, which its plugin still takes
	if now, ok := pluginNowID(pp, id); ok {
		for _, m := range pp.Models {
			if m.ID == now {
				m.ID, m.APIID = id, id
				return m, true
			}
		}
	}
	return plugin.Model{}, false
}

// PluginSearchTool is whether p's plugin says its upstream runs a web
// search tool offered to model on proto (m.searchTool, #1836): the
// provider-wide Searches (#2027) for one model, as Command Code's Provider
// API runs it for 12 of its models and not the rest (#1590). Only on
// Anthropic's or Responses' API, and only one the plugin serves the model
// on.
func PluginSearchTool(p Provider, proto Protocol, model string) bool {
	if !p.IsPlugin() {
		return false
	}
	pp, ok := PluginOf(p.ID)
	if !ok {
		return false
	}
	m, ok := pluginModel(pp, model)
	return ok && searchToolOn(pp.ID, m, proto)
}

// searchToolOn is whether the plugin pp's model m searches with the tool
// offered on proto (PluginSearchTool).
func searchToolOn(pp string, m plugin.Model, proto Protocol) bool {
	return m.SearchTool && (proto == Anthropic || proto == Responses) && slices.Contains(pluginProtocols(pp, m), proto)
}

// PluginTiers are the service tiers p's plugin says its vendor serves
// model at (m.serviceTiers, #2514): none for a provider not a plugin's, or
// a model it doesn't list.
func PluginTiers(p Provider, model string) []string {
	if !p.IsPlugin() {
		return nil
	}
	pp, ok := PluginOf(p.ID)
	if !ok {
		return nil
	}
	m, _ := pluginModel(pp, model)
	return m.ServiceTiers
}

// pluginTierOn reports whether the plugin says its vendor serves m at tier,
// on a Chat or Responses API, where the gateway sends it as service_tier
// (forwardTranslated); a model on another API is sent no tier.
func pluginTierOn(provider string, m plugin.Model, tier string) bool {
	to := pluginProtocol(provider, m)
	return (to == Chat || to == Responses) && slices.Contains(m.ServiceTiers, tier)
}

func pluginCatalog(pp plugin.Provider) []catalog.Model {
	out := make([]catalog.Model, 0, len(pp.Models))
	for _, m := range pp.Models {
		// a decision model gives answers, not text (magpie-bohr's dp-kev
		// says output {text: false}, #10344): kept where its provider
		// serves a decision API, as a decision model, never one to talk with
		if !pluginTalks(m) && !(pp.Decide && m.Decides) {
			continue
		}
		c := catalog.Model{
			ID: m.ID, Name: m.Name, Provider: pp.ID, Released: m.Released,
			APIs: protocolNames(pluginProtocols(pp.ID, m)), Images: m.Image,
			Context: catalog.Window(m.Input), Output: m.Output, Free: m.Free,
			Rate: m.Rate, RateWas: m.RateWas, Tag: m.Tag,
			// the model's own sampling, as its plugin said it (#2492)
			Temperature: m.Temperature,
			// a decision model the plugin marked counts only where it
			// serves a decision API (pp.Decide)
			Decides: pp.Decide && m.Decides,
			// the tiers it says its vendor serves the model at (#2514)
			Tiers:    m.ServiceTiers,
			AgentsV1: m.AgentsV1,
		}
		// a limit under catalog.LeastWindow (512, H20 on Discord) is none:
		// the other one, or models.dev, answers (ListedWindow)
		if window := catalog.Window(m.Context); c.Context == 0 {
			c.Context = window
		} else if window > 0 && window < c.Context {
			// the prompt cap a plugin names wins, but never above the
			// window it also names: a row with input over context
			// (opencode/hy3-free's 192K over 190K) was served past its
			// window (#1286)
			c.Context = window
		}
		// Cursor's own ids no catalog knows: one not named a 1M model
		// holds what the catalog knows its base to, as the built-in's did
		if pp.ID == "cursor" && c.Context <= cursorDefaultContext {
			if n := cursorContext(m.ID, m.Name); c.Context == 0 || n < c.Context {
				c.Context = n
			}
		}
		if most := catalog.Window(m.MaxContext); c.Context > 0 && most > c.Context {
			c.MaxContext = most
		}
		if c.Name == "" {
			c.Name = m.ID
		}
		// a model that searches the web by itself, asked in plain words,
		// or one that runs the web search tool offered on an API it is
		// served on (searchToolOn): one magpie may search with too, as a
		// keyed Command Code's searching models are
		if m.Searches || searchToolOn(pp.ID, m, Anthropic) || searchToolOn(pp.ID, m, Responses) {
			c.WebSearch = "native"
		}
		if m.Reasoning {
			c.Efforts, c.Reasoning = m.Variants, true
		}
		// a built-in moved onto its plugin keeps the levels it had for a
		// model its vendor gives none: its maker's, as effortsOf borrows.
		// So does Cline's plugin, which resells others' models as the
		// ClinePass built-in does and gives no levels of its own: signed in
		// through it, ClinePass showed none where its API key showed them
		// And any plugin's model it says thinks but gives no variants of:
		// OpenCode reads no variants as nothing said, and makes its own
		// for the model, so the plugin hasn't said it has none. A
		// reseller's id models.dev knows under its maker's spelling
		// (Raccoon's sn-kimi-k3 for kimi-k3) counted as known
		// (levelsUnknown) with nothing borrowed, so Codex had no effort to
		// pick (laomao04_65777 on Discord); a custom provider's same id
		// borrows them (effortsOf).
		// And one it says nothing of thinking about that thinks as most
		// of the providers serving it say (catalog.Thinks): its entry
		// tells every agent it thinks (sharedEntry, #402), and with no
		// levels an agent offered its own whole ladder. CodeArts'
		// kimi-k3.1-pro, which Moonshot gives low, high and max, showed
		// the agent's own low to max (MisesStudio on X)
		if len(c.Efforts) == 0 && (m.Reasoning || catalog.Thinks(m.ID) || PluginServes(pp.ID) || pp.ID == "cline") {
			c.Efforts, c.EffortsBorrowed = borrowedEfforts(m.ID), true
		}
		// OpenCode's price of a model it has none for is 0, as the
		// plugins give a plan's models: a price is only one above it
		if pr, ok := pluginPrice(m); ok {
			c.Price = &pr
		}
		if m.ImageSaid {
			c.ImageInput = &m.Image
		}
		// what else it takes (audio, video, pdf), where someone said it:
		// the plugin's word stands whether or not it spoke of images
		// (Command Code's plans, #4436); the host's default for a model
		// said nothing of is text alone and is nobody's word (#1595)
		if m.InputsSaid {
			c.InputModalities = m.Inputs
		}
		c.OutputModalities = m.Outputs
		out = append(out, c)
	}
	return out
}

// pluginTalks is whether m is a model to talk with, as its plugin says
// what it gives: one that gives text, or images or videos (whose place is
// #2792's to decide, a drawing model kept where it is until then), or one
// said nothing of. An embedding ({"text": false}) and a TTS (audio alone)
// are not, and stay out of every chat list, as the catalog's own lists
// leave them out (textModel), #3279. Nothing is guessed from its id: a
// plugin that says nothing of its outputs keeps every model it lists. One
// its plugin says serves embeddings or rerank (m.Serves, #10417) isn't
// either, whatever it says of its outputs.
func pluginTalks(m plugin.Model) bool {
	if m.Serves != "" {
		return false
	}
	if !m.OutputsSaid {
		return true
	}
	return slices.ContainsFunc(m.Outputs, func(k string) bool { return k == "text" || k == "image" || k == "video" })
}

// PluginServing is the audio or retrieval API model is made for on p's
// plugin, as the plugin says what it gives, and found is whether the
// plugin lists it at all (by its id, or by the apiId a local id stands
// for). A model that gives audio alone is a speech model whatever its
// id says (ElevenLabs' eleven_multilingual_v2, #8663); one that gives
// audio beside something else, or says it gives no audio, is never one
// because its id has "tts" in it, so a chat model that also speaks stays
// a chat model. One the plugin says serves embeddings or rerank
// (m.Serves, #10417) is that kind's, whatever its id says. A model said
// nothing of is judged by its id (catalog.ServesOf), as before.
func PluginServing(p Provider, model string) (kind string, found bool) {
	if !p.IsPlugin() {
		return "", false
	}
	pp := *p.Account.plugin
	if cur, ok := PluginOf(p.ID); ok {
		pp = cur
	}
	m, ok := pluginModel(pp, model)
	if !ok {
		own := p.OwnModelID(model)
		for _, listed := range pp.Models {
			if listed.APIID != "" && listed.APIID == own {
				m, ok = listed, true
				break
			}
		}
	}
	if !ok {
		return "", false
	}
	if m.Serves != "" {
		return m.Serves, true
	}
	kind = catalog.ServesOf(m.ID)
	if m.OutputsSaid {
		if len(m.Outputs) == 1 && m.Outputs[0] == "audio" {
			return catalog.ServesSpeech, true
		}
		if kind == catalog.ServesSpeech || slices.Contains(m.Outputs, "audio") {
			return "", true
		}
	}
	return kind, true
}

// PluginRetrievalModels are the embedding or rerank models, kind's, that
// p's plugin lists, by the ids p lists them by: a plugin's chat list
// leaves them out, as they give no text (pluginTalks, #3279), so they are
// read from its own list, as AudioModelsWithAvailable reads the speech
// ones (#10417). Each is judged as ServesOf judges it: by what its
// plugin says, then by its id.
func (p *Provider) PluginRetrievalModels(kind string) []catalog.Model {
	if !p.IsPlugin() {
		return nil
	}
	ms := p.Account.plugin.Models
	if cur, ok := PluginOf(p.ID); ok {
		ms = cur.Models
	}
	var out []catalog.Model
	for _, m := range ms {
		id := p.ListedModelID(m.ID)
		if p.ServesOf(id) != kind {
			continue
		}
		out = append(out, catalog.Model{ID: id, Name: cmp.Or(m.Name, id), Serves: kind})
	}
	return out
}

// pluginPrice is m's price as its plugin gives it (m.Cost), if it gives
// one: OpenCode's price of a model it has none for is 0, so only an input
// or output price above it is one, and one no vendor could charge
// (catalog.PriceMost) is none. A cache price of 0 is none given.
func pluginPrice(m plugin.Model) (catalog.Price, bool) {
	if m.Cost == nil || (m.Cost.Input <= 0 && m.Cost.Output <= 0) {
		return catalog.Price{}, false
	}
	pr := catalog.Price{Input: m.Cost.Input, Output: m.Cost.Output, CacheRead: m.Cost.Cache.Read, CacheWrite: m.Cost.Cache.Write}
	if !pr.Within(catalog.PriceMost) {
		return catalog.Price{}, false
	}
	return pr, true
}

// pluginAccountCatalog is what the account at key serves: its own list
// when the plugin told one, as the built-ins read each account's.
func pluginAccountCatalog(pp plugin.Provider, key string) []catalog.Model {
	all := pluginCatalog(pp)
	for _, a := range pp.Accounts {
		if a.Key == key && toldList(a) != nil {
			return slices.DeleteFunc(all, func(m catalog.Model) bool { return !slices.Contains(a.Models, m.ID) })
		}
	}
	return all
}

// toldList is the models account a has as its plugin told them, nil when
// it told none: a list that fell back (the plugin's own defaults, its
// vendor's list for the account unread, with no list read before for
// keepListed to keep) says nothing of the account's plan, as a built-in
// account whose fetch failed is taken to have every model. bitssly on X
// (商汤小浣熊): one of three accounts fell back, and Routing left it out
// of every model the plugin's defaults lack.
func toldList(a plugin.Account) []string {
	if a.FellBack {
		return nil
	}
	return a.Models
}

// PluginListError is why the plugin couldn't list the account at key's
// models, "" when it did or kept the list it had: what it shows instead
// is its short defaults (Cursor's Auto alone).
func PluginListError(pp plugin.Provider, key string) string {
	for _, a := range pp.Accounts {
		if a.Key == key {
			if a.FellBack {
				return a.ListError
			}
			return ""
		}
	}
	return ""
}

// ListError is why a plugin's account lists only the plugin's defaults,
// "" for any other provider.
func (p *Provider) ListError() string {
	if !p.IsPlugin() {
		return ""
	}
	pp := *p.Account.plugin
	if cur, ok := PluginOf(p.ID); ok {
		pp = cur
	}
	return PluginListError(pp, p.Account.pluginKey)
}

// pluginServedCatalog is what the accounts at keys serve between them,
// in the catalog's order: an account the plugin told no list of, or
// doesn't know, serves all of it.
func pluginServedCatalog(pp plugin.Provider, keys []string) []catalog.Model {
	all := pluginCatalog(pp)
	listed := map[string]bool{}
	for _, k := range keys {
		i := slices.IndexFunc(pp.Accounts, func(a plugin.Account) bool { return a.Key == k })
		if i < 0 || toldList(pp.Accounts[i]) == nil {
			return all
		}
		for _, m := range pp.Accounts[i].Models {
			listed[m] = true
		}
	}
	return slices.DeleteFunc(all, func(m catalog.Model) bool { return !listed[m.ID] })
}

// pluginLists is whether a plugin's account serves model, as the plugin
// last told its list; one it told none of serves all of the provider's.
func (a *Account) pluginLists(model string) bool {
	pp := *a.plugin
	if cur, ok := PluginOf(PluginID(pp.ID)); ok {
		pp = cur
	}
	for _, ac := range pp.Accounts {
		if ac.Key == a.pluginKey && toldList(ac) != nil {
			if slices.Contains(ac.Models, model) {
				return true
			}
			// an id the plugin listed a model by before (plugin_former.go)
			now, ok := pluginNowID(pp, model)
			return ok && slices.Contains(ac.Models, now)
		}
	}
	return true
}

// pluginProvider is the provider as one of its accounts, l as the
// accounts list has it.
func pluginProvider(pp plugin.Provider, l pluginLogin) Provider {
	return pluginProviderServing(pp, l, nil)
}

// pluginProviderServing is pluginProvider offering the models the
// accounts at keys serve between them; nil keys, l's own.
func pluginProviderServing(pp plugin.Provider, l pluginLogin, keys []string) Provider {
	acct, user := l.acct, l.User
	serves := func(cur plugin.Provider) []catalog.Model {
		if keys == nil {
			return pluginAccountCatalog(cur, acct.Key)
		}
		return pluginServedCatalog(cur, keys)
	}
	id := PluginID(pp.ID)
	name := pp.Name
	if name == "" {
		name = pp.ID
	}
	a := &Account{Agent: "plugin", User: user, Plan: l.Plan, Stream: true, plugin: &pp, pluginKey: acct.Key}
	if pp.ID == "grok" {
		// Codex's namespaced tools go to Grok flat, as the built-in sends
		// them (#404): the plugin's own rewrite would leave them out; and
		// a plain agent_message goes as the user's message, as the plugin
		// itself sends it from 0.1.11. A lone tool_choice "none" stays,
		// and so does a tool_choice object Grok's backend doesn't take (an
		// allowed_tools names the client's tools), for the plugin to read
		// (grokPluginBody, #3110, #3153)
		a.body = grokPluginBody
	}
	if pp.ID == "zed" {
		// an OpenAI model's request as Zed's cloud reads it: Codex's
		// developer messages as system ones, its namespaced tools flat
		a.body = ZedBody
	}
	a.models = func() []catalog.Model {
		if cur, ok := PluginOf(id); ok {
			return serves(cur)
		}
		return serves(pp)
	}
	a.fetch = func(ctx context.Context) ([]catalog.Model, error) {
		// this provider is asked, though it acts only when asked
		// (AskedOnly): a fetch of its list is the user's, or a
		// request's routed to it (newDue leaves it alone)
		ps, err := plugin.ProvidersAsking(ctx, pp.ID)
		if err != nil {
			return nil, err
		}
		for _, cur := range ps {
			if cur.ID == pp.ID {
				// a Refresh that got the plugin's short defaults back says
				// why, rather than "1 models" (gnayiab on X: Cursor in WSL
				// listing Auto alone)
				if e := PluginListError(cur, acct.Key); e != "" {
					return nil, fmt.Errorf("%s couldn't list its models: %s", name, e)
				}
				return catalog.Chat(serves(cur)), nil
			}
		}
		return nil, fmt.Errorf("%s's plugin no longer lists it", name)
	}
	a.sign = func(ctx context.Context, req *http.Request, body []byte) error { return nil }
	a.transport = func(req *http.Request) (*http.Response, error) { return pluginFetch(pp, acct.Key, req) }
	// KeysURL: where the plugin says its API keys are made, which the
	// page opens only after the user has seen its host (openKeysPage)
	p := Provider{ID: id, Name: name, Icon: PluginIcon(pp), Website: pp.Website, KeysURL: pp.KeysURL, Account: a}
	if c, ok := movedCards[pp.ID]; ok && PluginServes(pp.ID) {
		p.Name, p.Icon, p.Website = c.name, c.icon, c.site // as the built-in was
		m, _ := MigrationOf(pp.ID)
		a.moved, a.wasHost = true, m.Host
		if a.wasHost == "" { // moved before the move kept it
			a.wasHost = builtinHost(pp.ID)
		}
		if n, ok := movedNames[pp.ID]; ok {
			p.Name = n
		}
	}
	for _, m := range pp.Models {
		for _, proto := range pluginProtocols(pp.ID, m) {
			switch proto {
			case Chat:
				p.Chat = pluginBase + pp.ID + "/v1"
			case Responses:
				p.Responses = pluginBase + pp.ID + "/v1"
			case Anthropic:
				p.Anthropic = pluginBase + pp.ID
			case CodeAssist:
				a.codeAssist = pluginBase + pp.ID
			}
		}
	}
	if pp.Decide {
		// its decision API is the provider's own base, asked at
		// /systemone through the plugin's fetch: pluginFetch sends nowhere
		// but the loader's host, so an address of the plugin's own
		// couldn't be reached (#1514)
		p.Decide = pluginBase + pp.ID + "/v1"
	}
	// a plugin in front of Anthropic's or OpenAI's API says its upstream
	// searches, as a relay is said to (#2027): its client's web_search goes
	// to it as sent, on the APIs it has an address for (searchesItself)
	p.Searches = pp.Searches
	return p
}

// pluginAPIs are the APIs a plugin provider's model is spoken to on, its
// own first (pluginProtocols).
//
// A model the plugin doesn't list is spoken to on the provider's own API,
// as pluginFetch sends it (its npm the provider's), when that API isn't
// chat completions and the provider speaks it. With nothing said, every API
// the provider speaks could take it, chat first, and a plugin whose models
// are on Messages speaks chat too once it lists one model there: agy-cli
// 0.1.141 listed an image model on openai-compatible beside its Messages
// models, and a chat client's gemini-4-hydrogen-medium (an effort's own
// id, under the gemini-4-hydrogen family it lists) went to the plugin as
// it came, its Anthropic SSE relayed to the client as it was and recorded
// as 0 in, 0 out (629409ddd on X, #7889). A provider on chat completions
// (or with no package said) leaves such a model to any API, as before.
func (p *Provider) pluginAPIs(model string) []Protocol {
	pp := p.Account.plugin
	if cur, ok := PluginOf(p.ID); ok {
		pp = &cur
	}
	if m, ok := pluginModel(*pp, model); ok {
		return pluginProtocols(pp.ID, m)
	}
	if pp.NPM != "" {
		if own := pluginProtocol(pp.ID, plugin.Model{ID: model, NPM: pp.NPM}); own != Chat && p.Base(own) != "" {
			return []Protocol{own}
		}
	}
	return nil
}

func protocolNames(ps []Protocol) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = string(p)
	}
	return out
}

// Origin is the scheme and host p's requests go to, for a URL of the
// vendor's own outside its API (WorkBuddy's /v3/config beside its /v2): a
// plugin's where its loader sends them, which p.Do then takes there through
// the plugin; any other's its API's. "" when it has none.
func (p *Provider) Origin(ctx context.Context) string {
	base := ""
	if p.IsPlugin() {
		pp := *p.Account.plugin
		if cur, ok := PluginOf(p.ID); ok {
			pp = cur
		}
		base = pp.API
		// the loader may renew the sign-in: through the account's proxy,
		// as its requests go (#2777)
		if o, err := plugin.LoaderOptions(p.Via(ctx), pp.ID, p.Account.pluginKey); err == nil {
			base = firstOf(o.BaseURL, pp.API)
		}
	} else {
		for _, pr := range p.Speaks() {
			if base = p.Base(pr); base != "" {
				break
			}
		}
	}
	scheme, rest, ok := strings.Cut(strings.TrimSpace(base), "://")
	if !ok || HostOf(rest) == "" {
		return ""
	}
	return scheme + "://" + HostOf(rest)
}

// EffortHeader is the header a plugin's fetch is told the request's
// effort in: one of the efforts its model's variants named, or another the
// client asked for (minimal, xhigh), for the plugin to pick its variant by.
const EffortHeader = "X-Magpie-Effort"

type effortKey struct{}

// WithEffort is ctx carrying the effort a request asks of a plugin's
// model, which pluginFetch tells the plugin in EffortHeader.
func WithEffort(ctx context.Context, effort string) context.Context {
	return context.WithValue(ctx, effortKey{}, effort)
}

type streamedArgsKey struct{}

// WithStreamedArgs is ctx saying a plugin's Gemini request (Code Assist's
// envelope, sent on as Gemini's own request) is from a client that asked
// for its function call arguments in pieces (#9072). pluginFetch adds
// streamFunctionCallArguments when the plugin sends it to Vertex AI, the
// one API of Google's that takes it: Google's Gemini API, Code Assist and
// Antigravity don't.
func WithStreamedArgs(ctx context.Context) context.Context {
	return context.WithValue(ctx, streamedArgsKey{}, true)
}

// vertexAPIHost is a host Vertex AI serves its API at (vertexHost).
func vertexAPIHost(h string) bool {
	if s, _, err := net.SplitHostPort(h); err == nil {
		h = s
	}
	return h == "aiplatform.googleapis.com" || strings.HasSuffix(h, "-aiplatform.googleapis.com") ||
		strings.HasPrefix(h, "aiplatform.") && strings.HasSuffix(h, ".rep.googleapis.com")
}

// withStreamedArgs is a Gemini request asking for its function call
// arguments in pieces, in the functionCallingConfig it has; a request
// without one (no tools, or tool_choice none) is left as it is. The rest
// of the body keeps its bytes.
func withStreamedArgs(body []byte) []byte {
	fc := gjson.GetBytes(body, "toolConfig.functionCallingConfig")
	if !fc.IsObject() || fc.Get("streamFunctionCallArguments").Exists() || fc.Index <= 0 || body[fc.Index] != '{' {
		return body
	}
	field := `"streamFunctionCallArguments":true`
	if len(fc.Map()) > 0 {
		field += ","
	}
	out := make([]byte, 0, len(body)+len(field))
	out = append(out, body[:fc.Index+1]...)
	out = append(out, field...)
	return append(out, body[fc.Index+1:]...)
}

// pluginFetch sends a request the gateway made for a plugin's provider
// through the plugin: to the base URL its loader gave (else the model's,
// the provider's, the AI SDK package's), with what the loader adds.
func pluginFetch(pp plugin.Provider, account string, req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	var body []byte
	if req.Body != nil {
		var err error
		if body, err = requestBody(req); err != nil {
			return nil, err
		}
	}
	rest := strings.TrimPrefix(req.URL.String(), pluginBase+pp.ID)
	model := bodyModel(body)
	codeAssist := strings.HasPrefix(rest, "/v1internal:")
	if codeAssist {
		// Code Assist's envelope off: Gemini's own request, the model in
		// the path, as @ai-sdk/google sends it
		var env struct {
			Model   string          `json:"model"`
			Request json.RawMessage `json:"request"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return nil, err
		}
		model, body = env.Model, env.Request
	}
	m, ok := pluginModel(pp, model)
	if !ok {
		if cur, found := PluginOf(PluginID(pp.ID)); found {
			pp = cur
			m, ok = pluginModel(pp, model)
		}
	}
	if !ok {
		m = plugin.Model{ID: model, NPM: pp.NPM}
	}
	m = routedModel(pp, m, rest)
	api := modelAPIID(m)
	if api != model && !codeAssist {
		body = withModel(body, api)
	}
	o, err := plugin.LoaderOptions(ctx, pp.ID, account)
	if err != nil {
		return nil, err
	}
	base := pluginRequestBase(pp, m, o.BaseURL)
	if base == "" {
		return nil, errors.New(pp.Name + "'s plugin says nowhere to send its requests")
	}
	var url string
	switch {
	case codeAssist:
		url = base + "/models/" + GeminiModelPath(api) + ":streamGenerateContent?alt=sse"
		if on, _ := ctx.Value(streamedArgsKey{}).(bool); on && vertexAPIHost(HostOf(base)) {
			body = withStreamedArgs(body)
		}
	case strings.HasPrefix(rest, "/v1/"):
		// chat, responses and Anthropic's messages: the AI SDK's base
		// ends where magpie's /v1 does
		url = base + strings.TrimPrefix(rest, "/v1")
	case strings.HasPrefix(rest, "https://") || strings.HasPrefix(rest, "http://"):
		// a URL of the vendor's own outside the base (Provider.Origin's),
		// signed by the plugin as its other requests: only at the host the
		// plugin sends to, never anywhere else with the account's sign-in
		if HostOf(rest) != HostOf(base) {
			return nil, fmt.Errorf("%s's plugin sends to %s, not %s", pp.Name, HostOf(base), HostOf(rest))
		}
		url = rest
	default:
		url = base + rest
	}
	h := map[string]string{}
	for k, vs := range req.Header {
		if len(vs) > 0 && !strings.EqualFold(k, ConversationHeader) {
			h[strings.ToLower(k)] = vs[0]
		}
	}
	if e, _ := ctx.Value(effortKey{}).(string); e != "" {
		h[strings.ToLower(EffortHeader)] = e
	}
	resp, err := plugin.Fetch(ctx, plugin.FetchRequest{
		Provider: pp.ID, Account: account, Model: api, NPM: m.NPM, URL: url, Method: req.Method,
		Headers: h, Body: body, Session: req.Header.Get(ConversationHeader),
	})
	if err == nil {
		notePluginSignIn(pp, account, resp)
	}
	return resp, err
}

// routedModel is how m, pp's model, is sent for a request at rest
// (magpie's path under the plugin's base): as its own AI SDK package says
// (a model the plugin doesn't list, a test model the user typed in, takes
// the provider's package, as OpenCode does for a model its config doesn't
// declare), unless the request is on an API m isn't served on. Then it
// goes where the plugin sends its own models of that API: their package
// and URL. WorkBuddy's plugin declares its chat at <endpoint>/v2 and its
// Claude models on Messages at <endpoint>/v1, with no base of the
// loader's (a provider-wide one would put /messages under /v2). A model
// asked on Anthropic's Messages API whose own route is the chat one (its
// API set to Anthropic in magpie, or a Claude Code turn routed to it by a
// group) went to <endpoint>/v2/messages, which WorkBuddy answers "404
// Route Not Found" (Anotiaww on X). e00986a85 sent a model off the list to
// <endpoint>/v1/messages; a model on the account's list (WorkBuddy's own
// test models among them) or one the user renamed (SetModelID) still went
// to /v2/messages. Each goes to /v1/messages now, the built-in Claude
// models' route. A plugin with no model of that API (WorkBuddy AI's) leaves
// m as it is.
func routedModel(pp plugin.Provider, m plugin.Model, rest string) plugin.Model {
	var want Protocol
	switch {
	case strings.HasPrefix(rest, "/v1/messages"):
		want = Anthropic
	case strings.HasPrefix(rest, "/v1/chat/completions"):
		want = Chat
	case strings.HasPrefix(rest, "/v1/responses"):
		want = Responses
	default:
		return m
	}
	if slices.Contains(pluginProtocols(pp.ID, m), want) {
		return m
	}
	for _, o := range pp.Models {
		if pluginProtocol(pp.ID, o) == want {
			m.NPM, m.URL, m.Also = o.NPM, o.URL, nil
			return m
		}
	}
	return m
}

// pluginRequestBase is the base URL a plugin provider's request for m goes
// under: the loader's (else the model's, the provider's, the AI SDK
// package's), with no slash at its end.
//
// A loader's base is the provider's, said once for all its models, and an
// Anthropic model may be served under /v1 of it: Copilot's loader says
// https://api.githubcopilot.com, while its Claude models are on
// /v1/messages (models.dev's api.url .../v1; OpenCode's own Copilot
// provider sends them to the loader's base + "/v1"). Sent to the bare base
// they went to /messages and Copilot answered 404 (cyoking1 on X). So an
// Anthropic model whose own URL ends in /v1 is sent under the loader's
// base + /v1, when that base doesn't end in it already.
func pluginRequestBase(pp plugin.Provider, m plugin.Model, loader string) string {
	base := strings.TrimRight(firstOf(loader, m.URL, pp.API, npmBase[m.NPM]), "/")
	if base == "" || loader == "" || pluginProtocol(pp.ID, m) != Anthropic {
		return base
	}
	if strings.HasSuffix(strings.TrimRight(m.URL, "/"), "/v1") && !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base
}

// SignInHeader is how a plugin says what its answer means for the
// account's sign-in, whatever its status, so it can answer with the
// status its built-in did: "expired" marks the account lapsed, as a
// built-in whose vendor refused the sign-in marked it, though the status
// be a 502; "kept" leaves the account as it is, as a built-in answering a
// 401 of the vendor's without its sign-in refused did; "renewed" clears
// the mark, as a built-in whose sign-in renewed took it off whatever the
// request then met. Without it a 401 marks the account and a success
// clears the mark.
const SignInHeader = "X-Magpie-Sign-In"

// SentModelHeader is how a plugin says the model id it sent the vendor,
// when it picks one magpie can't: Antigravity's plugin sends a family as
// the variant of it the effort picks from the account's own list
// (gemini-3.1-pro at high goes as gemini-3.1-pro-high). The gateway keeps
// it as the try's and the ledger row's Wire, read from a plugin's answer
// only; like every X-Magpie- header it never reaches the agent.
const SentModelHeader = "X-Magpie-Sent-Model"

// ShapeRefusedHeader, "1" on an error, is how a plugin says it turned the
// request away over something it alone can't send on (agy-tui's link to
// an image, an audio part, a tool that isn't a function, a message longer
// than agy types in one), not over a request no vendor would take: a
// routing group then asks its next member, as for a vendor's own word
// that it can't read the request's shape (the gateway's shapeRefused),
// and the plugin doesn't rest (mayne_wong on X: a group ended at agy-tui's
// 400 while agy-cli, next in it, took the same request). Only a plugin is
// taken at its word; like every X-Magpie- header it never reaches the
// agent.
const ShapeRefusedHeader = "X-Magpie-Shape-Refused"

// ModelUnserved are how a vendor says the model isn't one it serves this
// key, or this way — words another provider, or key, may not answer with
// (the gateway's unservedWords, read decoded: catalog.Words): ModelScope's
// 400 for a model id none of its instances serves, "Model id : … , has no
// provider supported" (#2887), and Azure OpenAI's DeploymentNotFound, whose
// message "The API deployment for this resource does not exist" a relay
// passes on as a 400 (its 404 fails over by its status already). And
// Anthropic's 404 for a model the account may not call: through Claude
// Code "There's an issue with the selected model (claude-mythos-5-2). It
// may not exist or you may not have access to it.", from the API
// {"type":"not_found_error","message":"model: claude-mythos-5-2"} — that
// model rests on that account, not the account for all its models
// (ZacharyZhang on X). And a relay's 400 for a model the channel it
// landed on doesn't know while its other channels serve it, code
// invalid_model, words 「上游不认识这个模型」: an underscore isn't "invalid
// model", and 不认识 wasn't among the Chinese words, so a group ended at
// that member. And the agy plugin's bridge, refusing a model one signed-in
// agy account lacks while another lists it, "agy bridge: model X is
// unavailable to this agy account" (#9129): that account's model, not the
// account or the request, so the next account is asked and only the model
// rests there. And Vercel AI Gateway's 403 for a key scoped to Token
// Pass asked a model the pass doesn't feature, "This API key is scoped to
// Vercel Token Pass and can only be used with Token Pass models."
// (vercel.com/docs/ai-gateway/token-pass, Errors): the model, not the
// key, which serves the pass's models as before (justacati on X).
// "unsupported", "unknown" and "invalid" after "model" are whole words:
// an OpenAI error's type and code ("invalid_request_error",
// "unsupported_value") follow a message that ends in "this model." and
// are not the model refused (a relay's "Model not exist." was read as
// unserved only by that type, and is named now, as is "This model has
// no zero-data-retention upstream"). Read so, ChatGPT's "Audio input is not
// supported by this model." left three accounts a day as lacking
// gpt-6.3-astra, and Codex was told every account was at its cap.
var ModelUnserved = lazyre.New(`(?i)model.{0,80}(not (supported|accessible|available|found|enabled|allowed|exists?)|unsupported\b|does ?n[o']t exist|may not exist or you may not have access|unknown\b|invalid\b)|agy bridge: model [a-z0-9._:/-]+ is unavailable to this agy account|can only be used with token pass models|not_found_error.{0,40}"model: |(no such|unknown|invalid|unsupported) model|model_not_found|invalid_model|has no provider supported|model has no [a-z -]{1,40} upstream|deployment[ _]?not[ _]?found|deployment.{0,60}does ?n[o']t exist|模型.{0,12}(不存在|不支持|无权|未开通|不认识|无法识别)|(不认识|无法识别).{0,12}模型`)

// signInWords are words of a refusal about the sign-in itself, which a
// model named beside them doesn't make the model's: "model gpt-x: invalid
// token" is the token.
var signInWords = lazyre.New(`(?i)token|api.?key|credential|sign.?in|log.?in|expired|session|令牌|密钥|登录|过期`)

// modelOnly401 says a 401 a plugin answered without SignInHeader is about
// the model, not the account's sign-in: its body says the model isn't
// served (ModelUnserved) and nothing of the sign-in. A plugin answering
// "this model isn't available to you" with 401 marked every account the
// request failed over to as needing a new sign-in (plugins#468), for a
// credential that was fine. Only the start of the body is read, and given
// back whole for the gateway to read as before.
func modelOnly401(resp *http.Response) bool {
	if resp.StatusCode != http.StatusUnauthorized || resp.Body == nil {
		return false
	}
	head, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), resp.Body), resp.Body}
	if err != nil || len(head) == 0 {
		return false
	}
	words := catalog.Words(head)
	return ModelUnserved.Match(words) && !signInWords.Match(words)
}

// notePluginSignIn marks or clears an account's lapse as the plugin's
// answer says, and takes SignInHeader off it. A 401 it says nothing of
// that is about the model alone leaves the account as it is (kept).
func notePluginSignIn(pp plugin.Provider, account string, resp *http.Response) {
	said := strings.ToLower(strings.TrimSpace(resp.Header.Get(SignInHeader)))
	resp.Header.Del(SignInHeader)
	if said == "" && modelOnly401(resp) {
		said = "kept"
	}
	notePluginSaid(pp, account, said, resp.StatusCode)
}

// notePluginSaid marks or clears an account's lapse as the plugin said
// ("expired", "kept", "renewed"), or, when it said nothing, as status
// reads: a 401 marks it and a success clears it.
func notePluginSaid(pp plugin.Provider, account, said string, status int) {
	switch said {
	case "expired":
		notePluginLapse(pp, account, http.StatusUnauthorized)
	case "renewed":
		notePluginLapse(pp, account, http.StatusOK)
	case "kept":
	default:
		notePluginLapse(pp, account, status)
	}
}

func init() {
	// a plugin's model list is asked through the proxy of the account it
	// is the list of, as a built-in's is fetched through the account's
	plugin.ProxyFor = func(id, key string) string {
		mid := PluginID(id)
		if key == "" {
			return ProxyOf(mid)
		}
		for _, l := range readLogins() {
			if l.Agent == "plugin:"+id && l.Home == key {
				return ProxyOfLogin(mid, l.User)
			}
		}
		return ProxyOf(mid)
	}
	// a plugin provider switched off in magpie isn't asked its models:
	// Off means no request goes to it (ChangQiu on Discord)
	plugin.ListingOff = pluginsOff
	plugin.ListingAskedOnly = askedOnlyIDs
	// a models hook saying its account's sign-in expired marks it, as a
	// built-in whose model list the vendor refused marked the account
	plugin.OnSignIn(signInToldByHost)
	// an account's usage read past whoever asked for it writes its plan
	// in logins.json: a test's end waits for it (#10390)
	plugin.OnSettle(func() { ReadsOutEnded(time.Minute) })
}

// signInToldByHost is what a plugin said, outside an answer, of its
// account's sign-in (plugin.OnSignIn): the account is marked or cleared.
// A provider not listed yet (told while the providers were first read)
// waits for the listing under way, the paced one every caller shares
// (plugin.WaitListed), a minute at most, and asks nothing when the
// listing kept is the plugins' answer already. It asked the plugins
// directly before: a full listing of every plugin, outside the pace the
// host's changes are listed at (c83193bd4), for each thing a host said
// of an account whose provider no listing named yet (#8064).
func signInToldByHost(id, account, said string) {
	pp, ok := pluginOfAgent("plugin:" + id)
	if !ok {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		plugin.WaitListed(ctx)
		if pp, ok = pluginOfAgent("plugin:" + id); !ok {
			pp = plugin.Provider{ID: id}
		}
	}
	notePluginSaid(pp, account, said, 0)
}

func modelAPIID(m plugin.Model) string {
	if m.APIID != "" {
		return m.APIID
	}
	return m.ID
}

// withModel is body asking for model.
func withModel(body []byte, model string) []byte {
	if b, ok := replaceModel(body, model); ok {
		return b
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(body, &v) != nil || v == nil {
		return body
	}
	v["model"], _ = json.Marshal(model)
	if b, err := json.Marshal(v); err == nil {
		return b
	}
	return body
}

// replaceModel is body with its one top-level "model", a string, replaced
// by model and every other byte as it came; false when body isn't JSON or
// has no such "model". Decoding a body and marshalling it again to ask
// a plugin for its model id allocated ten times a 45 MB request (#4004).
func replaceModel(body []byte, model string) ([]byte, bool) {
	if !jsonread.ValidBytes(body) {
		return nil, false
	}
	n := 0
	for _, k := range gjson.GetBytes(body, "@keys").Array() {
		if k.Str == "model" {
			n++
		}
	}
	was := gjson.GetBytes(body, "model")
	at := was.Index
	if n != 1 || was.Type != gjson.String || at <= 0 {
		return nil, false
	}
	name, _ := json.Marshal(model)
	out := make([]byte, 0, len(body)-len(was.Raw)+len(name))
	out = append(out, body[:at]...)
	out = append(out, name...)
	return append(out, body[at+len(was.Raw):]...), true
}

func firstOf(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// Do sends req, through the account's own transport when it has one (a
// plugin's), the client the account asks for this request when it asks
// for one (ZCode's Start Plan: zcodeStartClient), and client otherwise,
// following a redirect only to the request's own origin (Keyed).
//
// A request sent for magpie's own test (probelog.With) is written into the
// request log here, whichever way it goes: a plugin's fetch and a client
// of the account's own pass no transport that would.
func (p Provider) Do(client *http.Client, req *http.Request) (*http.Response, error) {
	if ctx := req.Context(); probelog.Pending(ctx) {
		start := time.Now()
		req = req.WithContext(probelog.Taken(ctx))
		res, err := p.do(client, req)
		status := 0
		if err == nil {
			status = res.StatusCode
		}
		probelog.Note(ctx, req.URL.String(), req.Method, start, status, err)
		return res, err
	}
	return p.do(client, req)
}

// SendsThroughPlugin, set by the gateway, is told of each request handed
// to a plugin's account, which goes past the gateway's own transport, as
// it goes, and what came back for it: the call's headers both ways, for
// Recent calls (gateway's wire_headers.go).
var SendsThroughPlugin func(id string, req *http.Request) func(*http.Response, error)

func (p Provider) do(client *http.Client, req *http.Request) (*http.Response, error) {
	if p.Account != nil && p.Account.transport != nil {
		if StaysHere(req.Context(), p) {
			if req.Body != nil {
				req.Body.Close()
			}
			return localFolderReply(p, req), nil
		}
		if SendsThroughPlugin == nil {
			return p.Account.transport(req)
		}
		done := SendsThroughPlugin(p.ID, req)
		res, err := p.Account.transport(req)
		done(res, err)
		return res, err
	}
	if p.Account != nil && p.Account.clientFor != nil {
		if c := p.Account.clientFor(req); c != nil {
			client = c
		}
	}
	req.Header.Del(ConversationHeader)
	// the account's credential goes to its own origin only (redirect.go)
	return Keyed(client).Do(req)
}

// pluginsOff is the plugins' own ids of the plugin providers switched off
// in magpie, which a listing of the plugins asks nothing: a plugin's id
// is magpie's (PluginID) as it is, or with "-plugin" taken off. It reads
// providers.json alone, never the plugins' list, which a listing is
// asking for.
func pluginsOff() []string {
	var out []string
	for _, p := range storedProviders() {
		if !p.Off {
			continue
		}
		for _, id := range []string{p.ID, strings.TrimSuffix(p.ID, "-plugin")} {
			if id != "" && PluginID(id) == p.ID && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}
