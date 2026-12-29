// Package catalog knows which models exist. It reads the models.dev catalog
// (from magpie's own cache or OpenCode's), Codex's model cache, and falls back
// to a small built-in list so the picker is never empty.
package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
)

// Model is one entry the picker can offer.
type Model struct {
	ID          string // e.g. "claude-sonnet-5"
	Name        string // display name
	Provider    string // models.dev provider id
	Released    string // YYYY-MM-DD, used for ordering
	Efforts     []string
	Temperature *bool  // false when the model refuses temperature/top_p
	Price       *Price // USD per million tokens, when models.dev lists it
	// Keys, for a vendor whose keys each see models of their own, are the
	// keys (by fingerprint) whose list has this one; empty is every key.
	Keys []string `json:",omitempty"`
	// EffortsBorrowed is set when Efforts are not the source's word but
	// borrowed for its id (a plugin's model that thinks with no variants):
	// a model listed by another id (provider's localIDs) borrows them for
	// that id again.
	EffortsBorrowed bool `json:"-"`
	// LlamaCpp is /models' owned_by hint, used only during fetch. Keep
	// the template switches confirmed by /props, not the template itself.
	LlamaCpp       bool `json:"-"`
	TemplateEffort bool `json:",omitempty"` // chat_template_kwargs.reasoning_effort
	TemplateOff    bool `json:",omitempty"` // the template calls none "off"
	// APIs, when the vendor says, are the APIs the model is served on
	// ("chat", "responses", "anthropic"); empty is not known.
	APIs []string `json:",omitempty"`
	// Types, on a model of a relay's list, are which of OpenAI's two APIs
	// its supported_endpoint_types names ("chat", "responses"), kept only
	// where it names Responses (openAITypes). Unlike APIs it bars the model
	// from none: a relay writes each channel's defaults there, and serves
	// a Claude it lists as "anthropic" on Chat all the same. It says where
	// a model may be asked besides (Provider.AskResponsesAtChatBase).
	Types []string `json:",omitempty"`
	// Prefers, on a model of another magpie's list, is the API that magpie
	// asks it on best (magpie_prefers): "responses" for a GPT its OpenAI
	// key or ChatGPT sign-in is best asked on there, or a routing group
	// whose members are; "" when it didn't say.
	Prefers string `json:",omitempty"`
	// ChatPDF, on a model of another magpie's list, is whether that magpie
	// safely accepts inline PDFs as Chat Completions file parts for this
	// model (magpie_chat_pdf): true for a PDF-capable Chat plugin, a model
	// whose backend speaks a non-Chat API, a further remote-magpie hop that
	// says the same, or a routing group containing one; false for a regular
	// third-party Chat upstream (#934).
	ChatPDF bool `json:",omitempty"`
	// ChatOffice, on a model of another magpie's list, is whether that magpie
	// safely accepts inline Office/OpenDocument files as Chat Completions file
	// parts for this model (magpie_chat_office), mirroring ChatPDF.
	ChatOffice bool `json:",omitempty"`
	// Interactions, on a model of a Copilot account's list, is set when
	// the list names it on Google's Interactions API ("/interactions" in
	// its supported_endpoints), where the gateway asks an Interactions
	// request for it as it came (gateway's copilotIxServes). In magpie's
	// own models for an agent it is that, for a model alone
	// (provider.Provider.ServesInteractions): what Pi is given
	// google-interactions for (wv4kvKSQAWfm4Nq on X).
	Interactions bool `json:",omitempty"`
	// Endpoints, in magpie's own models for an agent, are the gateway
	// paths a request for it is relayed on as it is
	// (provider.NativeEndpoints, /v1/models' native_endpoints); a group's
	// are those every member relays (provider.GroupEndpoints), which
	// /v1/models leaves out; none for a model translated anyway.
	Endpoints []string `json:"-"`
	// Images is set on a model that takes images as input.
	Images bool `json:",omitempty"`
	// ImageInput is the source's explicit answer; nil means it did not say.
	ImageInput *bool `json:",omitempty"`
	// ImageCountBudget is the least number of images one request may carry,
	// from the user's provider limits: a model's own provider limit, or the
	// least known limit among a group's current members. 0 is not known.
	ImageCountBudget int `json:"-"`
	// Members, on a routing group, are the models it hands turns to, as the
	// ids they are served under here ("provider/model", a group in it
	// followed down to its models): codexcat resolves a group's Codex
	// instructions by them (#10198). Empty for any other model, and for a
	// group of another magpie's list, whose members aren't known here.
	Members []string `json:"-"`
	// InputModalities and OutputModalities are what the model takes and
	// gives (text, image, audio, video, pdf) as its source listed them;
	// nil is not said. Images (and the user's override of it) still
	// decides "image" (provider.Entry.Modalities).
	InputModalities  []string `json:",omitempty"`
	OutputModalities []string `json:",omitempty"`
	// Context is how many tokens a prompt may hold, when known: models.dev's
	// input limit, else its context window.
	Context int `json:",omitempty"`
	// MaxContext is the most a prompt may hold when asked for, above
	// Context: Codex's max_context_window (872k on GPT-6, 272k by default).
	MaxContext int `json:",omitempty"`
	// Output is the most tokens a reply may hold, when known.
	Output int `json:",omitempty"`
	// OutputSet is set when Output is a Max output the user typed for the
	// model or its provider (provider.Entry.OutputSet): an agent that trims
	// a vendor's figure for its own reasons hands this one on as it is.
	OutputSet bool `json:"-"`
	// LevelsNamed is set on a routing group whose Efforts are levels the
	// user named on it (provider.Entry.LevelsNamed): Codex is offered no
	// Persistent beside them, nor Ultra without max (codexcat.Levels).
	LevelsNamed bool `json:"-"`
	// PersistentToo is set on an OpenAI model that has Codex's Persistent
	// at OpenAI, at an account that serves it without the level (Copilot's
	// GPT-6.3 Astra): Codex is offered it there too, and the gateway asks
	// the model's strongest level for it (provider.persistentStandIn).
	PersistentToo bool `json:"-"`
	// Compact is where the user has Codex compact a conversation on this
	// model (#876), its own or its provider's (settings.ModelCompacts), or
	// Context itself when that is a window the user typed (#1809,
	// provider.CompactFor): the window it is told when Context is longer.
	// 0 is none set, for the one for every model (settings.Compact).
	Compact int `json:",omitempty"`
	// Plain, on a model of another magpie's list, is its name there alone
	// (display_name), when Name is its label there, with that magpie's
	// provider after it (magpie_label): the name Provider in model names
	// Off has here (ARNO on Discord).
	Plain string `json:",omitempty"`
	// By, on a model of another magpie's list, is the provider that
	// magpie names as serving it (magpie_by): its own provider's name, or,
	// for a model it has from a magpie further on, the one there, the
	// first in the chain. Its Remote magpie's upstream names (Provider's
	// UpstreamProviders) say it after the model (lcc580 on X). ByGroup
	// for one of its routing groups (RoutingGroup).
	By string `json:",omitempty"`
	// Shown is Name as a list shows it, when that differs: with the name
	// the user gave the subscription serving it in place of its vendor's
	// (provider.Provider.Shown), told by another magpie of its own
	// (magpie_label_shown), or in a list magpie hands Codex. ByShown is By
	// so (magpie_by_shown). For lists alone: Codex writes a description,
	// and magpie the models it adds to spawn_agent, into the prompt, and
	// those say Name.
	Shown   string `json:",omitempty"`
	ByShown string `json:",omitempty"`
	// Local, on a model of another magpie's list, is the logo of the
	// server on a computer of that magpie's user that runs it there, as
	// its list said (magpie_local): Ollama's, LM Studio's. "" for a
	// vendor's or a relay's model, and from a magpie before the field.
	// Its models are drawn as a group of their own, as the user's own
	// Ollama's are (maohy915 on X: 远程magpie中Ollama的还没有单独列出).
	Local string `json:",omitempty"`
	// Via, on a model of another magpie's list, is the magpies it passes
	// through to its vendor, that one last (magpie_via.go)
	Via []string `json:",omitempty"`
	// Cards, on a routing group of another magpie's list, are the
	// provider paths there of the group's members (magpie_cards): the ids
	// that magpie's quota cards of them go by ("codex", "office/codex"),
	// so a Remote magpie ticked for the group alone still shows the
	// quotas behind it (huige545 on X). CardsTold says that magpie told
	// them, none found included; a magpie before the field tells nothing,
	// and the group's providers are unknown there.
	Cards     []string `json:",omitempty"`
	CardsTold bool     `json:",omitempty"`
	// Apart, in a list magpie hands Codex, is what tells the model from
	// another entry Codex's picker would call the same (two providers
	// named Codex each serving GPT-6.1-Sol, nb5p on Discord): its
	// provider's id. Said in the entry's display_name alone
	// (codexcat.Entries), which stays in Codex's picker; never in its
	// description or Name, which go upstream in spawn_agent's list of
	// models. Kept in the list's tag, so a change has Codex ask again.
	Apart string `json:",omitempty"`
	// Fast is set on a model Codex may ask for priority processing (its
	// Fast mode): one a ChatGPT account serves.
	Fast bool `json:",omitempty"`
	// Seals is set on a model whose provider seals a multi-agent V2
	// lead's subagent tasks as the ChatGPT backend does: one of no sign-in
	// on the Responses API (a relay of that backend, Sub2API or CPA,
	// #1109; OpenAI's own API), or a group with such a member. With
	// "subagents on any model" (settings.CodexAgentsV1) its Codex entry
	// says V1 as the ChatGPT account's do (codexcat.Entries; brethhbbm on
	// X: relay/gpt-6-astra kept its subagents).
	Seals bool `json:",omitempty"`
	// Tiers, in one ChatGPT account's own model list, are the service
	// tiers its plan offers on the model ("priority", "ultrafast"); in
	// another magpie's, the tiers it offers its Codex on the model
	// (#1234); in a provider plugin's, the tiers it says its vendor serves
	// the model at (#2514).
	Tiers []string `json:",omitempty"`
	// Cyber, in one ChatGPT account's own model list, are the Cyber access
	// programs its list offers the account on the model, of those Codex
	// knows: "standard", "daybreak_blue", "daybreak_red" (OpenAI's
	// Daybreak; codex-rs ModelAccessPrograms.cyber). A request asks one by
	// access_programs (provider.CodexDaybreak).
	Cyber []string `json:",omitempty"`
	// OwnTier is set on a model of a provider the user added by its
	// address, which the gateway sends the tier Codex asks for as it is
	// (gateway Request.Tier): Codex offers it the tiers of its own entry
	// for the same model, Fast on another GPT model.
	OwnTier bool `json:",omitempty"`
	// FastOffered is set on a model the user said serves Fast though its
	// vendor's list offers no tier (provider.FastOffered, #8107): Codex is
	// offered Fast on the entry the vendor lists it under too. Not kept
	// with a list: it is the user's, worked out each time.
	FastOffered bool `json:"-"`
	// CodexFast is set on a GPT model a ChatGPT account serves itself, not
	// through a routing group: one Codex's /fast (service_tier "priority")
	// is asked of, which OpenCode is offered as fast variants (#2379).
	// Not kept with a list: it is the provider's, worked out each time.
	CodexFast bool `json:"-"`
	// AgentsV1 is a plugin's explicit choice for Codex, ahead of the
	// version inferred from the model's family or reasoning levels.
	AgentsV1 bool `json:",omitempty"`
	// AgentsV2 is set on a model Codex is told multi-agent V2 for, so its
	// Ultra hands work to Codex's agents: one offering Ultra that no
	// ChatGPT account answers for (provider.Entry's).
	AgentsV2 bool `json:",omitempty"`
	// Draws is set on a vendor-listed model that makes images (gpt-image-1,
	// a relay's flux): kept with the list for Settings → Models → Images, never
	// offered to agents as a model to talk to.
	Draws bool `json:",omitempty"`
	// Films is set on a model another magpie lists as one it makes videos
	// with (a Remote magpie's Grok Imagine Video): kept with the list for
	// its videos API, never offered as a model to talk to or draw with.
	Films bool `json:",omitempty"`
	// PickedOnly is set on another magpie's image or video model that its
	// Automatic never picks, as it said (magpie_picked_only): a WorkBuddy
	// plan's, each of whose images costs the plan's credits. It draws or
	// films here only when picked or named, as it does there.
	PickedOnly bool `json:",omitempty"`
	// Serves is set on a vendor-listed model made for an API other than
	// chat, images or video (ServesEmbedding, ServesRerank, ServesSpeech,
	// ServesTranscription): kept with the list for that API's routes and
	// their groups of one kind (provider.KindGroup), never offered to
	// agents as a model to talk to (#5339, XYenon on Discord).
	Serves string `json:",omitempty"`
	// Ends is the last day (2006-01-02) its vendor's list gives the model
	// (OpenAI's shutdown_date): the day it stops being served.
	Ends string `json:",omitempty"`
	// Decides marks a decision model another magpie explicitly lists,
	// including models whose ids don't name Jev.
	Decides bool `json:",omitempty"`
	// Free is set on a model a subscription serves at no cost to its
	// allowance: WorkBuddy's "credits": "x0.00", OpenCode Go's
	// "monthly_usage": null.
	Free bool `json:",omitempty"`
	// Rate is what a request costs of a subscription's credits, as a
	// multiple, when its vendor lists it: Qoder's price_factor (0.5),
	// WorkBuddy's "credits": "x0.03". 0 is not listed, or Free.
	Rate float64 `json:",omitempty"`
	// RateWas is the rate before a discount running now, when the vendor
	// says it: Qoder's Qwen3.8-Flash at 0× with 0.1× struck through.
	RateWas float64 `json:",omitempty"`
	// Tag is a plugin's own few words on the model (plugin.Model's Tag),
	// shown beside it as written; "" is none.
	Tag string `json:",omitempty"`
	// Note, on a routing group of magpie's Codex catalog, is the user's
	// own word on it (provider.Entry.Note): its entry's description, in
	// place of its name (codexcat's madeEntry). Never stored.
	Note string `json:"-"`
	// Reasoning is set on a model that thinks, whether or not it takes
	// levels: mimo-v2.6-flash thinks with a switch alone (#402).
	Reasoning bool `json:",omitempty"`
	// AlwaysThinks is set on a model its vendor's list says always thinks,
	// with no way to turn it off: Kimi Code's supports_thinking_type
	// "only" (reasoning.type). Kimi Code is told always_thinking for it.
	AlwaysThinks bool `json:",omitempty"`
	// AsksAdaptively is set on a routing group dsh asks on Messages whose
	// every member is asked adaptively there (gateway.AsksAdaptively,
	// which a group's own id doesn't answer): dsh gives it pi-ai's
	// forceAdaptiveThinking, as it does such a member alone, so its xhigh
	// and max aren't clamped to a high budget (#6778).
	AsksAdaptively bool `json:",omitempty"`
	// Heading and HeadingKey, in dsh's list with Provider before model
	// names (provider.SuffixFirst), are the provider its picker heads the
	// model with, and that provider's id: dsh draws a heading per route,
	// so magpie writes a route per provider (Kanade_01022 on X). "Routing
	// groups" and "" for a routing group; both empty in every other list.
	Heading    string `json:"-"`
	HeadingKey string `json:"-"`
	// APIsSet is the API the user set the model to be asked on (its
	// provider's ModelAPI), and for a routing group the ones set on the
	// members it names, as "provider/model=api" joined by ","; "" where none
	// is set. dsh keeps a model on the route it was first written to until
	// this changes (agent's dshStays).
	APIsSet string `json:"-"`
	// DynamicTools is set on a model its vendor's list says loads tools
	// mid-conversation: Kimi Code's supports_dynamic_tools
	// (tools.dynamic_load). Kimi Code is told dynamically_loaded_tools.
	DynamicTools bool `json:",omitempty"`
	// DefaultEffort is the effort the vendor's list says the model thinks
	// at when none is asked: Kimi Code's think_efforts.default_effort
	// (reasoning.effort.default). "" is not said.
	DefaultEffort string `json:",omitempty"`
	// WebSearch is how another magpie (a Remote magpie) searches the web
	// for the model when a web search tool is offered: "native", its own
	// provider by itself, or "magpie", with that magpie's searcher; "" it
	// doesn't, or didn't say. A plugin's model it says searches by itself
	// (m.searches) is "native" too.
	WebSearch string `json:",omitempty"`
	// Codex, on a model a vendor lists the way Codex's own catalog does
	// (a sub2api asked with Codex's client_version), is that entry as the
	// vendor gave it (CodexEntry): Codex is handed it as it is, its
	// instructions and window and all, rather than an entry magpie made up
	// from models.dev (ctopsc on Discord). Its context_window,
	// max_context_window, input_modalities and reasoning levels are read
	// into the fields above too, so the rest of magpie says what it says.
	Codex json.RawMessage `json:",omitempty"`
}

// CodexLevels are the efforts of a Codex catalog entry's
// supported_reasoning_levels; false when raw is no such entry.
func CodexLevels(raw json.RawMessage) ([]string, bool) {
	if len(raw) == 0 || !CodexEntry(raw) {
		return nil, false
	}
	var e struct {
		Levels any `json:"supported_reasoning_levels"`
	}
	json.Unmarshal(raw, &e)
	return levelsOf(e.Levels), true
}

// CodexEntry reports whether raw, one row of a model list, is a model as
// Codex's own catalog lists it (/backend-api/codex/models, codex-rs's
// ModelInfo): a slug, its reasoning levels, its shell and its
// instructions. A plain OpenAI list's row has none of them.
func CodexEntry(raw json.RawMessage) bool {
	var e struct {
		Slug         string          `json:"slug"`
		Levels       json.RawMessage `json:"supported_reasoning_levels"`
		Shell        json.RawMessage `json:"shell_type"`
		Instructions json.RawMessage `json:"base_instructions"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return false
	}
	return e.Slug != "" && len(e.Levels) > 0 && len(e.Shell) > 0 && len(e.Instructions) > 0
}

func imageInput(modalities []string) *bool {
	if modalities == nil {
		return nil
	}
	yes := slices.Contains(Kinds(modalities), "image")
	return &yes
}

// Kinds is a list's modalities as models.dev words them (text, image,
// audio, video, pdf), each once and in the order first met. A vendor may
// list the media types it takes instead: OpenCode Go's /models gives
// deepseek-v4.1-flash ["text","image/jpeg","image/png","image/gif",
// "image/webp"] and Gemini's application/pdf, which read word for word
// were no "image", so every model there that sees was taken for
// text-only (zeo9901 on Discord). An unknown word is kept as it is; nil
// stays nil, a list that said nothing.
func Kinds(modalities []string) []string {
	if modalities == nil {
		return nil
	}
	out := make([]string, 0, len(modalities))
	for _, m := range modalities {
		k := strings.ToLower(strings.TrimSpace(m))
		if typ, _, ok := strings.Cut(k, "/"); ok {
			switch {
			case typ == "image" || typ == "video" || typ == "audio" || typ == "text":
				k = typ
			case k == "application/pdf":
				k = "pdf"
			}
		}
		if k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// Price is what a model costs, in USD per million tokens.
type Price struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
	// CacheWrite1h is what a cache write kept for an hour costs, Anthropic's
	// 1-hour TTL, which it bills at 2× input where a 5-minute write (the
	// CacheWrite above) is 1.25×. 0 is not given: such a write is then
	// counted at the 5-minute price, as no other vendor has an hour's
	// writes to bill apart; a Claude model's is 2× input (OneHourFor).
	CacheWrite1h float64 `json:"cache_write_1h,omitempty"`
	// Tiers are the prices a request is billed at, whole, once its input
	// goes over a size (OpenAI's gpt-6-astra: 2× input and cache, 1.5×
	// output above 272K), lowest first. models.dev lists them as "tiers" of
	// type "context".
	Tiers []Tier `json:"tiers,omitempty"`
	// Peak, when set, says this is an off-peak price, billed at PeakFactor
	// times it in Peak's hours (Price.In): a DeepSeek model's list price at
	// a provider that bills by DeepSeek's hours. A price the user set has
	// none.
	Peak Peak `json:"peak,omitempty"`
}

// Tier is a price from a request's input size on: what the whole request
// costs once its input, cached and cache-written tokens included, is over
// Above tokens.
type Tier struct {
	Above        int     `json:"above"`
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cache_read"`
	CacheWrite   float64 `json:"cache_write"`
	CacheWrite1h float64 `json:"cache_write_1h,omitempty"`
}

// UnmarshalJSON reads a price as magpie writes it, and as models.dev does,
// whose tiers name their size as {"tier": {"type": "context", "size": N}}
// and may leave a part out, which is then the base price's. A tier of
// another type, or of no size, is left out.
func (p *Price) UnmarshalJSON(b []byte) error {
	type flat Price
	var raw struct {
		flat
		Tiers []struct {
			Above        int      `json:"above"`
			Input        *float64 `json:"input"`
			Output       *float64 `json:"output"`
			CacheRead    *float64 `json:"cache_read"`
			CacheWrite   *float64 `json:"cache_write"`
			CacheWrite1h *float64 `json:"cache_write_1h"`
			Tier         *struct {
				Type string `json:"type"`
				Size int    `json:"size"`
			} `json:"tier"`
		} `json:"tiers"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*p = Price(raw.flat)
	p.Tiers = nil
	or := func(v *float64, base float64) float64 {
		if v != nil {
			return *v
		}
		return base
	}
	for _, t := range raw.Tiers {
		above := t.Above
		if t.Tier != nil {
			if t.Tier.Type != "" && t.Tier.Type != "context" {
				continue
			}
			above = t.Tier.Size
		}
		if above <= 0 {
			continue
		}
		p.Tiers = append(p.Tiers, Tier{Above: above, Input: or(t.Input, p.Input), Output: or(t.Output, p.Output),
			CacheRead: or(t.CacheRead, p.CacheRead), CacheWrite: or(t.CacheWrite, p.CacheWrite), CacheWrite1h: or(t.CacheWrite1h, 0)})
	}
	slices.SortFunc(p.Tiers, func(a, b Tier) int { return a.Above - b.Above })
	return nil
}

// OneHourFor gives a Claude model's price its 1-hour cache write where none
// is given — models.dev lists none, and a price the user gives may leave it
// out: 2× input, as Anthropic bills it for every model, wherever the model
// has a (5-minute) cache write price at all. Any other model's stays
// unset, its writes all at the 5-minute price: only Anthropic has a 1-hour
// one (PAMI on Discord: gpt-6-astra was shown a $20 one that isn't).
func OneHourFor(id string, p *Price) {
	if p == nil || p.CacheWrite <= 0 || p.CacheWrite1h > 0 || !isClaude(id) {
		return
	}
	p.CacheWrite1h = 2 * p.Input
	for i := range p.Tiers {
		if p.Tiers[i].CacheWrite1h <= 0 {
			p.Tiers[i].CacheWrite1h = 2 * p.Tiers[i].Input
		}
	}
}

func isClaude(id string) bool { return strings.Contains(strings.ToLower(id), "claude") }

// Times is the price at r times each of its parts.
func (p Price) Times(r float64) Price {
	out := Price{Input: p.Input * r, Output: p.Output * r, CacheRead: p.CacheRead * r, CacheWrite: p.CacheWrite * r, CacheWrite1h: p.CacheWrite1h * r, Peak: p.Peak}
	for _, t := range p.Tiers {
		out.Tiers = append(out.Tiers, Tier{Above: t.Above, Input: t.Input * r, Output: t.Output * r, CacheRead: t.CacheRead * r, CacheWrite: t.CacheWrite * r, CacheWrite1h: t.CacheWrite1h * r})
	}
	return out
}

// Same is whether two prices are the same in every part and tier.
func (p Price) Same(q Price) bool {
	return p.Input == q.Input && p.Output == q.Output && p.CacheRead == q.CacheRead && p.CacheWrite == q.CacheWrite &&
		p.CacheWrite1h == q.CacheWrite1h && slices.Equal(p.Tiers, q.Tiers) && p.Peak == q.Peak
}

// At is the flat price a request whose input, cached and cache-written
// tokens included, comes to prompt tokens is billed at: that of the highest
// tier it is over, else the base price. OpenAI counts a request's input
// with its cached tokens in it, and bills the whole request at the tier.
func (p Price) At(prompt int) Price {
	flat := Price{Input: p.Input, Output: p.Output, CacheRead: p.CacheRead, CacheWrite: p.CacheWrite, CacheWrite1h: p.CacheWrite1h, Peak: p.Peak}
	for _, t := range p.Tiers {
		if prompt > t.Above {
			flat = Price{Input: t.Input, Output: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, CacheWrite1h: t.CacheWrite1h, Peak: p.Peak}
		}
	}
	return flat
}

// OneHour is what a 1-hour cache write costs at this flat price: the price
// given, else the 5-minute one (a Claude model's is given, OneHourFor).
func (p Price) OneHour() float64 {
	if p.CacheWrite1h > 0 {
		return p.CacheWrite1h
	}
	return p.CacheWrite
}

// Cost of a call at this price, every cache write a 5-minute one.
// Reasoning tokens are billed as output by every vendor, and are already
// inside the output count.
func (p Price) Cost(input, output, cacheRead, cacheWrite int) float64 {
	return p.CostSplit(input, output, cacheRead, cacheWrite, 0)
}

// CostSplit is Cost where cacheWrite1h of the cacheWrite tokens were
// written for an hour, billed at that price, and the rest for 5 minutes.
// The whole call is billed at the tier its input reaches.
func (p Price) CostSplit(input, output, cacheRead, cacheWrite, cacheWrite1h int) float64 {
	cacheWrite1h = min(max(cacheWrite1h, 0), max(cacheWrite, 0))
	f := p.At(input + cacheRead + cacheWrite)
	return (float64(input)*f.Input + float64(output)*f.Output +
		float64(cacheRead)*f.CacheRead + float64(cacheWrite-cacheWrite1h)*f.CacheWrite +
		float64(cacheWrite1h)*f.OneHour()) / 1e6
}

type mdProvider struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Env  []string `json:"env"`
	// API is the base URL models.dev says the provider serves its models
	// at (AMD's https://developer.amd.com.cn/radeon/api/v1)
	API    string    `json:"api"`
	Models *modelSet `json:"models"`
}

type mdModel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ReleaseDate string `json:"release_date"`
	// Status is models.dev's word on the model at this provider: "alpha",
	// "beta", or "deprecated" for one the vendor has stopped serving
	// (Deprecated)
	Status string `json:"status"`
	// Family is the line models.dev puts the model in (gpt-sol, mimo):
	// the levels a new one it lists without any most likely takes
	Family      string        `json:"family"`
	Temperature *bool         `json:"temperature"` // false: rejects temperature/top_p
	Thinks      bool          `json:"reasoning"`
	Reasoning   []mdReasoning `json:"reasoning_options"`
	Modalities  mdModalities  `json:"modalities"`
	Cost        *Price        `json:"cost"`
	// Experimental's modes are the other ways the vendor serves the model
	// and what each costs: OpenAI's "fast" is service_tier "priority",
	// its "ultrafast" and "flex" those tiers, Anthropic's "fast" speed
	// "fast" (TierPrice)
	Experimental mdExperimental `json:"experimental"`
	// Canonical is the model models.dev says this entry is, as
	// "maker/model": DeepSeek lists V4.1 Flash as deepseek-flash, its
	// canonical deepseek/deepseek-v4.1-flash, the id everyone else serves
	// it under (#1520)
	Canonical string `json:"canonical_model_id"`
	// Provider, on a model its vendor serves another way than the rest,
	// names the SDK that talks to it ("@ai-sdk/openai": the Responses API)
	Provider *mdSDK `json:"provider"`
	Limit    struct {
		Context int `json:"context"`
		Input   int `json:"input"`
		Output  int `json:"output"`
	} `json:"limit"`
}

type mdReasoning struct {
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

type mdModalities struct {
	Input  []string `json:"input"`
	Output []string `json:"output"`
}

type mdExperimental struct {
	Modes map[string]struct {
		Cost     *Price `json:"cost"`
		Provider struct {
			Body struct {
				ServiceTier string `json:"service_tier"`
				Speed       string `json:"speed"`
			} `json:"body"`
		} `json:"provider"`
	} `json:"modes"`
}

type mdSDK struct {
	NPM string `json:"npm"`
}

// reasoningOffProviders are models.dev providers whose APIs have verified
// that their toggled models accept the off effort (#1098).
var reasoningOffProviders = map[string]struct{}{
	"deepseek":              {},
	"kimi-code-plan-cn":     {},
	"kimi-code-plan-global": {},
}

// reasoningOffFamilies are models.dev families a provider serves with the
// off effort although models.dev lists no toggle for them. OpenCode Go's
// deepseek-v4.1-flash is listed with low/high/max only, yet a request with
// reasoning_effort "none" finished with 0 reasoning tokens in OpenCode Go's
// own request log (iwinux on Discord, 12-22); flash-fast is the same model
// (one canonical id) with the toggle listed.
var reasoningOffFamilies = map[string]map[string]bool{
	"opencode-go": {"deepseek-flash": true, "deepseek-flash-fast": true},
}

// efforts are the reasoning levels models.dev says the model takes. A
// toggle adds the off level only for providers whose APIs verified it;
// other providers keep their listed levels because they may reject "none".
func (m mdModel) efforts(providerID string) []string {
	var out []string
	toggle := false
	for _, r := range m.Reasoning {
		switch r.Type {
		case "toggle":
			toggle = true
		case "effort":
			out = r.Values
		}
	}
	_, verified := reasoningOffProviders[providerID]
	if (verified && toggle || reasoningOffFamilies[providerID][m.Family]) && len(out) > 0 && !slices.Contains(out, "none") {
		return append([]string{"none"}, out...)
	}
	return out
}

// levels are the reasoning levels p gives m: its own, else, for one it
// says thinks but lists without levels — a model just added, as OpenAI's
// gpt-6.1-sol was (NextCommit on Discord) — those of the newest of p's
// thinking models of its family released by then (gpt-6-sol's). A family
// whose models all take a thinking switch alone (Xiaomi's mimo) gives
// none, as before (#214).
func (p mdProvider) levels(m mdModel, providerID string) []string {
	if e := m.efforts(providerID); len(e) > 0 || !m.Thinks || m.Family == "" || m.budgeted() {
		return e
	}
	// the kin is kept by its id, date and levels, not as &x: a pointer to
	// the loop's copy put every model of p on the heap, for every model
	// asked (~6 GB in 48 minutes of a user's magpie, #1956)
	var kinID, kinDate string
	var kin []string
	for i := range p.Models.len() {
		if p.Models.familyAt(i) != m.Family {
			continue
		}
		x := p.Models.at(i)
		if !x.Thinks || x.ID == m.ID {
			continue
		}
		if m.ReleaseDate != "" && x.ReleaseDate > m.ReleaseDate {
			continue
		}
		if kin != nil && (x.ReleaseDate < kinDate || x.ReleaseDate == kinDate && x.ID <= kinID) {
			continue
		}
		if e := x.efforts(providerID); len(e) > 0 {
			kinID, kinDate, kin = x.ID, x.ReleaseDate, e
		}
	}
	return kin
}

// window is the tokens a prompt to m may hold: the input limit where
// models.dev gives one (gpt-5's 272K of its 400K), else the whole context.
// A row whose input limit sits above its window (Cloudflare AI Gateway's
// gpt-5 at 272K over 128K) holds the window: the cap never exceeds it.
//
// Either limit under LeastWindow says nothing (Window), so the other one
// answers, or none does.
func (m mdModel) window() int {
	in, ctx := Window(m.Limit.Input), Window(m.Limit.Context)
	if in > 0 {
		if ctx > 0 && ctx < in {
			return ctx
		}
		return in
	}
	return ctx
}

// LeastWindow is the smallest context window a list is taken at its word
// for. Less can't hold an agent's system prompt, let alone a turn, and an
// agent told it compacts at once or won't send at all (H20 on Discord: hy3
// and Cline's free models listed at 512, which Claude Code and Codex took
// as the model's window). The smallest real chat models' windows are
// about 4096 (gpt-3.5-turbo-instruct's 4095, mythomax's 4096): those stand.
const LeastWindow = 2048

// Window is n as a model's context window: n, or 0 — not known, for
// models.dev, a family's window or the agent's default to answer — when n
// is under LeastWindow.
func Window(n int) int {
	if n < LeastWindow {
		return 0
	}
	return n
}

var modelsDevURL = "https://models.dev/api.json" // a var for tests

// loadedCatalog is one load of the catalog: what its files say, what is
// counted of them (count) and what is indexed of those. readCatalog
// builds it whole before anything can reach it and its tables are never
// written after, so reading them takes no lock. An answer is made from one
// of them from start to end: whoever asks load passes what it gave on, so
// no answer is part one catalog's and part another's, or finds a table not
// there yet. The indexes are each made when first asked for, under a lock
// of their own. Letting go of the pointer (Reset, dropIdleLoad) lets go of
// all of it.
type loadedCatalog struct {
	mdev map[string]mdProvider
	// at is where in facts is what is known of a model, by bare id: one a
	// provider or a lab lists, or an entry names (modelFacts)
	at    map[string]int32
	facts []modelFacts
	// t are what the models and the facts have in common
	t *tables
	// wholes are the context windows, prompt and reply together, that
	// models.dev gives beside an input limit below them, by bare id and
	// that input limit: gpt-6.2-sol's 1050000 beside its 922000 (WholeOf)
	wholes map[string]map[int]int
	// labs are the models models.dev lists under their lab alone
	// (models.json), by bare id: none of its providers lists them
	labs map[string]mdModel
	// normal is the spelling, of the bare ids models.dev knows (listed,
	// canonical or a lab's), that a model's SameModel name is looked up
	// by when no spelling matches as given: kimi-k3.1-pro for Volcengine
	// Ark's kimi-k3-1-pro-261024 (xyenon on Discord). Of several
	// spellings, the one the most entries give (kimi-k3.1-pro over
	// Venice's kimi-k3-1-pro); a tie goes to the first in order.
	normal map[string]string
	// media are the prices of the models that make or hear media (media.go)
	media mediaIndex

	priceIndexes      priceIndexes
	makerOwners       makerOwners
	pricedMemo        pricedMemo
	kept              keptIndex
	levelIndexes      levelIndexes
	endpoints         endpoints
	made              madeMemo
	releases          releases
	unprefixedIndexes unprefixedIndexes
}

var (
	// loadedSnap is the catalog in memory, nil for none: read lock-free, so
	// hot readers do not stampede on loadMu (#10997).
	loadedSnap atomic.Pointer[loadedCatalog]
	// loadMu is held while a catalog is read or let go of: a background
	// Sync (fresh.go) resets while a call is pricing its model.
	loadMu sync.Mutex
	// built are Provider's lists of this load, by provider: dsh's wiring
	// asks for them every 30 seconds, and each built every model again.
	// builtMu lets concurrent readers share hits without contending on loadMu.
	// builtGen counts Resets: built survives dropIdleLoad.
	builtMu  sync.RWMutex
	built    map[string][]Model
	builtGen int

	syncCh = make(chan struct{}, 1)
)

// CachePath is where `magpie sync` stores the models.dev catalog.
func CachePath() string { return appdir.Join(appdir.Cache(), "models.json") }

func opencodeCache() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "opencode", "models.json")
}

// Source reports which catalog file is in use ("" when only built-ins are).
func Source() string {
	for _, p := range []string{CachePath(), opencodeCache()} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// load is the catalog in memory, read from its files when there is none.
// Whoever asks reads all of one answer from what it gives (loadedCatalog).
func load() *loadedCatalog {
	if c := loadedSnap.Load(); c != nil {
		loadUsed()
		return c
	}
	loadMu.Lock()
	defer loadMu.Unlock()
	loadUsed()
	if c := loadedSnap.Load(); c != nil {
		return c
	}
	c := readCatalog()
	loadedSnap.Store(c)
	return c
}

// readCatalog reads models.dev's files and what is counted of them, with
// nothing in it when there is no file to read.
func readCatalog() *loadedCatalog {
	held := newShared()
	d := newCatalogReader(held)
	// models.dev's v2 models (v2models.go); the media models' prices are
	// kept apart (media.go), whichever v1 is read, or none
	v2 := readV2(d)
	c := &loadedCatalog{media: mediaOf(v2)}
	// magpie's own, the copy kept of it (last_good.go), OpenCode's, then
	// the one magpie ships with (bundled.go): a file that can't be read or
	// parsed is passed over for the next, never read as no catalog
	for _, read := range []func() map[string]mdProvider{
		func() map[string]mdProvider { return providersAt(d, CachePath()) },
		func() map[string]mdProvider { return providersAt(d, lastgood.Bak(CachePath())) },
		func() map[string]mdProvider { return providersAt(d, opencodeCache()) },
		func() map[string]mdProvider { return providersIn(d, bundledCatalog()) },
	} {
		m := read()
		if len(m) == 0 {
			continue
		}
		// and the embedding and decision models v1 leaves out, which
		// models.dev's v2 lists and prices (v2models.go)
		addV2(m, v2, held)
		c.mdev = m
		c.count(readLabs(d), held)
		break
	}
	c.t = held.models.t
	c.t.clip()
	return c
}

// Reset forgets the loaded catalog so the next call re-reads the cache,
// and tells Forget: what the provider package built of the old one (the
// windows and output limits of its entries) is kept between requests
// for a moment, and would answer for the old catalog meanwhile.
func Reset() {
	loadMu.Lock()
	loadedSnap.Store(nil)
	builtMu.Lock()
	built = nil
	builtGen++
	builtMu.Unlock()
	resets.Add(1)
	loadMu.Unlock()
	if Forget != nil {
		Forget()
	}
}

// resets counts Reset's calls: a catalog read again because it may have
// changed, not one let go of while idle.
var resets atomic.Int64

// Resets is how many times the catalog was forgotten for one that may
// differ (Reset). What was asked of the catalog before may be answered
// otherwise after, though the file's key (CacheKey) is the same: Sync
// writes the file first and resets after.
func Resets() int64 { return resets.Load() }

// Sync downloads the models.dev catalog into CachePath. It serializes with
// itself so a background refresh and a manual one cannot interleave writes.
func Sync(ctx context.Context) error {
	return syncLock(ctx, false)
}

// SyncIfMissing is Sync, but returns nil if a catalog already exists once the
// lock is acquired.
func SyncIfMissing(ctx context.Context) error {
	return syncLock(ctx, true)
}

func syncLock(ctx context.Context, onlyIfMissing bool) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case syncCh <- struct{}{}:
	}
	defer func() { <-syncCh }()
	if onlyIfMissing && Source() != "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsDevURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "magpie")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("models.dev: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	var probe map[string]mdProvider
	if err := json.Unmarshal(b, &probe); err != nil || len(probe) == 0 {
		return fmt.Errorf("models.dev: unexpected payload")
	}
	// written whole through a rename: a reader never sees it half
	// written, and a failed write keeps the last good copy. The same
	// bytes again are only dated now: a Claude account's list asks for a
	// fetch every 45 minutes (Asked), and each one forgot the parsed
	// catalog and rewrote every agent's list for nothing changed.
	keepDropped(probe, b) // before the catalog that has them is gone
	changed, err := keepFetched(CachePath(), b)
	if err != nil {
		return err
	}
	// the lab catalog beside it is best effort: without it the provider
	// catalog answers alone, and one kept before is kept
	labsChanged, _ := syncLabs(ctx)
	// and v2's embedding and decision models likewise (v2models.go)
	v2Changed, _ := syncV2(ctx)
	if changed || labsChanged || v2Changed {
		Reset()
		Touched() // names, reasoning levels and context windows may be others
	}
	return nil
}

// Stale reports whether no catalog exists or the cache is older than a day
// (fresh.go), or magpie's has no lab catalog or v2 embedding and decision
// models beside it yet (labs.go, v2models.go).
func Stale() bool {
	src := Source()
	if src == "" || labsMissing() || v2Missing() {
		return true
	}
	st, err := os.Stat(src)
	return err != nil || time.Since(st.ModTime()) > staleAfter
}

// Deprecated says models.dev marks the model deprecated at the provider:
// OpenCode Go's hungerg-free, which Go answers 410 "Model hungerg-free has
// been deprecated. Use step-5 instead." (plugins#1818). OpenCode's own
// client leaves such a model out of its lists (models-dev.ts, status !==
// "deprecated").
func Deprecated(providerID, modelID string) bool {
	m, ok := load().mdev[providerID].Models.get(modelID)
	return ok && m.Status == "deprecated"
}

// PriceOf is the list price of a models.dev provider's model, if known.
func PriceOf(providerID, modelID string) (Price, bool) {
	if p, ok := load().mdev[providerID]; ok {
		if m, ok := p.Models.get(modelID); ok && m.Cost != nil {
			return *m.Cost, true
		}
	}
	return Price{}, false
}

// TierPrice is what a model's maker bills it at a service tier, as
// models.dev lists it under the model's modes, when std is the model's
// standard price there: a price a user, a relay or another vendor set is
// theirs, and isn't moved. The tier is OpenAI's service_tier word
// ("priority", Fast's; "ultrafast"; "flex") or "fast", Claude's speed
// (bodyTier). OpenAI's pricing page has gpt-6.1-sol's Fast (Priority
// processing until 2026-07-30) at $4/$20/$0.20 cached, twice its standard,
// and Ultrafast at six times; Anthropic's has Claude Opus 5.5's fast mode
// at $8/$40, twice too, "across the full context window". A mode lists no
// long-context price or 1-hour cache write, so std's are scaled by the
// mode's own ratio to std, part by part.
//
// A tier OpenAI prices as a multiple of the standard rate that changes on
// a date (tierTimes: GPT-6.2's Ultrafast, which models.dev lists with no
// cost) is std times the multiple in force at at, the call's own time.
func TierPrice(std Price, model, tier string, at time.Time) (Price, bool) {
	tier = strings.ToLower(strings.TrimSpace(tier))
	if tier == "" || tier == "default" || tier == "auto" {
		return Price{}, false
	}
	all := load().mdev
	for _, maker := range []string{"openai", "anthropic"} {
		m, ok := all[maker].Models.get(model)
		if !ok || m.Cost == nil || !m.Cost.Same(std) {
			continue
		}
		if maker == "openai" {
			if x, _ := TierTimes(model, tier, at); x > 0 {
				return std.Times(x), true
			}
		}
		for _, mode := range m.Experimental.Modes {
			c, body := mode.Cost, mode.Provider.Body
			if c == nil || !(strings.EqualFold(body.ServiceTier, tier) || tier == "fast" && body.Speed == "fast") {
				continue
			}
			ratio := func(mode, base float64) float64 {
				if base <= 0 {
					return 1
				}
				return mode / base
			}
			at := Price{Input: c.Input, Output: c.Output, CacheRead: c.CacheRead, CacheWrite: c.CacheWrite, CacheWrite1h: c.CacheWrite1h, Peak: std.Peak}
			if at.CacheWrite1h == 0 {
				at.CacheWrite1h = std.CacheWrite1h * ratio(c.CacheWrite, std.CacheWrite)
			}
			for _, t := range std.Tiers {
				at.Tiers = append(at.Tiers, Tier{Above: t.Above, Input: t.Input * ratio(c.Input, std.Input), Output: t.Output * ratio(c.Output, std.Output),
					CacheRead: t.CacheRead * ratio(c.CacheRead, std.CacheRead), CacheWrite: t.CacheWrite * ratio(c.CacheWrite, std.CacheWrite),
					CacheWrite1h: t.CacheWrite1h * ratio(c.CacheWrite, std.CacheWrite)})
			}
			return at, true
		}
	}
	return Price{}, false
}

// tierTimes are the service tiers OpenAI's pricing page prices as a
// multiple of a model's standard rate, from a date on: "Ultrafast costs 3
// times the Standard rate through February 28, 2027" and "6 times the
// Standard rate starting March 1, 2027 (Pacific time)", for GPT-6.2 Astra
// and GPT-6.2 Sol (mu33410 on X). models.dev lists their Ultrafast mode
// with no cost, so it was billed at the standard rate, below Fast's.
var tierTimes = func() map[[2]string][]tierRate {
	pt, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		pt = time.FixedZone("PST", -8*3600) // March 1st is before DST
	}
	ultra := []tierRate{{Times: 3}, {From: time.Date(2027, 3, 1, 0, 0, 0, 0, pt), Times: 6}}
	return map[[2]string][]tierRate{{"gpt-6.2-astra", "ultrafast"}: ultra, {"gpt-6.2-sol", "ultrafast"}: ultra}
}()

// datedTiers are the tiers tierTimes has a rate for, as TierTimes
// spells them.
var datedTiers = func() map[string]bool {
	m := map[string]bool{}
	for k := range tierTimes {
		m[k[1]] = true
	}
	return m
}()

// TierDated says whether any model's rate in tier is in tierTimes: when
// it isn't, TierTimes is (0, -1) for every model and time, so a price
// cache's key for the tier needs no date.
func TierDated(tier string) bool {
	return datedTiers[strings.ToLower(strings.TrimSpace(tier))]
}

type tierRate struct {
	From  time.Time // zero: from the start
	Times float64
}

// TierTimes is the multiple of model's standard rate OpenAI bills tier at
// a call made at at (tierTimes), and which of its rates that is, for a
// cache to tell calls on either side of a change apart; 0 when the tier
// isn't priced that way. A zero at is now.
func TierTimes(model, tier string, at time.Time) (float64, int) {
	t := strings.ToLower(strings.TrimSpace(tier))
	if !datedTiers[t] { // no model's rate in it: skip bareID's lowercasing, asked per logged call
		return 0, -1
	}
	rates := tierTimes[[2]string{bareID(model), t}]
	if at.IsZero() {
		at = time.Now()
	}
	x, n := 0.0, -1
	for i, r := range rates {
		if !at.Before(r.From) {
			x, n = r.Times, i
		}
	}
	return x, n
}

// TierEra is a time at which TierTimes gives era of model's rates in tier,
// for a cache that kept which one a call was billed at to ask for it again;
// false when there is no such rate.
func TierEra(model, tier string, era int) (time.Time, bool) {
	rates := tierTimes[[2]string{bareID(model), strings.ToLower(strings.TrimSpace(tier))}]
	if era < 0 || era >= len(rates) {
		return time.Time{}, false
	}
	if at := rates[era].From; !at.IsZero() {
		return at, true
	}
	if era+1 < len(rates) {
		return rates[era+1].From.Add(-time.Second), true
	}
	return time.Now(), true
}

// planTierTimes are the multiples of a model's Standard rate that a ChatGPT
// plan's included usage (Codex's windows) is drawn down at in a service
// tier, from the "Included usage" column of OpenAI's Codex pricing page
// (learn.chatgpt.com/docs/pricing, Speed multipliers). They are not the
// API's or credits' rates: Fast on GPT-6.1 and GPT-6 is 2x in credits but
// 2.5x of the plan, and Ultrafast on GPT-6.2 is 3x in credits through
// 2027-02-28 but 6x of the plan throughout (mu33410 on X: a week of
// GPT-6.2 Ultrafast read as half the allowance of a week without it).
var planTierTimes = map[[2]string]float64{
	{"gpt-6.2-astra", "priority"}: 2, {"gpt-6.2-sol", "priority"}: 2,
	{"gpt-6.1-sol", "priority"}: 2.5, {"gpt-6.1-terra", "priority"}: 2.5,
	{"gpt-6-astra", "priority"}: 2.5, {"gpt-6-sol", "priority"}: 2.5, {"gpt-6-luna", "priority"}: 2.5,
	{"gpt-6.2-astra", "ultrafast"}: 6, {"gpt-6.2-sol", "ultrafast"}: 6,
	{"gpt-6-astra", "ultrafast"}: 8, {"gpt-6.1-sol", "ultrafast"}: 8,
}

// PlanTierTimes is the multiple of model's Standard rate a ChatGPT plan's
// included usage is drawn down at in tier ("priority" for Fast,
// "ultrafast"), and whether OpenAI says one (planTierTimes).
func PlanTierTimes(model, tier string) (float64, bool) {
	tier = strings.ToLower(strings.TrimSpace(tier))
	if tier == "fast" {
		tier = "priority" // Codex's own word for it
	}
	x, ok := planTierTimes[[2]string{bareID(model), tier}]
	return x, ok
}

// PricedBy is the list price the first of providers (models.dev ids)
// pricing a model of this id gives it: by its own key first, then by its
// id without a path or case ("openai/GPT-6-Sol" is gpt-6-sol), a Bedrock
// profile's geography, a "(variant)" or a ":tag"; then with a dot taken
// for a dash, then as the model an entry names as its canonical_model_id
// (DeepSeek's deepseek-flash is deepseek-v4.1-flash).
func PricedBy(providers []string, id string) (Price, bool) {
	// not through pricedBy: a model list asks for every row's price, and
	// one more call copied each one again
	c := load()
	return c.pricedMemo.once('p', providers, id, func() (Price, bool) { return c.findPrice(providers, id) })
}

// pricedBy is PricedBy in this catalog.
func (c *loadedCatalog) pricedBy(providers []string, id string) (Price, bool) {
	return c.pricedMemo.once('p', providers, id, func() (Price, bool) { return c.findPrice(providers, id) })
}

func (c *loadedCatalog) findPrice(providers []string, id string) (Price, bool) {
	all := c.mdev
	for _, pid := range providers {
		if m, ok := all[pid].Models.get(id); ok && m.Cost != nil {
			return *m.Cost, true
		}
	}
	b := bareID(id)
	if r, ok := unprofiled(b); ok {
		b = r
	}
	for _, want := range []string{b, cutAt(b, '('), cutAt(b, ':')} {
		for _, pid := range providers {
			if key, ok := c.priceIndexOf(pid).bare[want]; ok {
				return *all[pid].Models.one(key).Cost, true
			}
		}
	}
	// and last with a dot and a dash taken for the same: Copilot and the
	// relays spell Anthropic's models claude-opus-4.6, Anthropic's own entry
	// claude-opus-4-6. Only where nothing above priced it, so a vendor that
	// lists the id as given, at a price of its own, is still the one asked.
	want := dashed(b)
	for _, pid := range providers {
		if key, ok := c.priceIndexOf(pid).dashed[want]; ok {
			return *all[pid].Models.one(key).Cost, true
		}
	}
	// and by what models.dev says an entry is (canonical_model_id): DeepSeek
	// sells V4.1 Flash as deepseek-flash, whose canonical is
	// deepseek/deepseek-v4.1-flash, the id WorkBuddy and the relays serve it
	// under, and lists no deepseek-v4.1-flash of its own (#1520). Only where
	// nothing above priced it, so an id a vendor lists keeps its own price.
	if pr, ok := c.canonicallyPriced(providers, b); ok {
		return pr, true
	}
	// and a relay's rename of a model none of them lists as given
	// (claude-deepseek-v4.1-flash[1M] is deepseek-v4.1-flash, #1383)
	if r, _, ok := c.renamed(b); ok {
		return c.pricedBy(providers, r)
	}
	// A dotted version can be known only after the window mark comes off,
	// too. A listed window variant still stands as its own model.
	if r, _ := unmarked(b); r != b && !c.knownModel(b) {
		return c.pricedBy(providers, r)
	}
	return Price{}, false
}

// priceIndex is what PricedBy looks a model up by in one models.dev
// provider, built once a load rather than from every model of the
// provider at each look-up: a model no catalog prices went through every
// model of every vendor asked, lower-cased, five times over, and a model
// list priced row by row (/v1/models' pricing) spent 30ms on it for 250
// models.
type priceIndex struct {
	// bare and dashed are the first key, in key order, of the priced
	// entries with that bare id, and with that bare id's dots as dashes
	bare, dashed map[string]string
	// canon and canonDashed are the price the vendor's own entries under a
	// canonical id (bare, and dashed) give, nil where they disagree
	canon, canonDashed map[string]*Price
	// canonSnap is canonDashed with the canonical's snapshot date taken
	// off (deepseek-v4.1-flash-1017 is deepseek-v4.1-flash)
	canonSnap map[string]*Price
}

// priceIndexes are the priceIndex made so far, by provider.
type priceIndexes struct {
	sync.Mutex
	by map[string]*priceIndex
}

// priceIndexOf is pid's priceIndex.
func (c *loadedCatalog) priceIndexOf(pid string) *priceIndex {
	c.priceIndexes.Lock()
	defer c.priceIndexes.Unlock()
	if x, ok := c.priceIndexes.by[pid]; ok {
		return x
	}
	x := &priceIndex{bare: map[string]string{}, dashed: map[string]string{}, canon: map[string]*Price{}, canonDashed: map[string]*Price{}, canonSnap: map[string]*Price{}}
	first := func(by map[string]string, k, key string) {
		if was, ok := by[k]; !ok || key < was {
			by[k] = key
		}
	}
	seen := map[*map[string]*Price]map[string]bool{&x.canon: {}, &x.canonDashed: {}, &x.canonSnap: {}}
	agree := func(by *map[string]*Price, k string, p *Price) {
		if !seen[by][k] {
			seen[by][k] = true
			(*by)[k] = p
		} else if was := (*by)[k]; was != nil && !was.Same(*p) {
			(*by)[k] = nil
		}
	}
	for key, m := range c.mdev[pid].Models.all() {
		if m.Cost == nil {
			continue
		}
		b := bareID(key)
		first(x.bare, b, key)
		first(x.dashed, dashed(b), key)
		maker, _, ok := strings.Cut(m.Canonical, "/")
		if !ok || !strings.EqualFold(maker, pid) || m.Cost.Same(Price{}) {
			continue
		}
		canon := bareID(m.Canonical)
		agree(&x.canon, canon, m.Cost)
		agree(&x.canonDashed, dashed(canon), m.Cost)
		if sn := snapshotOf(dashed(canon)); sn != dashed(canon) {
			agree(&x.canonSnap, sn, m.Cost)
		}
	}
	if c.priceIndexes.by == nil {
		c.priceIndexes.by = map[string]*priceIndex{}
	}
	c.priceIndexes.by[pid] = x
	return x
}

// canonicallyPriced is the list price the first of providers gives the
// model whose canonical_model_id is b (a bare id), by that id, then with a
// dot and a dash taken for the same. Only a vendor's own model counts — an
// entry whose canonical names the provider listing it as its maker
// (deepseek's deepseek-flash, deepseek/deepseek-v4.1-flash) — and only at
// a price: a reseller's entry under a canonical is often a variant of the
// model, sold at a price of its own (OpenCode's mimo-v2.6-flash-free at $0,
// Baseten's -Fast at twice the price), and a model a relay doesn't list by
// its id is priced at its maker's, as it was. A vendor listing several
// entries under one canonical at different prices names none of them:
// which one was called isn't known.
func (c *loadedCatalog) canonicallyPriced(providers []string, b string) (Price, bool) {
	for _, by := range []func(*priceIndex) (*Price, bool){
		func(x *priceIndex) (*Price, bool) { p, ok := x.canon[b]; return p, ok },
		func(x *priceIndex) (*Price, bool) { p, ok := x.canonDashed[dashed(b)]; return p, ok },
		// and as the snapshot it is: models.dev says DeepSeek's deepseek-flash
		// is deepseek/deepseek-v4.1-flash-1017, and the relays serve it as
		// deepseek-v4.1-flash (Open Design's, Winnie7572 on X)
		func(x *priceIndex) (*Price, bool) { p, ok := x.canonSnap[dashed(b)]; return p, ok },
	} {
		for _, pid := range providers {
			if p, ok := by(c.priceIndexOf(pid)); ok && p != nil {
				return *p, true
			}
		}
	}
	return Price{}, false
}

// madeBy is who a model is, by models.dev's canonical_model_id: the labs
// that make it, and the providers that list it as their own (ownAPI).
type madeBy struct{ makers, owners []string }

// makerOwners are, by bare id and by that id with its dots as dashes, the
// makers of the models models.dev's providers list and those of the
// providers that are a maker's own API: an entry
// whose canonical_model_id names the provider listing it, or one it is an
// API of, as its maker (deepseek's deepseek-flash, deepseek/deepseek-v4.1-flash-1017;
// meta's muse-spark-1.2; stepfun-ai's step-5-preview), under the entry's
// id and its canonical's. An entry at $0 counts for neither: a maker's
// free tier (nvidia's) is not what the model costs.
type makerOwners struct {
	once sync.Once
	by   map[string]*madeBy
}

// ownAPI is whether the models.dev provider pid is maker's own API: its
// id, or its id and a region or edition (stepfun-ai is StepFun's global
// API, alibaba-cn Alibaba's in China). A plan's catalog ("-plan") is not:
// it lists what a membership charges, not the model's price.
func ownAPI(pid, maker string) bool {
	pid, maker = strings.ToLower(pid), strings.ToLower(maker)
	return (pid == maker || strings.HasPrefix(pid, maker+"-")) && !strings.Contains(pid, "-plan")
}

// madeByOf is who the bare id b is made and listed as their own by, nil
// when no provider lists it as its own.
func (c *loadedCatalog) madeByOf(b string) *madeBy {
	c.makerOwners.once.Do(func() {
		by := map[string]*madeBy{}
		add := func(k, maker, pid string) {
			for _, k := range []string{k, dashed(k)} {
				x := by[k]
				if x == nil {
					x = &madeBy{}
					by[k] = x
				}
				if !slices.Contains(x.makers, maker) {
					x.makers = append(x.makers, maker)
				}
				if !slices.Contains(x.owners, pid) {
					x.owners = append(x.owners, pid)
				}
			}
		}
		for pid, p := range c.mdev {
			for key, m := range p.Models.all() {
				maker, _, ok := strings.Cut(m.Canonical, "/")
				if !ok || !ownAPI(pid, maker) || m.Cost == nil || m.Cost.Same(Price{}) {
					continue
				}
				maker = strings.ToLower(maker)
				add(bareID(key), maker, pid)
				add(bareID(m.Canonical), maker, pid)
			}
		}
		for _, x := range by {
			slices.Sort(x.makers)
			slices.Sort(x.owners)
		}
		c.makerOwners.by = by
	})
	if x := c.makerOwners.by[b]; x != nil {
		return x
	}
	return c.makerOwners.by[dashed(b)]
}

// MakerPriced is the list price the model's own maker gives it: priced by
// PricedBy at one provider alone, the first of prefer that is an API of
// the model's maker (ownAPI), else the first by id of the providers that
// list it as their own (madeByOf). A model a lab sells itself is costed at
// the lab's price rather than a reseller's that a maker catalog asked
// before it lists: Mistral sells DeepSeek's deepseek-v4.1-flash-1017 at
// $0.30/$1.20, DeepSeek's own price is $0.15/$0.60 (bestony on Discord: a
// Command Code call costed at the model's official price), and Meta's
// muse-spark-1.2 and Sakana's fugu-ultra, which no maker preset lists, are
// priced too. An id its maker sold and lists no more is at what the maker
// last charged for it (MakerLastPriced). False when no provider is known to
// have listed it as its own, or none of those prices it.
func MakerPriced(prefer []string, id string) (Price, bool) {
	c := load()
	if pr, ok := c.makerPricedNow(prefer, id); ok {
		return pr, true
	}
	return c.makerLastPriced(prefer, id)
}

// MakerPricedNow is MakerPriced for a model its maker lists now.
func MakerPricedNow(prefer []string, id string) (Price, bool) {
	return load().makerPricedNow(prefer, id)
}

func (c *loadedCatalog) makerPricedNow(prefer []string, id string) (Price, bool) {
	return c.pricedMemo.once('m', prefer, id, func() (Price, bool) { return c.makerPriced(prefer, id, false) })
}

// MakerLastPriced is MakerPriced for one it lists no more, at what it last
// charged for that very id (maker_kept.go). A caller that knows who serves
// the model asks what that one lists it at first.
func MakerLastPriced(prefer []string, id string) (Price, bool) {
	return load().makerLastPriced(prefer, id)
}

func (c *loadedCatalog) makerLastPriced(prefer []string, id string) (Price, bool) {
	return c.pricedMemo.once('k', prefer, id, func() (Price, bool) { return c.makerPriced(prefer, id, true) })
}

// makerPriced is MakerPricedNow, or MakerLastPriced with last.
func (c *loadedCatalog) makerPriced(prefer []string, id string, last bool) (Price, bool) {
	b := bareID(id)
	if r, ok := unprofiled(b); ok {
		b = r
	}
	if x := c.madeByOf(b); x != nil && !last {
		var asked []string
		for _, pid := range prefer {
			if slices.ContainsFunc(x.makers, func(mk string) bool { return ownAPI(pid, mk) }) {
				asked = append(asked, pid)
			}
		}
		for _, pid := range append(asked, x.owners...) {
			if pr, ok := c.pricedBy([]string{pid}, id); ok {
				return pr, true
			}
		}
	}
	// one its maker sold is itself, not a rename of another
	if pr, now, ok := c.keptPriced(prefer, bareID(id)); ok {
		return pr, now != last
	}
	// a relay's rename and a window mark are read as PricedBy reads them
	if r, _, ok := c.renamed(b); ok {
		return c.makerPriced(prefer, r, last)
	}
	if r, _ := unmarked(b); r != b && !c.knownModel(b) {
		return c.makerPriced(prefer, r, last)
	}
	return Price{}, false
}

// mmddSnapshot is the date a vendor ends a snapshot's id with: -0813,
// -1017 (month and day), -20261017 or -2026-10-17.
var mmddSnapshot = lazyre.New(`-(?:(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])|20[0-9]{2}(?:-?)(?:0[1-9]|1[0-2])(?:-?)(?:0[1-9]|[12][0-9]|3[01]))$`)

// snapshotOf is an id without the date of its snapshot, as the model it is
// a snapshot of: deepseek-v4.1-flash-1017 is deepseek-v4.1-flash.
func snapshotOf(id string) string { return mmddSnapshot.ReplaceAllString(id, "") }

// dashed is an id with its dots as dashes: the spelling two ids are compared
// in when one vendor writes a model's version 4.6 and another 4-6.
func dashed(id string) string { return strings.ReplaceAll(id, ".", "-") }

// APIOf is the API a models.dev provider's model is served on, when the
// catalog says it's one of its own: "responses", "anthropic" or "gemini"
// for a model OpenCode serves through OpenAI's, Anthropic's or Google's
// SDK (Gemini's generateContent: Zen's Gemini models, Go's Gemini 4 Argon
// Contributor, #2168), not the OpenAI-compatible one the rest of its
// models go through.
func APIOf(providerID, modelID string) string {
	if p, ok := load().mdev[providerID]; ok {
		if m, ok := p.Models.get(modelID); ok && m.Provider != nil {
			switch m.Provider.NPM {
			case "@ai-sdk/openai":
				return "responses"
			case "@ai-sdk/anthropic":
				return "anthropic"
			case "@ai-sdk/google":
				return "gemini"
			}
		}
	}
	return ""
}

// Provider returns the text models of one models.dev provider, newest first.
// The list comes from the synced models.dev catalog; nothing is compiled in.
// A vendor's own /models answer, once fetched, is layered over it by the
// provider package (see provider.Provider.Available).
func Provider(id string) []Model {
	return slices.Clone(ProviderShared(id))
}

// ProviderShared is Provider without the copy, for a caller that only
// reads it: every provider's model list is built from it on each look at
// the catalog, and the copies were a third of what building them took.
func ProviderShared(id string) []Model {
	builtMu.RLock()
	out, ok := built[id]
	at := builtGen
	builtMu.RUnlock()
	if ok {
		return out
	}
	out = slices.Clip(provider(load().mdev, id))
	builtMu.Lock()
	if at == builtGen {
		if built == nil {
			built = map[string][]Model{}
		}
		built[id] = out
	}
	builtMu.Unlock()
	return out
}

// ProviderPassing is ProviderShared for a caller going through every
// provider's list once: one that nobody asked for by itself is made and
// let go, not kept. Those of the providers the user has none of were 9 MB.
func ProviderPassing(id string) []Model {
	builtMu.RLock()
	out, ok := built[id]
	builtMu.RUnlock()
	if ok {
		return out
	}
	return provider(load().mdev, id)
}

func provider(all map[string]mdProvider, id string) []Model {
	p, ok := all[id]
	if !ok {
		return nil
	}
	var out []Model
	for _, m := range p.Models.all() {
		if !textModel(m) {
			continue
		}
		mm := Model{ID: m.ID, Name: m.Name, Provider: id, Released: m.ReleaseDate, Price: m.Cost, Temperature: m.Temperature,
			Images: slices.Contains(m.Modalities.Input, "image"), ImageInput: imageInput(m.Modalities.Input), Context: m.window(), Output: m.Limit.Output,
			InputModalities: m.Modalities.Input, OutputModalities: m.Modalities.Output}
		mm.Efforts = p.levels(m, id)
		mm.Reasoning = m.Thinks || len(mm.Efforts) > 0
		mistralSeesImages(&mm)
		out = append(out, mm)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Released != out[j].Released {
			return out[i].Released > out[j].Released
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// mistralSeesImages is Mistral's own word over models.dev's for its
// DeepSeek V4.1 Flash (deepseek-v4-1-flash-1017): models.dev lists it
// text-only, Mistral's models page says "text and image inputs" (regain4125
// on X: images off by default). Only that model on Mistral's own entry;
// the same model at another vendor keeps that vendor's row.
func mistralSeesImages(m *Model) {
	if m.Provider != "mistral" || !strings.HasPrefix(m.ID, "deepseek-v4-1-flash") {
		return
	}
	yes := true
	m.Images, m.ImageInput = true, &yes
	if m.InputModalities != nil && !slices.Contains(m.InputModalities, "image") {
		m.InputModalities = append(slices.Clone(m.InputModalities), "image")
	}
}

// ProviderName is a models.dev provider's display name ("GitHub Copilot"
// for "github-copilot"), or "" when the catalog doesn't know it.
func ProviderName(id string) string {
	return load().mdev[id].Name
}

// Thinks reports whether models.dev says a model of this id reasons, as
// most of the providers it lists serving it do, whether or not they give
// it levels; for a vendor it doesn't list, serving a model it knows from
// others.
func Thinks(id string) bool {
	c := load()
	v, _ := lookup(c, id, c.thinks)
	return v
}

// NameOf is the name models.dev gives a model of this id, as most of the
// providers it lists serving it do, matched as SeesImages matches it:
// without a vendor's prefix, in any case. "" when no provider names it
// other than by its id. Never a release the id doesn't say (overdated):
// one spelling's name is read for another's.
func NameOf(id string) string {
	return load().nameOf(id)
}

// nameOf is NameOf in this catalog.
func (c *loadedCatalog) nameOf(id string) string {
	n := c.givenName(id)
	if cut, ok := overdated(id, n); ok {
		return cut
	}
	return n
}

// givenName is the name the catalog's entries give id, whatever release
// it says.
func (c *loadedCatalog) givenName(id string) string {
	b := bareID(id)
	if n, ok := found(b, c.names); ok {
		return n
	}
	if s, ok := c.normalFor(b); ok && !snapshotted(b) && SameModel(s) == SameModel(b) {
		// another spelling of a model it names: Claude Code's
		// claude-mythos-5-2 is the claude-mythos-5.2 a router lists.
		// A snapshot's dated id (Ark's kimi-k3-1-pro-261024, or
		// OpenAI's gpt-6.1-sol-2026-09-29, which normalFor reads
		// without its date) is not the model's name: it keeps its id
		if n, ok := found(s, c.names); ok {
			return n
		}
	}
	r, w, ok := c.renamedBy(b, false)
	if !ok {
		return ""
	}
	n, _ := found(r, c.names)
	if n != "" && w > 0 {
		// two of a relay's models apart by their window alone read apart:
		// "DeepSeek V4.1 Flash [1M]", the mark as the id writes it
		n += " " + id[strings.LastIndexByte(id, '['):]
	}
	return n
}

// Spelling is the spelling models.dev gives a model most, of every bare
// id it knows that is the same model (SameModel): glm-5.3-flash for
// glm-5-3-flash, GLM-5.3-Flash or Ark's glm-5-3-flash-260828, as most of
// its providers spell it (the normal index normalFor reads). Lowercase,
// without a vendor's prefix; "" when it knows the model by no spelling.
func Spelling(id string) string {
	return load().normal[SameModel(id)]
}

// Named gives a model the list names by its id alone the name models.dev
// knows it by (NameOf), so one model reads the same under every provider:
// a GLM Coding Plan's glm-5-turbo, which Zhipu's catalog doesn't list, is
// GLM-5-Turbo as ZCode's is; one models.dev doesn't name has the name its
// maker's way of naming gives it (NameFor). A name the list gives that is
// the maker's written another way (respelled) is the maker's: Codex's
// "GPT-6.2-Sol" is GPT-6.2 Sol. Its id, and where requests go, stay as
// they are. A supplemented name shared by different ids falls back to the
// list's own, or the id.
// Already named models in reserved count toward collisions but stay as given.
func Named(ms []Model, reserved ...Model) []Model {
	return NamedOwned(slices.Clone(ms), reserved...)
}

// NamedOwned is Named for a list the caller owns, named where it lies: a
// provider's list fresh from Decorate was copied again whole for its
// names, 1.2 GB of what a live magpie allocated in two hours.
func NamedOwned(ms []Model, reserved ...Model) []Model {
	out := ms
	if len(ms) == 0 {
		return out
	}
	cat := load()
	fallback := make([]string, len(ms))
	for i, m := range ms {
		if m.Name == "" || m.Name == m.ID || idLike(m.Name) {
			// a name that is an id, this one's or another spelling's
			// (Volcengine's deepseek-v4-1-flash for its
			// deepseek-v4-1-flash-260910, a host's
			// deepseek/deepseek-v4.1-flash), is no name: the model's
			// own, or the list's where none is known
			fallback[i] = cat.nameFor(m.ID)
		} else if n := cat.nameOf(m.ID); n != "" && respelled(m.Name, n) {
			// the maker's name, as a list writes it its own way:
			// Codex's "GPT-6.2-Sol" is GPT-6.2 Sol, Kimi's "K3" Kimi K3
			fallback[i] = n
		} else if c, ok := overdated(m.ID, m.Name); ok {
			// a name that says a release its id doesn't (OpenCode
			// Go's "DeepSeek V4.1 Flash 1214" for deepseek-v4.1-flash,
			// which goes stale when the alias moves on) is the
			// model's, or the list's without that release
			if n := cat.nameFor(m.ID); n != "" {
				c = n
			}
			fallback[i] = c
		}
	}
	fillNames(cat, out, fallback, true, reserved...)
	return out
}

// fillNames applies catalog names without giving different models the
// same name. The ids are reserved too, so falling back to one cannot
// collide with another model's supplemented name. Ids of one model,
// spelt apart (sameModelKey: deepseek-v4.1-flash and
// deepseek/deepseek-v4.1-flash, glm-5-turbo and GLM-5-Turbo), share its
// name: they are one model. Where different models would share one, the
// model a name is the list's own for or an id of keeps it; where none
// is, the one it is most the name of (nameClaim: an alias over its dated
// snapshot, the catalog's spelling over another), when one is; the
// others keep the list's name, or their id (shangyuan0818 on Discord: a
// relay listing both deepseek-v4.1-flash and
// deepseek/deepseek-v4.1-flash, or claude-haiku-4-5 and its
// claude-haiku-4-5-20251001, showed every one of them by its id). A name
// the list itself gives different models is no more theirs than one the
// catalog would: each falls to the maker's name, where no other model
// has it, or its id. A name that hides a date or release of its id
// (unhidden) gives way first. Those two only where judged: Decorate's
// names are an Azure deployment's as the user named it, or go on to
// NamedOwned. The caller owns ms. cat is nil where not judged: a catalog is
// then loaded only for a name two models share, so a list with none keeps
// no idle one awake (dropIdleLoad).
func fillNames(cat *loadedCatalog, ms []Model, fallback []string, judged bool, reserved ...Model) {
	// each model claims its id and its name: sized for them at once, not
	// grown by doubling on every list
	owners := make(map[string]string, 2*(len(ms)+len(reserved)))
	var collisions map[string]bool
	claim := func(name, id string) {
		if name == "" {
			return
		}
		if owner, ok := owners[name]; ok && owner != id && sameModelKey(owner) != sameModelKey(id) {
			if collisions == nil {
				collisions = map[string]bool{}
			}
			collisions[name] = true
		}
		owners[name] = id
	}
	for _, m := range reserved {
		claim(m.ID, m.ID)
		claim(m.Name, m.ID)
	}
	// a list's own name that hides a date or release of the model's id
	// (unhidden) gives way to the maker's name that says it, or the id;
	// a catalog's name is that catalog's for the id, and stands
	var hid []bool
	for i, m := range ms {
		claim(m.ID, m.ID)
		name := m.Name
		if fallback[i] != "" {
			name = fallback[i]
		}
		if judged && fallback[i] == "" {
			if n, ok := unhidden(cat, m.ID, name); ok {
				if hid == nil {
					hid = make([]bool, len(ms))
				}
				hid[i], fallback[i], name = true, n, n
			}
		}
		claim(name, m.ID)
	}
	var keeps map[string]string
	if collisions != nil {
		if cat == nil {
			cat = load()
		}
		keeps = keepers(cat, ms, fallback, reserved, collisions, judged)
	}
	if judged && collisions != nil {
		unshared(cat, ms, fallback, owners, collisions, keeps)
	}
	for i, name := range fallback {
		if name == "" {
			continue
		}
		if collisions[name] && keeps[name] != sameModelKey(ms[i].ID) {
			// the list's own name, or the id for one it didn't name, or
			// named by an id (Volcengine's deepseek-v4-1-flash for its
			// deepseek-v4-1-flash-261017), which would read as that one,
			// or one that hides the id's date or says one it doesn't
			name = ms[i].Name
			if name == "" || idLike(name) || hid != nil && hid[i] {
				name = ms[i].ID
			} else if _, ok := overdated(ms[i].ID, name); ok {
				// nor one that says a release the id doesn't
				name = ms[i].ID
			}
		}
		ms[i].Name = name
	}
}

// keepers is, for each name different models would share, the
// sameModelKey of the model that keeps it, "" for none: the one models
// whose own name or id it is are of (fixed), when they are one model;
// else the one nameClaim puts first alone.
func keepers(cat *loadedCatalog, ms []Model, fallback []string, reserved []Model, collisions map[string]bool, judged bool) map[string]string {
	type claims struct {
		fixed, best string
		fixedApart  bool
		top, at     int      // the best claim's rank, and how many models have it
		ids         []string // the ids that fixed it
	}
	by := map[string]*claims{}
	of := func(name string) *claims {
		c := by[name]
		if c == nil {
			c = &claims{top: -1}
			by[name] = c
		}
		return c
	}
	fixed := func(name, id string) {
		if !collisions[name] {
			return
		}
		c, k := of(name), sameModelKey(id)
		if c.fixed != "" && c.fixed != k {
			c.fixedApart = true
		}
		c.fixed = k
		c.ids = append(c.ids, id)
	}
	for _, m := range reserved {
		fixed(m.ID, m.ID)
		fixed(m.Name, m.ID)
	}
	var cut []int
	for i, m := range ms {
		fixed(m.ID, m.ID)
		if fallback[i] == "" {
			fixed(m.Name, m.ID)
		} else if c, ok := overdated(m.ID, m.Name); ok && judged && nameKey(c) == nameKey(fallback[i]) {
			cut = append(cut, i)
		}
	}
	// the list's own name without a release the id doesn't say is
	// still the list's (OpenCode Go's "DeepSeek V4.1 Flash 1214" for
	// deepseek-v4.1-flash, beside DeepSeek's unnamed deepseek-flash),
	// where no model has it as written
	written := map[string]bool{}
	for name, c := range by {
		written[name] = c.fixed != ""
	}
	for _, i := range cut {
		if !written[fallback[i]] {
			fixed(fallback[i], ms[i].ID)
		}
	}
	seen := map[string]map[string]bool{}
	for i, m := range ms {
		name := fallback[i]
		if !collisions[name] {
			continue
		}
		k := sameModelKey(m.ID)
		if seen[name][k] {
			continue // one model, however many spellings
		}
		if seen[name] == nil {
			seen[name] = map[string]bool{}
		}
		seen[name][k] = true
		c, r := of(name), nameClaim(cat, m.ID)
		switch {
		case r > c.top:
			c.best, c.top, c.at = k, r, 1
		case r == c.top:
			c.at++
		}
	}
	out := make(map[string]string, len(by))
	for name, c := range by {
		switch {
		case c.fixedApart:
			// named alike by a list: the model it is the maker's name
			// for, when one is (a relay's DeepSeek V4.1 Flash for both
			// deepseek-v4.1-flash and its -fast)
			if !judged {
				break
			}
			if k := makersOwn(cat, name, c.ids); k != "" {
				out[name] = k
			}
		case c.fixed != "":
			out[name] = c.fixed
		case c.at == 1:
			out[name] = c.best
		}
	}
	return out
}

// unshared names each model that gives way on a name its list gave
// different models too (a relay naming deepseek-v4.1-flash and its
// -value both DeepSeek V4.1 Flash; #1119's two rows of one name): by its
// maker's name where that is no other model's and no other one giving
// way would take it too, else by its id. Which takes what doesn't hang
// on the list's order.
func unshared(cat *loadedCatalog, ms []Model, fallback []string, owners map[string]string, collisions map[string]bool, keeps map[string]string) {
	var lost map[int]string
	takers := map[string]map[string]bool{}
	for i, m := range ms {
		if fallback[i] != "" || !collisions[m.Name] || keeps[m.Name] == sameModelKey(m.ID) {
			continue
		}
		if lost == nil {
			lost = map[int]string{}
		}
		n := cat.nameFor(m.ID)
		lost[i] = n
		if n != "" {
			if takers[n] == nil {
				takers[n] = map[string]bool{}
			}
			takers[n][sameModelKey(m.ID)] = true
		}
	}
	for i, n := range lost {
		k := sameModelKey(ms[i].ID)
		ms[i].Name = ms[i].ID
		if n == "" || collisions[n] || len(takers[n]) > 1 {
			continue
		}
		if o, ok := owners[n]; ok && sameModelKey(o) != k {
			continue
		}
		ms[i].Name = n
	}
}

// makersOwn is the sameModelKey of the one model among ids that name is
// the maker's name for (NameFor), "" for none or for different ones.
func makersOwn(cat *loadedCatalog, name string, ids []string) string {
	own := ""
	for _, id := range ids {
		n := cat.nameFor(id)
		if n == "" || nameKey(n) != nameKey(name) {
			continue
		}
		k := sameModelKey(id)
		if own != "" && own != k {
			return ""
		}
		own = k
	}
	return own
}

// sameModelKey is what ids of one model share: SameModel's key without
// its dashes (Cerebras' qwen-3.8-27b, Alibaba's qwen3.8-27b), or a dated
// snapshot's bare id, which is a model of its own beside the alias that
// moves (claude-haiku-4-5-20251001 beside claude-haiku-4-5). A word more
// is another model (deepseek-v4.1-flash-fast, #1119).
func sameModelKey(id string) string {
	if b := bareID(id); snapshotted(b) {
		return b
	}
	return strings.ReplaceAll(SameModel(id), "-", "")
}

// nameClaim ranks how much a model's name is this id's, of ids of
// different models given one name: an alias over a dated snapshot, the
// spelling models.dev gives the model most over another. Snapshots alone
// rank alike, and keep their ids.
func nameClaim(cat *loadedCatalog, id string) int {
	b := bareID(id)
	switch {
	case snapshotted(b):
		// snapshots of one day's models are told apart by their ids
		return 0
	case cat.normal[SameModel(id)] == b:
		return 2
	}
	return 1
}

// idLike is whether a list's name for a model is written as an id is:
// lowercase, with no space ("deepseek/deepseek-v4.1-flash",
// "deepseek-v4-1-flash"). A maker that writes its model's name so
// (OpenAI's o3, gpt-oss-120b) has it back from the catalog.
func idLike(name string) bool {
	return name != "" && name == strings.ToLower(name) && !strings.ContainsFunc(name, unicode.IsSpace)
}

// Knows reports whether models.dev lists a model of this id at all, under
// any provider, as ContextOf and EffortsOf match it.
//
// A model it lists under another spelling alone (normalFor) counts.
func Knows(id string) bool {
	c := load()
	if c.contextOf(id) > 0 {
		return true
	}
	if e, _ := lookup(c, id, c.efforts); len(e) > 0 {
		return true
	}
	v, _ := lookup(c, id, c.thinks)
	return v
}

// IsOneOf reports whether the model of this id is one of ids (bare,
// lowercase), matched as ContextOf and EffortsOf match it: by the id, a
// relay's rename (codex-gpt-6.1-sol, a tag in brackets), another spelling,
// or the model the user said it is the same as (UserSame). It is how a
// rule kept for some models by name reaches them on a relay that renames
// them.
func IsOneOf(id string, ids map[string]bool) bool {
	_, ok := lookup(load(), id, inMap(ids))
	return ok
}

// IsOneLike is IsOneOf for models a rule names by their id rather than a
// list: whether like takes the model of this id, by the id or any spelling
// IsOneOf hears (a relay's rename, a tag in brackets, ":official", the
// model the user said it is). like gets bare ids, lowercase. A rule kept
// so reaches a model newer than any list: provider.OffersUltra's every GPT
// Sol, Astra and Terra.
func IsOneLike(id string, like func(bare string) bool) bool {
	_, ok := lookupBy(load(), bareID(id), func(b string) (bool, bool) { return true, like(b) }, true)
	return ok
}

// Lists reports whether models.dev lists a model by this very id (its
// last part, any case), not one found by another spelling: claude-opus-5.5
// only when that is how one of its providers spells it.
func Lists(id string) bool {
	return load().isListed(bareID(id))
}

// ListsWhole is Lists by the whole id: a listed name with a path before it
// isn't listed, for the path can be the user's own.
func ListsWhole(id string) bool {
	return !strings.Contains(id, "/") && Lists(id)
}

// SeesImages reports whether models.dev says a model of this id takes
// images, as most of the providers it lists serving it do; for a vendor it
// doesn't list, serving a model it knows from others ("z-ai/glm-5.3" is
// glm-5.3).
func SeesImages(id string) bool {
	c := load()
	v, _ := lookup(c, id, c.images)
	return v
}

// ReleasedOf is the day models.dev says a model of this id came out
// (YYYY-MM-DD), as most of the providers it lists serving it give it,
// found as SeesImages finds it: a relay's or a plugin's model that its
// own list gives no date is dated as models.dev dates it. "" when it
// doesn't know the model or gives no date.
func ReleasedOf(id string) string {
	c := load()
	v, _ := lookup(c, id, c.dates)
	return v
}

// InputsOf is what models.dev says a model of this id takes (text, image,
// audio, video, pdf), as most of the providers it lists serving it do,
// and the audio and video its maker's lab file lists (labMedia), found as
// SeesImages finds it; nil when it doesn't know the model. The list is
// shared: the caller only reads it.
func InputsOf(id string) []string {
	c := load()
	v, _ := lookup(c, id, c.inputs)
	return v
}

// labMedia adds to inputs, by bare id, the audio and video the model's
// maker lists it taking (models.dev's lab file, models.json) that most of
// the providers serving it leave out. Relays copy a model's kinds in part,
// so a vote of them lost what the model takes: GPT-6.3 Astra Healthcare's
// audio went to one relay's "text" against OpenAI's own list, and
// Phi-4-multimodal's to nano-gpt's (ZtqLoXBN9yuE on X: Astra takes audio,
// and magpie said images and text only). Only audio and video are
// added, the kinds a model's media are read as (the gateway's audioOn and
// videoInput, the GUI's chips): images have their own vote (SeesImages),
// and a pdf is lost to a translated request (#5452), so more of them is
// not the vendor's word made good. A model no provider lists kinds for
// is left as it is, with no list to add to; one only its lab lists has
// the lab's list already (load).
func (c *loadedCatalog) labMedia(labFile map[string]mdModel, held *shared) {
	for id, x := range labFile {
		i, ok := c.at[bareID(id)]
		if !ok || c.facts[i].inputs == 0 {
			continue
		}
		have := held.models.t.lists[c.facts[i].inputs]
		lab := Kinds(x.Modalities.Input)
		var add []string
		for _, k := range []string{"audio", "video"} {
			if slices.Contains(lab, k) && !slices.Contains(have, k) {
				add = append(add, k)
			}
		}
		if len(add) > 0 {
			c.facts[i].inputs = held.models.list(held.list(kindOrder(append(slices.Clone(have), add...))))
		}
	}
}

// kindOrder is a list of kinds in one order, text, image, audio, video
// and pdf first, so two providers listing the same kinds apart vote alike.
func kindOrder(ks []string) []string {
	rank := func(k string) int {
		if i := slices.Index([]string{"text", "image", "audio", "video", "pdf"}, k); i >= 0 {
			return i
		}
		return 5
	}
	out := slices.Clone(ks)
	slices.SortStableFunc(out, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a, b)
	})
	return out
}

// ContextOf is the context window models.dev gives a model of this id, as
// most of the providers it lists serving it do, or 0 when it doesn't know
// the model. Like SeesImages it reaches a vendor models.dev doesn't list: a
// proxy serving "openai/gpt-5.4", or "gpt-5.4(high)" with the reasoning
// level CLIProxyAPI takes in the id, which a static model list would
// otherwise leave at the agent's default.
//
// A relay's rename of a model it knows (renamed) that names its window
// ("[1M]", "[200K]", Claude Code's "[1m]") has the window it names: what
// the relay serves it at, as Claude Code takes claude-opus-5[1m] for 1M.
//
// Last, a model it lists under another spelling (normalFor): Volcengine
// Ark's kimi-k3-1-pro-261024 has kimi-k3.1-pro's window. A window the
// vendor's own list gives is read before this, by the caller, and stays.
func ContextOf(id string) int { return load().contextOf(id) }

// WholeOf is the context window, prompt and reply together, that
// models.dev gives model id beside an input limit of window: 1050000 for
// gpt-6.2-sol told 922000, the input limit Context holds (window). 0 when
// none of its entries pairs that input limit with a larger context: a
// window the user typed, or one a vendor's own list gives, is a window of
// its own, and an agent that takes both (OpenCode's limit.context and
// limit.input) is told it alone, as before. The id is looked up as
// ContextOf looks it up: a relay's spelling or a snapshot of it.
func WholeOf(id string, window int) int {
	if window <= 0 {
		return 0
	}
	return load().wholeIn(bareID(id), window, true)
}

func (c *loadedCatalog) wholeIn(b string, window int, spellings bool) int {
	if w, ok := found(b, inMap(c.wholes)); ok {
		return w[window]
	}
	if !spellings {
		return 0
	}
	if r, _, ok := c.renamed(b); ok {
		if w := c.wholeIn(r, window, false); w > 0 {
			return w
		}
	}
	if n, ok := c.normalFor(b); ok {
		return c.wholeIn(n, window, false)
	}
	if t, ok := untagged(b); ok {
		return c.wholeIn(t, window, true)
	}
	return 0
}

func (c *loadedCatalog) contextOf(id string) int { return c.contextIn(bareID(id), true) }

// contextIn is contextOf for a bare id, the user's word (UserSame) heard
// only with user: the model it names is looked up as any other, but not
// sent to the user's word again.
func (c *loadedCatalog) contextIn(b string, user bool) int {
	if w, ok := found(b, c.windows); ok {
		return w
	}
	if s, ok := userSame(b, user); ok {
		if w := c.contextIn(s, false); w > 0 {
			return w
		}
	}
	if r, w, ok := c.renamed(b); ok {
		if w > 0 {
			return w
		}
		if w, ok := found(r, c.windows); ok {
			return w
		}
	}
	if n, ok := c.normalFor(b); ok {
		w, _ := found(n, c.windows)
		return w
	}
	if t, ok := untagged(b); ok {
		return c.contextIn(t, user)
	}
	return c.geminiKinWindow(b)
}

// geminiKinWindow is the window a Gemini model models.dev doesn't list
// yet takes: the one every Gemini of its generation it does list agrees
// on, or 0. models.dev lags a new Gemini by a day or more, while Google's
// lists name it at once; Gemini 4 Carbon came after Argon and read no
// window (stockAAAAA on X), where Google's model page gives both 1M.
// Siblings that differ give no guess.
func (c *loadedCatalog) geminiKinWindow(b string) int {
	rest, ok := strings.CutPrefix(b, "gemini-")
	if !ok {
		return 0
	}
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	// a whole generation then a name (gemini-4-carbon); gemini-3.8-flash,
	// a point release, is not guessed from the 3.x before it
	if i == 0 || i+1 >= len(rest) || rest[i] != '-' {
		return 0
	}
	prefix := "gemini-" + rest[:i+1]
	w := 0
	for id, i := range c.at {
		n := c.facts[i].window
		if !strings.HasPrefix(id, prefix) || n <= 0 {
			continue
		}
		if w != 0 && w != n {
			return 0
		}
		w = n
	}
	return w
}

// OutputOf is the most tokens a reply from a model of this id may hold, as
// most of the providers serving it give it, or 0 when not known.
func OutputOf(id string) int {
	c := load()
	o, _ := lookup(c, id, c.outputs)
	return o
}

// EffortsOf is the reasoning levels models.dev gives a model of this id, as
// most of the providers giving any for it do, or nil when none does. Like
// ContextOf it reaches a vendor models.dev doesn't list: a custom provider
// serving "glm-5.3-flash" takes the levels Z.ai and the others serving it
// say it does, where it would otherwise be taken for a model that doesn't
// reason, and an agent offer no levels for it.
func EffortsOf(id string) []string {
	c := load()
	e, _ := lookup(c, id, c.efforts)
	return slices.Clone(e)
}

// lookup is what table holds for a model of this id: as found finds it,
// else as the relay's rename of a model found finds (renamed), else as
// the spelling models.dev lists it by (normalFor). Every capability is
// looked up the same way, so a model the catalog knows has all of them
// or none. c is the catalog the id's other spellings are looked for in, the
// table's own.
func lookup[T any](c *loadedCatalog, id string, table func(string) (T, bool)) (T, bool) {
	return lookupBy(c, bareID(id), table, true)
}

// inMap is a table's lookup of a bare id as it is written, for foundBy.
func inMap[T any](table map[string]T) func(string) (T, bool) {
	return func(b string) (T, bool) {
		v, ok := table[b]
		return v, ok
	}
}

// lookupBy is lookup for a bare id and a table read through get, which may
// be a rule rather than a map (IsOneLike), the user's word heard only with
// user, as contextIn.
func lookupBy[T any](c *loadedCatalog, b string, get func(string) (T, bool), user bool) (T, bool) {
	if v, ok := foundBy(b, get); ok {
		return v, true
	}
	if s, ok := userSame(b, user); ok {
		if v, ok := lookupBy(c, s, get, false); ok {
			return v, true
		}
	}
	if r, _, ok := c.renamed(b); ok {
		if v, ok := foundBy(r, get); ok {
			return v, true
		}
	}
	if n, ok := c.normalFor(b); ok {
		return foundBy(n, get)
	}
	if t, ok := untagged(b); ok {
		return lookupBy(c, t, get, user)
	}
	var zero T
	return zero, false
}

// UserSame, when set, is the model the user said a model of this bare id
// (lowercase, without a vendor's prefix) is the same as, by the id any
// vendor spells it with (settings' ModelSameAs; the settings package sets
// it). A model models.dev lists by its very id is that model; one it
// doesn't is looked up as the model the user named, before any guess of
// magpie's (renamed, normalFor): a relay's rename no rule can read,
// "ds.4.1(WB)" for deepseek-v4.1-flash (pinmmis on X), has that model's
// window, reply limit, levels and images.
var UserSame func(bare string) (string, bool)

// userSame is UserSame's answer for b, as a bare id, when user is true
// and it names a model other than b.
func userSame(b string, user bool) (string, bool) {
	if !user || UserSame == nil {
		return "", false
	}
	s, ok := UserSame(b)
	if s = bareID(strings.TrimSpace(s)); !ok || s == "" || s == b {
		return "", false
	}
	return s, true
}

// tagPairs are the brackets a relay or a user puts a channel's tag in,
// before or after a model's id: "deepseek-v4.1-flash (WB)", "[WB]
// deepseek-v4.1-flash", and their full-width forms.
var tagPairs = [][2]string{{"(", ")"}, {"[", "]"}, {"（", "）"}, {"【", "】"}, {"「", "」"}}

// untagged is b without a tag in brackets at its start or its end, and
// whether it had one: "deepseek-v4.1-flash (wb)" is deepseek-v4.1-flash.
// A "[...]" written onto the end of the id with no space before it is not
// a tag ("deepseek-v4.1-flash[fast]" may be a variant). A window mark ("[1m]", renamed's) is not a tag, nor is what is left
// with no letter in it.
func untagged(b string) (string, bool) {
	t := strings.TrimSpace(b)
	if r, _ := unmarked(t); r != t {
		return "", false
	}
	for _, p := range tagPairs {
		if strings.HasSuffix(t, p[1]) {
			// "[fast]" written onto the id may be a variant's
			// (TestRenameNeverTakesAModelForAnother): only one set
			// apart by a space is a tag
			if i := strings.LastIndex(t, p[0]); i > 0 && (p[0] != "[" || t[i-1] == ' ') {
				t = strings.TrimSpace(t[:i])
				break
			}
		}
		if strings.HasPrefix(t, p[0]) {
			if i := strings.Index(t, p[1]); i > 0 && i+len(p[1]) < len(t) {
				t = strings.TrimSpace(t[i+len(p[1]):])
				break
			}
		}
	}
	t = strings.Trim(t, " -_·.")
	if t == b || t == "" || !strings.ContainsFunc(t, unicode.IsLetter) {
		return "", false
	}
	return t, true
}

// normalFor is the bare id models.dev knows a model by when it knows it
// under another spelling alone: the same SameModel name, so a version's
// dot or dash ("kimi-k3.1-pro", "kimi-k3-1-pro"), case and gaps, and a
// snapshot date (Ark's six digits, "-261024"; "-20260801") don't keep
// them apart, while a variant does (-pro-max is not -pro, -mini not the
// model, k3.1 not k3). And last OpenAI's dashed date (undated), which
// SameModel keeps: a relay's gpt-6.1-sol-2026-09-29 has gpt-6.1-sol's
// window (#5643), while a snapshot listed as given, or under another
// spelling, keeps its own (gpt-4o-2024-05-13's reply limit is 4096,
// gpt-4o's 16384). False for an id it knows as given, or none.
func (c *loadedCatalog) normalFor(b string) (string, bool) {
	k := SameModel(b)
	n, ok := c.normal[k]
	if u, dated := undated(k); !ok && dated {
		n, ok = c.normal[u]
	}
	if !ok || n == b {
		return "", false
	}
	return n, true
}

// found is what table holds for a bare id: by the id itself, a Bedrock
// profile's without its geography, "gpt-5.4(high)" (CLIProxyAPI's level in
// the id) as gpt-5.4, or "glm-5:free" (":batch", ":thinking") as glm-5.
func found[T any](b string, table func(string) (T, bool)) (T, bool) {
	return foundBy(b, table)
}

// foundBy is found for a table read through get.
func foundBy[T any](b string, get func(string) (T, bool)) (T, bool) {
	if v, ok := get(b); ok {
		return v, true
	}
	if r, ok := unprofiled(b); ok {
		return foundBy(r, get)
	}
	if i := strings.IndexByte(b, '('); i > 0 && strings.HasSuffix(b, ")") {
		if v, ok := get(b[:i]); ok {
			return v, true
		}
		b = b[:i]
	}
	if i := strings.IndexByte(b, ':'); i > 0 {
		return get(b[:i])
	}
	var zero T
	return zero, false
}

// relayPrefixes are what relays put before a model's id to rename it, so
// Claude Code, which takes a model for a Claude one by its name, serves it:
// claude-deepseek-v4.1-flash (#1383).
var relayPrefixes = []string{"claude-"}

// channelPrefix is any other word a relay puts before a model's id to name
// the channel it serves it on: nyro-gpt-5.5, nyro-gemini-3.8-flash (#2157).
// It is letters alone, as every such word models.dev's own lists put before
// a model another of them lists is (openai-, databricks-, doubao-, zai-):
// the model after it is the same model, its window, levels and images
// included.
//
// It is ^[a-z]{2,24}- read by hand: every model of every list is looked
// up on each Providers poll, and the regexp was most of what a lookup of
// an id models.dev doesn't list cost.
func channelPrefix(s string) string {
	for i := 0; i < len(s) && i <= 24; i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z':
		case c == '-' && i >= 2:
			return s[:i+1]
		default:
			return ""
		}
	}
	return ""
}

// renamed is the model a relay renamed to b, when models.dev lists none
// by b (found), and the window the rename names, if any: a window mark
// taken off ("deepseek-v4.1-flash[1m]", "[200k]", and Claude Code's
// claude-opus-5[1m], which is claude-opus-5), then a relay's prefix
// ("claude-deepseek-v4.1-flash", and a channel's word, "nyro-gpt-5.5").
// An id models.dev lists, or knows as an entry's canonical_model_id, is
// always its own model, never renamed (cortecs's claude-sonnet-4 is
// claude-sonnet-4-0, not sonnet-4-0); a prefix comes off only when what is
// left is known — listed, or an entry's canonical_model_id (#1520) — and
// names a version ("claude-auto" is not the router "auto").
func (c *loadedCatalog) renamed(b string) (string, int, bool) { return c.renamedBy(b, true) }

// renamedBy is renamed, a channel's word (channelPrefix) taken off only
// with channels: the name a model is shown by keeps a channel's word, so
// a relay's nyro-gpt-5.5 and its gpt-5.5 still read apart.
func (c *loadedCatalog) renamedBy(b string, channels bool) (string, int, bool) {
	if _, ok := found(b, c.listed); ok || c.canonical(b) {
		return "", 0, false
	}
	r, w := unmarked(b)
	if r != b {
		if c.knownModel(r) {
			return r, w, true
		}
	}
	for _, pre := range relayPrefixes {
		rest, ok := strings.CutPrefix(r, pre)
		if !ok || !strings.ContainsAny(rest, "0123456789") {
			continue
		}
		if c.knownModel(rest) {
			return rest, w, true
		}
	}
	if !channels {
		return "", 0, false
	}
	if pre := channelPrefix(r); pre != "" {
		if rest := r[len(pre):]; strings.ContainsAny(rest, "0123456789") && c.knownModel(rest) {
			return rest, w, true
		}
	}
	return "", 0, false
}

// knownModel is whether models.dev knows b as a model: listed by its id,
// or named as an entry's canonical_model_id (#1520) — a model no catalog
// lists by it, which relays serve and Claude Code asks for under a prefix.
func (c *loadedCatalog) knownModel(b string) bool {
	if _, ok := found(b, c.listed); ok {
		return true
	}
	return c.canonical(b)
}

// unmarked is a bare id without a window mark at its end ("[1m]",
// "[200k]", "[1.5m]") and the window it names, or the id and 0 without one.
func unmarked(b string) (string, int) {
	if !strings.HasSuffix(b, "]") {
		return b, 0
	}
	i := strings.LastIndexByte(b, '[')
	if i <= 0 {
		return b, 0
	}
	mark := b[i+1 : len(b)-1]
	unit := 0
	switch {
	case strings.HasSuffix(mark, "k"):
		unit = 1_000
	case strings.HasSuffix(mark, "m"):
		unit = 1_000_000
	default:
		return b, 0
	}
	num := mark[:len(mark)-1]
	if strings.Trim(num, "0123456789.") != "" {
		return b, 0
	}
	n, err := strconv.ParseFloat(num, 64)
	if err != nil || n <= 0 {
		return b, 0
	}
	return b[:i], int(n * float64(unit))
}

// NameWindow is the context window a model's name says it has, for a local
// or custom model nothing else says a window of (maohy915 on X: a
// "Qwen-3.8-27b-128k" he made himself): a last part of the id that is a
// number and a unit alone, set apart by "-", "_" or " " from what comes
// before it (or the last of an Ollama tag, "qwen:27b-128k"). k is 4 to 2048 thousand, m is 1, 2, 4, 5, 8 or 10 million, read
// as the same 1,000 and 1,000,000 a "[200k]" mark is (a name that rounds up
// never promises more than the model takes). Anything else is no window: a
// model's size (27b, pythia-14m, smollm-135m), its version, a date
// (gpt-4o-2024), a quant (q4_k_m), a lone "128k" with nothing before it.
// It is the last resort: the user's own, the server's and models.dev's
// windows are read before it.
func NameWindow(id string) int {
	id = strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	// Ollama's "name:tag": the window is in the tag's last part
	// ("qwen:27b-128k"), or in the name's when the tag is latest or only a
	// size ("qwen3-128k:latest", "qwen3-128k:8b")
	if name, tag, ok := strings.Cut(id, ":"); ok {
		if n := nameWindow(tag); n > 0 {
			return n
		}
		if tag == "latest" || strings.HasSuffix(tag, "b") && strings.Trim(tag[:len(tag)-1], "0123456789.") == "" {
			return nameWindow(name)
		}
		return 0
	}
	return nameWindow(id)
}

// nameWindow is NameWindow of an id with no tag.
func nameWindow(id string) int {
	i := strings.LastIndexAny(id, "-_ ")
	if i <= 0 || i+1 >= len(id) {
		return 0
	}
	tail := id[i+1:]
	unit := tail[len(tail)-1]
	if unit != 'k' && unit != 'm' {
		return 0
	}
	num := tail[:len(tail)-1]
	if num == "" || len(num) > 4 || num[0] == '0' || strings.Trim(num, "0123456789") != "" {
		return 0
	}
	n, _ := strconv.Atoi(num)
	switch {
	case unit == 'k' && n >= 4 && n <= 2048:
		return n * 1_000
	case unit == 'm' && (n == 1 || n == 2 || n == 4 || n == 5 || n == 8 || n == 10):
		return n * 1_000_000
	}
	return 0
}

// ListedBy is the reasoning levels the first of providers (models.dev
// ids) listing a model of this id gives it — none, for one listed with a
// thinking switch alone or nothing at all — and whether any of them says.
// One listed with a thinking budget and no levels says nothing of them
// (Anthropic's claude-sonnet-4-5, whose budget an effort is sent as). The
// id is matched as EffortsOf matches it: without a vendor's prefix, in any
// case. It is how a model's maker is heard before its resellers: Xiaomi
// lists mimo-v2.6-flash with a switch alone, where gateways reselling it
// give levels up to max, which Xiaomi turns away (#214).
func ListedBy(providers []string, id string) ([]string, bool) {
	return listedBy(providers, id, true)
}

// ListedByBorrowed is ListedBy for levels borrowed from another provider:
// it uses the levels the catalog lists, without adding a verified provider's
// toggle-only off level. A provider's API accepting "none" does not verify
// that a relay, reseller, or another provider does too.
func ListedByBorrowed(providers []string, id string) ([]string, bool) {
	return listedBy(providers, id, false)
}

func listedBy(providers []string, id string, providerOverrides bool) ([]string, bool) {
	c := load()
	all := c.mdev
	b := bareID(id)
	if r, _, ok := c.renamed(b); ok {
		b = r
	}
	if r, ok := unprofiled(b); ok {
		b = r
	}
	pick := func(pid string, m mdModel) ([]string, bool) {
		providerID := ""
		if providerOverrides {
			providerID = pid
		}
		if e := all[pid].levels(m, providerID); len(e) > 0 || !m.budgeted() {
			return slices.Clone(e), true
		}
		return nil, false
	}
	for _, want := range []string{b, cutAt(b, '('), cutAt(b, ':')} {
		for _, pid := range providers {
			for _, key := range c.levelIndexOf(pid).bare[want] {
				if e, ok := pick(pid, all[pid].Models.one(key)); ok {
					return e, true
				}
			}
		}
	}
	// and last under another spelling (SameModel), only where no provider
	// lists it as given, and only for a name models.dev knows (normal): Ark
	// lists glm-5.3 on its plan, glm-5-3-flash-260828 pay-as-you-go. Of a
	// provider's several such entries, the first in key order.
	n := SameModel(b)
	if _, ok := c.normal[n]; !ok {
		return nil, false
	}
	for _, pid := range providers {
		for _, key := range c.levelIndexOf(pid).same[n] {
			if e, ok := pick(pid, all[pid].Models.one(key)); ok {
				return e, true
			}
		}
	}
	return nil, false
}

// levelIndex is a provider's model keys by what listedBy looks them up
// by, each in key order: their id without a path or case (bare), and
// SameModel's spelling of it (same). listedBy, asked for every model's
// levels on each look at the providers, read every vendor's every model
// through SameModel's regexp each time: 0.28 GB of the 2.6 GB a real
// config allocated over 20 polls. KinEfforts looks its thinking models up
// by their versionless shape (kin), where it split and joined every key
// on each ask: 66 MB of 1.4 GB.
type levelIndex struct {
	bare, same, kin map[string][]string
}

// levelIndexes are the levelIndex made so far, by provider.
type levelIndexes struct {
	sync.Mutex
	by map[string]*levelIndex
}

// levelIndexOf is pid's levelIndex.
func (c *loadedCatalog) levelIndexOf(pid string) *levelIndex {
	c.levelIndexes.Lock()
	defer c.levelIndexes.Unlock()
	if x, ok := c.levelIndexes.by[pid]; ok {
		return x
	}
	all := c.mdev
	x := &levelIndex{bare: map[string][]string{}, same: map[string][]string{}, kin: map[string][]string{}}
	for key, m := range all[pid].Models.all() {
		b := bareID(key)
		x.bare[b] = append(x.bare[b], key)
		n := SameModel(b)
		x.same[n] = append(x.same[n], key)
		if (m.Thinks || len(m.efforts("")) > 0) && !m.budgeted() {
			if s, ok := versionless(b); ok {
				x.kin[s] = append(x.kin[s], key)
			}
		}
	}
	if c.levelIndexes.by == nil {
		c.levelIndexes.by = map[string]*levelIndex{}
	}
	c.levelIndexes.by[pid] = x
	return x
}

// variantSuffix is a word a proxy puts after a model's id to name the
// level or speed it serves the model at: CLIProxyAPI's Antigravity
// channel lists gemini-3.8-flash-high, claude-opus-5-5-high,
// claude-opus-4-6-thinking and gpt-oss-120b-medium, and its xAI channel
// grok-3-mini-fast. Its "(high)" form is found's.
var variantSuffix = lazyre.New(`(?i)-(minimal|low|medium|high|xhigh|max|thinking|fast)$`)

// Unsuffixed is id with a proxy's level or speed word taken off
// (variantSuffix), and whether it had one. It is for borrowing levels a
// model has no word on alone: the vendor's own list, which may name a
// model so, goes first.
func Unsuffixed(id string) (string, bool) {
	if loc := variantSuffix.FindStringIndex(id); loc != nil && loc[0] > 0 {
		return id[:loc[0]], true
	}
	return "", false
}

// KinEfforts are the reasoning levels of a model none of the providers
// named lists, taken from the newest of their thinking models of the same
// name but for its version (gpt-6.1-sol's from gpt-6-sol, mimo-v2.7-flash's
// from mimo-v2.6-flash): a model newer than the catalog on this machine
// offers its line's levels, not none. False when none of them has one.
func KinEfforts(providers []string, id string) ([]string, bool) {
	c := load()
	all := c.mdev
	shape, ok := versionless(bareID(id))
	if !ok {
		return nil, false
	}
	var (
		levels             []string
		newest, from, name string
		found              bool
	)
	for _, pid := range providers {
		for _, key := range c.levelIndexOf(pid).kin[shape] {
			m := all[pid].Models.one(key)
			// the newest; of two the same day, the first provider's, then
			// the greater id, whatever order the map gives
			if !found || m.ReleaseDate > newest || m.ReleaseDate == newest && pid == from && key > name {
				levels, newest, from, name, found = all[pid].levels(m, ""), m.ReleaseDate, pid, key, true
			}
		}
	}
	return slices.Clone(levels), found
}

// versionless is a model id with each of its version parts (6.1, v2.6) as
// "#", and whether it has one beside a name: gpt-#-sol.
func versionless(b string) (string, bool) {
	parts := strings.Split(b, "-")
	versioned, named := false, false
	for i, s := range parts {
		v := strings.TrimPrefix(s, "v")
		if v != "" && strings.Trim(v, "0123456789.") == "" && v[0] != '.' {
			parts[i], versioned = "#", true
		} else {
			named = true
		}
	}
	return strings.Join(parts, "-"), versioned && named
}

// budgeted reports whether models.dev says the model takes a thinking
// budget.
func (m mdModel) budgeted() bool {
	for _, r := range m.Reasoning {
		if r.Type == "budget_tokens" {
			return true
		}
	}
	return false
}

// cutAt is s before sep: "gpt-5.4(high)" is gpt-5.4, "glm-5:free" glm-5.
func cutAt(s string, sep byte) string {
	if i := strings.IndexByte(s, sep); i > 0 {
		return s[:i]
	}
	return s
}

// routerIDs are ids that name a vendor's router, not a model: OpenRouter's
// openrouter/auto, model-oracle-ai's auto, Kilo's kilo-auto/free and the
// rest are each their own, and a plugin's "auto" (豆包工作 picks Doubao's
// model) is none of them. Without a path they were taken for one model,
// and every provider's "auto" was given that model's levels, images and
// window: pi offered thinking levels and image input for 豆包工作's auto.
// What a provider's own list says of its router (ListedBy) still holds.
// Only ids no vendor gives a model are here: "fast" and "balanced" are
// trustedrouter's and Kilo's routers, but a vendor may name a model so.
var routerIDs = map[string]bool{"auto": true, "default": true, "free": true}

// bareID is a model's id without the vendor's prefix, lowercase.
func bareID(id string) string {
	id = strings.ToLower(id)
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	return id
}

// bedrockGeos are the geographies a Bedrock inference profile's id starts
// with. unprofiled spells them again as a switch;
// TestUnprofiledAsEachGeography holds the two the same.
var bedrockGeos = []string{"global.", "us.", "us-gov.", "eu.", "apac.", "jp.", "au.", "ca.", "in."}

// unprofiled is a Bedrock inference profile's id without its geography
// (apac.anthropic.claude-opus-5-5 is anthropic.claude-opus-5-5): models.dev
// lists each model in only some of them, the model id in all.
//
// Each geography ends at its one ".", so only what is before b's first
// "." can be one: asked of every id's window, price and name, trying the
// nine prefixes in turn was 1.4% of a Providers poll.
func unprofiled(b string) (string, bool) {
	i := strings.IndexByte(b, '.')
	if i < 0 {
		return "", false
	}
	switch b[:i+1] {
	case "global.", "us.", "us-gov.", "eu.", "apac.", "jp.", "au.", "ca.", "in.":
		if r := b[i+1:]; strings.Contains(r, ".") {
			return r, true
		}
	}
	return "", false
}

// Unprofiled is a Bedrock inference profile's id without its geography
// (global.anthropic.claude-fable-5-2 is anthropic.claude-fable-5-2), and
// whether it had one. id is lowercase, without a provider's "…/" prefix.
func Unprofiled(id string) (string, bool) { return unprofiled(id) }

// The APIs a model Serves is made for.
const (
	ServesEmbedding     = "embedding"
	ServesRerank        = "rerank"
	ServesSpeech        = "speech"
	ServesTranscription = "transcription"
)

// ServesOf is the API a model's id says it is made for, other than chat,
// images or video: "" for any other model. Read from the id alone, as
// vendors' OpenAI-style lists say no more (text-embedding-3-small,
// bge-reranker-v2-m3, tts-1, gpt-4o-mini-tts, whisper-1,
// gpt-4o-transcribe). Voyage AI makes embedding models alone, and names
// them voyage-* (voyage-4, voyage-code-3), with no "embed" in the id.
// OpenAI's gpt-live-transcribe and gpt-realtime-whisper transcribe over its
// Realtime API alone, not in answer to a file
// (developers.openai.com/api/docs/guides/speech-to-text): none of these.
func ServesOf(id string) string {
	id = strings.ToLower(id)
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	switch {
	case strings.HasPrefix(id, "gpt-live-") || strings.HasPrefix(id, "gpt-realtime-"):
		return ""
	case strings.Contains(id, "rerank"):
		return ServesRerank
	case strings.Contains(id, "embed") || strings.HasPrefix(id, "bge-") || strings.HasPrefix(id, "voyage-"):
		return ServesEmbedding
	case strings.Contains(id, "whisper") || strings.Contains(id, "transcribe") ||
		(strings.HasPrefix(id, "mimo-") && (strings.HasSuffix(id, "-asr") || strings.Contains(id, "-asr-"))):
		return ServesTranscription
	case strings.HasPrefix(id, "tts-") || strings.Contains(id, "-tts"):
		return ServesSpeech
	}
	return ""
}

func textModel(m mdModel) bool {
	if len(m.Modalities.Output) > 0 {
		text := false
		for _, o := range m.Modalities.Output {
			if o == "text" {
				text = true
			}
		}
		if !text {
			return false
		}
	}
	id := bareID(m.ID)
	for _, bad := range []string{"embed", "-tts", "image", "audio", "-live", "robotics", "computer-use", "deep-research", "transcribe", "realtime", "moderation", "whisper", "dall-e", "sora"} {
		if strings.Contains(id, bad) {
			return false
		}
	}
	return true
}

// draws is whether a models.dev row is a model that makes images: one
// whose only output is images (gpt-image-1, imagen, flux), or that answers
// in text and images and is named for them (gemini-2.5-flash-image,
// gpt-5-image) — not a text model that can also put a chart in its answer
// (deep-research, openrouter/auto).
func draws(m mdModel) bool {
	if !slices.Contains(m.Modalities.Output, "image") {
		return false
	}
	id := strings.ToLower(m.ID)
	if strings.Contains(id, "deep-research") || strings.HasSuffix(id, "/auto") {
		return false
	}
	return !slices.Contains(m.Modalities.Output, "text") || DrawsID(id)
}

// DrawsID is whether a model's id names one that makes images, for a model
// the catalog doesn't know (one typed in, or a vendor's own list's). Banana
// is the Nano Banana the Gemini image models are called on a relay, whatever
// its spelling there (#2071). SenseNova's U1 models (sensenova-u1.5-lite,
// -fast) draw only, on its images API (lileo0668 on Discord).
func DrawsID(id string) bool {
	id = bareID(id)
	if FilmsID(id) || namesVideo(id) {
		return false
	}
	for _, w := range []string{"image", "imagen", "imagine", "dall-e", "flux", "seedream", "cogview", "stable-diffusion", "sdxl", "wanx", "kolors", "hidream", "banana", "sensenova-u1"} {
		if strings.Contains(id, w) {
			return true
		}
	}
	return false
}

// ImagesAPI is whether a model draws on an images API rather than answering
// in chat with pictures: gpt-image, dall-e, imagen, flux, seedream… — not
// gemini-*-image or gpt-5-image, which chat. iFlytek Loomy's Hy-Image
// generators (Hy-Image-3.5-preview) draw on its images API too (#4913).
// Z-Image draws on DashScope's native image API, not chat (#7834).
func ImagesAPI(id string) bool {
	id = bareID(id)
	if FilmsID(id) || namesVideo(id) {
		return false
	}
	if id == "z-image" || strings.HasPrefix(id, "z-image-") {
		return true
	}
	for _, w := range []string{"gpt-image", "chatgpt-image", "dall-e", "imagen", "imagine", "muse-image", "qwen-image", "wanx", "wan2", "seedream", "cogview", "flux", "stable-diffusion", "sdxl", "kolors", "hidream", "sensenova-u1", "hy-image", "h3-image"} {
		if strings.Contains(id, w) {
			return true
		}
	}
	return false
}

// FilmsID is whether a model's id names one that makes videos, for a model
// whose list says nothing of a kind: OpenAI's sora-2 and sora-2-pro are
// made at its OpenAI-shaped videos API, which the gateway speaks, but
// textModel counts their ids out of the chat models, and a list that
// marks no kind left them unlisted at all — never offered to talk to, and
// never marked a video model in the provider's editor (#4954). The other
// video families keep the faces their own APIs are asked on: Ark's
// Seedance at its tasks (gateway arkVideoModel), a MiniMax key's H3
// (video_minimax.go), and a model the user says makes videos (#1399).
func FilmsID(id string) bool {
	return strings.Contains(bareID(id), "sora")
}

// NamesVideo is namesVideo for a caller choosing a model to talk to: one
// whose name says video is asked last.
func NamesVideo(id string) bool { return namesVideo(id) }

// namesVideo is whether a model's id has the word video, t2v or i2v in
// it: no image model, whatever else the id says. grok-imagine-video says
// "imagine", which DrawsID and ImagesAPI read as an image model, so a Grok
// channel's video models were listed under its Image models, where nothing
// could mark them Video (iceloon on X); wanx2.1-t2v and wan2.5-i2v were
// read the same way. It makes no video model of them (#1399: a relay may
// not serve its videos API): they stay among the models to talk to, where
// the user marks them Video, unless the list says their kind
// (xaiFilms for xAI's own). A word, not a substring: cogvideox stays.
func namesVideo(id string) bool {
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	n := len(id)
	for i := range n {
		if id[i] >= 0x80 {
			words := strings.FieldsFunc(strings.ToLower(id), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') })
			return slices.ContainsFunc(words, func(w string) bool { return w == "video" || w == "t2v" || w == "i2v" })
		}
	}
	for i := 0; i < n; {
		for i < n {
			c := id[i]
			if ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9') {
				break
			}
			i++
		}
		start := i
		for i < n {
			c := id[i]
			if !(('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9')) {
				break
			}
			i++
		}
		switch i - start {
		case 3:
			if strings.EqualFold(id[start:i], "t2v") || strings.EqualFold(id[start:i], "i2v") {
				return true
			}
		case 5:
			if strings.EqualFold(id[start:i], "video") {
				return true
			}
		}
	}
	return false
}

// PointsToImagesAPI is whether a vendor's refusal of a chat request names
// its images API as the one the model is asked on: Agnes answers
// agnes-image-2.5-flash on chat completions with 400 "Model
// agnes-image-2.5-flash is an image model. Use /v1/images/generations"
// (#1837), a model ImagesAPI can't tell by its name from gemini's -flash
// image ones, which chat. The vendor's own words decide it then.
func PointsToImagesAPI(text string) bool {
	return strings.Contains(strings.ToLower(text), "images/generations")
}

// PointsToChat is PointsToImagesAPI the other way round: a refusal on the
// images API that names chat completions as where the model draws.
func PointsToChat(text string) bool {
	return strings.Contains(strings.ToLower(text), "chat/completions")
}

// WrongEndpoint recognizes the errors OpenAI-compatible servers give when a
// model exists but isn't served on the endpoint asked: the gateway asks the
// model on another API the provider has then, and so does a model's test.
func WrongEndpoint(status int, body []byte) bool {
	if status < 400 || status >= 500 {
		return false
	}
	// the words are matched decoded, too (#1669)
	msg := strings.ToLower(string(Words(body)))
	for _, phrase := range []string{
		"not a chat model",
		"not supported in the v1/chat/completions",
		"not supported in /v1/chat/completions",
		"not supported in the v1/responses",
		"not supported in /v1/responses",
		"only supported in v1/responses",
		"only supported in /v1/responses",
		"use v1/completions",
		"use /v1/completions",
		"use v1/responses",
		"use /v1/responses",
		"use v1/chat/completions",
		"use /v1/chat/completions",
		"not accessible via the", // Copilot
		"unsupported_api_for_model",
		// Copilot's /v1/messages, for a model it serves on other APIs
		// alone (GPT-4.1, Gemini, GPT-5.6: #754); a model it doesn't
		// serve at all is model_not_supported there
		"no model endpoints available given user constraints",
		"is not supported for format",    // OpenCode: "Model grok-4.7 is not supported for format anthropic"
		"does not support this protocol", // OpenCode, with a key: "Model does not support this protocol"
		// a relay serving a model with tools on Responses alone (#1308:
		// "gpt-6.1-sol requires Responses for tool calls; this account
		// only supports Chat Completions")
		"requires responses",
		// a relay that says it in Chinese (#3766, char1eslu: AgentRouter's
		// "模型 gpt-5.6-sol 不支持 /v1/chat/completions 接口，请改用
		// /v1/responses（OpenAI Responses API）。")
		"不支持 /v1/chat/completions 接口",
		"改用 /v1/responses",
		// the same said the other way round, by a relay asked on Messages
		// (or Responses) for a model it serves on Chat alone (ccodes.dev's
		// 403, 12-27: "当前模型在这个分组不支持 /v1/messages；请改用
		// /v1/chat/completions"). A group that lacks the model on every
		// API is told model_not_in_group there, which names no endpoint.
		"改用 /v1/chat/completions",
		"endpoint_not_supported",
		// a relay's refusal of a model on the API it was asked on, in
		// WandAPI's word for that API, "入口协议" (the entry protocol):
		// "模型 gpt-6.1-sol 不支持当前入口协议" and, for gpt-6.1-terra,
		// "当前没有能承接该入口协议的货源，…" (equinox0253 on X, both 404
		// to Claude Code's /v1/messages). However it is worded, a refusal
		// that names the entry protocol is about the API, which a 404 for
		// a wrong base URL or a missing model ("模型 X 不存在") never names.
		"入口协议",
	} {
		if strings.Contains(msg, phrase) {
			return true
		}
	}
	return toolsConflict.MatchString(msg) || APIRefused(status, body)
}

// toolsConflict is OpenAI's newer refusal of function tools with reasoning
// on Chat Completions, which names Responses only as the place to look:
// "On this model, function tools conflict with the requested
// 'reasoning_effort' in Chat Completions. To disable reasoning in Chat, set
// 'reasoning_effort' to 'none'. For reasoning across tool turns, check
// whether /v1/responses supports your model and settings." A request that
// asks no effort is told "the default 'reasoning_effort'" (skygunner on
// #2670).
var toolsConflict = lazyre.New(`(?i)tools conflict with the (?:requested|default)\W+reasoning_effort\W+in chat completions`)

// ToolsConflict is whether body is that refusal: the model takes the
// request's tools on Responses, or on Chat with reasoning off.
func ToolsConflict(body []byte) bool { return toolsConflict.MatchString(string(Words(body))) }

// NoRoute is a relay's word that the channel it gave a request to serves
// not the API asked, whatever the model: New API's own adaptors, whose list
// of a model's endpoint types is that of all its channels together, answer
// "not implemented" (Bedrock's and Gemini's, asked on Responses) or "codex
// channel: /v1/chat/completions endpoint not supported" (its Codex one,
// asked on Chat), as a 500 as often as a 400.
func NoRoute(status int, body []byte) bool {
	if status < 400 {
		return false
	}
	msg := strings.ToLower(string(Words(body)))
	return strings.Contains(msg, "not implemented") || strings.Contains(msg, "endpoint not supported")
}

// APIRefused is a refusal of the API itself, whatever the model: sub2api
// answers a key whose group isn't let dispatch Anthropic's Messages with
// 403 {"type":"error","error":{"type":"permission_error","message":"This
// group does not allow /v1/messages dispatch"}} (Sidrune AI, 11-20: every
// Claude Code request of a China-region key). The key serves its models on
// its other APIs; on this one it serves none of them.
func APIRefused(status int, body []byte) bool {
	if status < 400 || status >= 500 {
		return false
	}
	return strings.Contains(strings.ToLower(string(Words(body))), "does not allow /v1/messages dispatch")
}

// NoChannel recognizes a relay (New API and its forks) answering 503 that no
// channel serves the model in the caller's group: the relay holds the model on
// some of its APIs and has no channel for it on the one asked, so another API
// of the same relay may serve it (equinox0253 on X: gpt-6.1-sol asked on a
// relay's Anthropic URL, where only its Claude models have a channel).
func NoChannel(status int, body []byte) bool {
	if status != 503 && status != 404 {
		return false
	}
	msg := strings.ToLower(string(Words(body)))
	for _, phrase := range []string{"no available channel", "无可用渠道", "没有可用渠道"} {
		if strings.Contains(msg, phrase) {
			return true
		}
	}
	// a relay that answers 404 for the same case (equinox0253 on X: WandAPI,
	// 503 on New API): New API gives that refusal the code model_not_found,
	// and a fork keeps the code when it changes the status. The code alone
	// is not enough: it is also what a model that does not exist is told,
	// so the message must name a channel or a group, the relay's own
	// routing, as a 404 for a wrong base URL or a missing model never does.
	if status == 404 {
		var e struct {
			Error struct {
				Code    any    `json:"code"`
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil {
			code, _ := e.Error.Code.(string)
			if code == "model_not_found" || e.Error.Type == "model_not_found" {
				m := strings.ToLower(e.Error.Message)
				return strings.Contains(m, "channel") || strings.Contains(m, "渠道") || strings.Contains(m, "分组") || strings.Contains(m, "under group")
			}
		}
	}
	return false
}

// Words is an error body as its words are matched: a JSON body that
// escapes what isn't ASCII as \uXXXX (Python's json.dumps does by default)
// has its strings decoded and put after it, one to a line, so "用量",
// "频率" or "将在 … 重置" are read whether the vendor escaped them or not
// (#1669). Any other body is matched as it is.
func Words(body []byte) []byte {
	if !bytes.Contains(body, []byte(`\u`)) {
		return body
	}
	var v any
	if json.Unmarshal(body, &v) != nil {
		return body
	}
	out := append([]byte(nil), body...)
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case string:
			out = append(append(out, '\n'), x...)
		case map[string]any:
			for _, y := range x {
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(v)
	return out
}

// Drawers are the models of one models.dev provider that make images,
// newest first.
func Drawers(id string) []Model {
	p, ok := load().mdev[id]
	if !ok {
		return nil
	}
	var out []Model
	for _, m := range p.Models.all() {
		if !draws(m) {
			continue
		}
		out = append(out, Model{ID: m.ID, Name: m.Name, Provider: id, Released: m.ReleaseDate, Price: m.Cost,
			Images: slices.Contains(m.Modalities.Input, "image"), ImageInput: imageInput(m.Modalities.Input)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Released != out[j].Released {
			return out[i].Released > out[j].Released
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// AtEndpoint are the models.dev providers whose models are served at base
// (their "api"), in order: the catalog of a provider the user added by its
// endpoint alone. A trailing slash and the case of the address don't count.
func AtEndpoint(base string) []string {
	want := endpointKey(base)
	if want == "" {
		return nil
	}
	c := load()
	c.endpoints.once.Do(func() {
		// every provider's API, keyed once a load rather than each
		// look-up: a provider's price asks for it, and a model list
		// priced row by row asked it once a model (/v1/models' pricing)
		by := map[string][]string{}
		for id, p := range c.mdev {
			if k := endpointKey(p.API); k != "" {
				by[k] = append(by[k], id)
			}
		}
		for _, ids := range by {
			slices.Sort(ids)
		}
		c.endpoints.by = by
	})
	return slices.Clone(c.endpoints.by[want])
}

// endpoints are the models.dev providers by the API they serve at
// (endpointKey).
type endpoints struct {
	once sync.Once
	by   map[string][]string
}

func endpointKey(u string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(u), "/"))
}

// Providers returns models.dev provider ids known to the catalog.
func Providers() []string {
	var ids []string
	for id := range load().mdev {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// CodexHome is where Codex CLI keeps its state: $CODEX_HOME, else ~/.codex.
func CodexHome() string { return appdir.CodexHome() }

// CodexModelsCache is the model list Codex CLI keeps, under CodexHome.
func CodexModelsCache() string { return appdir.Join(CodexHome(), "models_cache.json") }

// Codex returns the models Codex itself lists, straight from the cache the
// Codex CLI writes; there is no compiled-in list to fall back to.
func Codex() []Model { return slices.Clone(CodexShared()) }

// CodexShared is Codex's list without a copy, for a caller that only
// reads it: the effort field asks for it on every poll.
func CodexShared() []Model {
	out, _ := filememo.Read("codex models", CodexModelsCache(), parseCodex)
	return out
}

func parseCodex(b []byte) ([]Model, error) {
	var cache struct {
		ETag   string `json:"etag"`
		Models []struct {
			Slug        string   `json:"slug"`
			DisplayName string   `json:"display_name"`
			Description string   `json:"description"`
			Visibility  string   `json:"visibility"`
			Priority    int      `json:"priority"`
			Input       []string `json:"input_modalities"`
			Levels      []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
			Context int `json:"context_window"`
			Max     int `json:"max_context_window"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &cache); err != nil || len(cache.Models) == 0 {
		return nil, err
	}
	sort.SliceStable(cache.Models, func(i, j int) bool { return cache.Models[i].Priority < cache.Models[j].Priority })
	var out []Model
	for _, m := range cache.Models {
		if m.Visibility == "hide" || MagpieAdded(cache.ETag, m.Slug, m.Description) {
			continue
		}
		// the window Codex holds a conversation to (272K on a ChatGPT
		// plan), which models.dev's input limit for the id, OpenAI's
		// API's (gpt-5.5's 922K), would otherwise stand in for
		mm := Model{ID: m.Slug, Name: m.DisplayName, Provider: "openai", ImageInput: imageInput(m.Input), Context: Window(m.Context),
			InputModalities: Kinds(m.Input)}
		if m.Max > m.Context && m.Context > 0 {
			mm.MaxContext = m.Max
		}
		if mm.ImageInput != nil {
			mm.Images = *mm.ImageInput
		}
		for _, l := range m.Levels {
			mm.Efforts = append(mm.Efforts, l.Effort)
		}
		out = append(out, mm)
	}
	return out, nil
}

// MagpieAdded reports whether an entry of Codex's models_cache.json is one
// of magpie's, not Codex's own: the list Codex keeps is the one it was last
// handed, and handed through the gateway it has magpie's models in it too
// ("group/semantic", "deepseek/deepseek-v4", "codex/gpt-5.5" — magpie's ids,
// which Codex's slugs never look like). Read back as Codex's own, they were
// listed under OpenAI, and kept there after Codex was routed elsewhere.
func MagpieAdded(etag, slug, description string) bool {
	return strings.HasSuffix(description, " via magpie") ||
		strings.Contains(etag, "+magpie-") && strings.Contains(slug, "/")
}

// EffortRank orders the reasoning levels agents and vendors name, weakest
// first.
var EffortRank = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}

// EffortAliases are levels some vendors name in words of their own, each
// with the level of EffortRank's it is: Trae's light and extra_high (its 轻
// and 极高), which a plugin serving Trae's models (Our Free Model's) lists
// as they are (nianshou5 on Discord).
var EffortAliases = map[string]string{"light": "low", "extra_high": "xhigh"}

// EffortLevel is the level of EffortRank's that e names: e itself, or the
// one a vendor's word for it is (EffortAliases).
func EffortLevel(e string) string {
	if l, ok := EffortAliases[strings.ToLower(e)]; ok {
		return l
	}
	return e
}

// NearestEffort is the level of levels nearest want in EffortRank's order,
// a tie going up, never "none" unless it is want; want itself when levels
// are none, hold it, or want is no level EffortRank knows. The gateway
// fits an effort to a model's levels by it on the way out (fitEffort), and
// Codex's catalog gives a model the effort set for new sessions by it
// (codexcat.ModelDefault), so the level a model starts at is the one it
// would be sent at. A level is placed by the one it names (EffortLevel),
// so low is a model's light, and a model's levels go in its own words.
func NearestEffort(want string, levels []string) string {
	at := slices.Index(EffortRank, EffortLevel(want))
	if len(levels) == 0 || at < 0 || slices.Contains(levels, want) {
		return want
	}
	best, dist := want, len(EffortRank)
	for _, l := range levels {
		i := slices.Index(EffortRank, EffortLevel(l))
		if i < 0 || l == "none" {
			continue
		}
		d := i - at
		if d < 0 {
			d = -d
		}
		if d < dist || d == dist && i > at {
			best, dist = l, d
		}
	}
	return best
}

// Efforts returns the reasoning levels a model supports, if known.
func Efforts(models []Model, id string) []string {
	for _, m := range models {
		if m.ID == id && len(m.Efforts) > 0 {
			return m.Efforts
		}
	}
	return nil
}
