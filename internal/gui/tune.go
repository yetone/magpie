package gui

// The Context tab's advice: for each agent, the settings that would have
// cost this user the fewest tokens over the period, worked out by
// replaying their own calls (internal/tune) against what the agent's
// config has now, and putting one in, or back, on their say.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/bits"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/tune"
)

type tuneAdvice struct {
	Knob    string            `json:"knob"`
	Model   string            `json:"model,omitempty"`
	Setting agent.TuneSetting `json:"setting"`
	Compact *tune.Compaction  `json:"compact,omitempty"`
	TTL     *tune.TTL         `json:"ttl,omitempty"`
	// Own is the model whose own Compact at (its provider's, or one set
	// on it) is where Codex runs now, over Long conversations: putting a
	// window in Long conversations doesn't move it (hoobnn on Discord: a
	// card said "In use" for 170K beside "Now 430K")
	Own *tuneOwn `json:"own,omitempty"`
	// Apart are the models of the range with a Compact at of their own
	// beside others Long conversations moves: a Use moves those others,
	// and these keep compacting where they did (hoobnn on Discord, 11-01)
	Apart []tuneOwn `json:"apart,omitempty"`
	// Async is Codex's background compaction at the advice, its foreground
	// limit kept as the backstop; nil where it can't help
	Async *tuneAsync `json:"async,omitempty"`
	// Few: a setting tune put in, or Claude Code's cache as it is here,
	// kept on the card with nothing to advise (too few calls in the
	// range), so its Undo, or its way back to 5 minutes, is still there
	Few bool `json:"few,omitempty"`
}

// tuneAsync is the advice as Codex's background compaction takes it: a
// share of the model's window (Percent), about Value tokens of Window.
// Held are the Codexes here too old for the share, or of no known version.
// App is whether the Codex app reads the config, whose own experiment can
// turn it off in its threads (agent.CodexAsyncApp).
type tuneAsync struct {
	Percent int                 `json:"percent"`
	Value   int                 `json:"value"`
	Window  int                 `json:"window"`
	Setting agent.TuneSetting   `json:"setting"`
	Held    []agent.CodexReader `json:"held,omitempty"`
	App     bool                `json:"app,omitempty"`
}

// codexAsyncAt is the advice r as a share of the window Codex's
// background compaction starts at: the fewest tokens (a compaction in the
// background keeps no one waiting, so the wait the advice weighs doesn't
// count), rounded down, so it starts no later than that. ok is false
// where it would start no sooner than the foreground does, at the lesser
// of the limit now and 90% of the window (codex-rs ModelInfo
// auto_compact_token_limit), and where the window isn't known.
func codexAsyncAt(r *tune.Compaction) (percent, value int, ok bool) {
	if r == nil || r.Window <= 0 {
		return 0, 0, false
	}
	v := r.Best
	if r.Cheapest > 0 && r.Facts.Took > 0 {
		v = r.Cheapest
	}
	percent = max(1, min(100, v*100/r.Window))
	value = r.Window * percent / 100
	fg := r.Window * 9 / 10
	if r.Current > 0 {
		fg = min(fg, r.Current)
	}
	return percent, value, value < fg
}

type tuneOwn struct {
	Model string `json:"model"`
	Value int    `json:"value"`
}

type tuneAgent struct {
	// Agent is the install's id, as /api/state has it: "claude", "codex",
	// or a WSL distro's Claude Code or Codex (claude@wsl:<distro>,
	// codex@wsl:<distro>), whose card reads and changes that distro's
	// settings (#7460, #8171, #8174: the card read and wrote Windows' files
	// for an agent run in WSL)
	Agent  string       `json:"agent"`
	Calls  int          `json:"calls"`
	Advice []tuneAdvice `json:"advice"`
}

type tuneTarget interface {
	TuneRead(knob, model string) (agent.TuneSetting, error)
	TuneKept() []agent.TuneKnob
	TuneApply(knob, model, value string) error
	TuneUndo(knob, model string) error
}

// tuneClaude is a Claude Code's settings as its card reads them: this
// computer's (hostClaude), or a WSL distro's (agent.ClaudeSettings).
type tuneClaude interface {
	tuneTarget
	TuneCacheHere() []agent.TuneKnob
	Tune1MDisabled() bool
}

// hostCodex is this computer's Codex, under home ("" for the user's).
type hostCodex string

func (h hostCodex) TuneRead(knob, model string) (agent.TuneSetting, error) {
	return agent.TuneRead(string(h), "codex", knob, model)
}
func (h hostCodex) TuneKept() []agent.TuneKnob { return agent.TuneKept(string(h), "codex") }
func (h hostCodex) TuneApply(knob, model, value string) error {
	return agent.TuneApply(string(h), "codex", knob, model, value)
}
func (h hostCodex) TuneUndo(knob, model string) error {
	return agent.TuneUndo(string(h), "codex", knob, model)
}
func (h hostCodex) TuneTakeOver() error { return agent.TuneTakeOver(string(h), "codex") }
func (h hostCodex) TuneAsyncHeld() []agent.CodexReader {
	return agent.CodexAsyncHeldHere(string(h))
}
func (h hostCodex) TuneAsyncApp() bool { return agent.CodexAsyncAppHere(string(h)) }

// hostClaude is this computer's Claude Code, under home ("" for the
// user's).
type hostClaude string

func (h hostClaude) TuneRead(knob, model string) (agent.TuneSetting, error) {
	return agent.TuneRead(string(h), "claude", knob, model)
}
func (h hostClaude) TuneKept() []agent.TuneKnob      { return agent.TuneKept(string(h), "claude") }
func (h hostClaude) TuneCacheHere() []agent.TuneKnob { return agent.TuneCacheHere(string(h)) }
func (h hostClaude) TuneApply(knob, model, value string) error {
	return agent.TuneApply(string(h), "claude", knob, model, value)
}
func (h hostClaude) TuneUndo(knob, model string) error {
	return agent.TuneUndo(string(h), "claude", knob, model)
}
func (h hostClaude) Tune1MDisabled() bool { return agent.Claude1MDisabled(string(h)) }

// tuneWSLClaudes are the Claude Codes in WSL distros running now; a var
// for tests.
var tuneWSLClaudes = agent.TuneWSLClaudes

// tuneWSLCodexes are the Codex installs in WSL distros running now.
var tuneWSLCodexes = agent.TuneWSLCodexes

// tuneClaudeHere says Claude Code is installed on this computer (agent.
// ClaudeHere); a var for tests.
var tuneClaudeHere = agent.ClaudeHere

// tuneCallsKey is the agent a file's calls are advised under: a WSL
// distro's Claude Code or Codex by its own id, apart from this computer's.
func tuneCallsKey(agentID, wsl string) string {
	if wsl != "" && (agentID == "claude" || agentID == "codex") {
		return agentID + "@wsl:" + wsl
	}
	return agentID
}

type tuneState struct {
	Days   int         `json:"days"`
	Agents []tuneAgent `json:"agents"`
	// Gateway: in gateway mode the agents are on other computers, and
	// their session files and settings aren't here to replay or change
	// (linkaww on Discord: a Docker magpie's Claude Code card said 0
	// calls beside the requests it routed); the page leaves the card out
	Gateway bool `json:"gateway,omitempty"`
}

// tuneOf works the advice out of the calls the agents' files hold.
func tuneOf(cs []sessions.Call, days int, home string) tuneState {
	of := map[string][]tune.Call{}
	for i := range cs {
		if a := cs[i].Agent; a == "claude" || a == "codex" {
			if c, ok := tune.FromCall(&cs[i]); ok {
				of[a] = append(of[a], c)
			}
		}
	}
	by := map[string]tune.Calls{}
	for a, c := range of {
		by[a] = tune.Calls{c}
	}
	return adviseOf(by, days, home)
}

type tuneInstall struct {
	key    string
	target tuneTarget
}

// tuneInstalls is each Codex and Claude Code that may have calls or a
// setting of its own: this computer's, then the WSL distros' (#7460,
// #8171, #8174).
func tuneInstalls(home string) []tuneInstall {
	out := []tuneInstall{
		{key: "claude", target: hostClaude(home)},
	}
	for _, w := range tuneWSLClaudes() {
		out = append(out, tuneInstall{key: w.ID, target: w.Settings})
	}
	out = append(out, tuneInstall{key: "codex", target: hostCodex(home)})
	for _, w := range tuneWSLCodexes() {
		out = append(out, tuneInstall{key: w.ID, target: w})
	}
	return out
}

// tuneTargetFor is the running install the Context card names: this
// computer's Claude Code or Codex, or either in a WSL distro.
func tuneTargetFor(id string) (tuneTarget, error) {
	switch id {
	case "claude":
		return hostClaude(""), nil
	case "codex":
		return hostCodex(""), nil
	}
	for _, w := range tuneWSLClaudes() {
		if w.ID == id {
			return w.Settings, nil
		}
	}
	for _, w := range tuneWSLCodexes() {
		if w.ID == id {
			return w, nil
		}
	}
	return nil, fmt.Errorf("%s is not a running Claude Code or Codex install", id)
}

// adviseOf is tuneOf from each agent's calls made tune's already.
func adviseOf(by map[string]tune.Calls, days int, home string) tuneState {
	out := tuneState{Days: days, Agents: []tuneAgent{}}
	weigh := pricedWeights(settings.Load())
	// each Claude Code and Codex its own card. A WSL distro's reads and
	// changes its own files (#7460, #8171, #8174).
	installs := tuneInstalls(home)
	hasWSLClaude := slices.ContainsFunc(installs, func(in tuneInstall) bool {
		return strings.HasPrefix(in.key, "claude@wsl:")
	})
	for _, in := range installs {
		calls := by[in.key]
		claude, hasClaude := in.target.(tuneClaude)
		kept := in.target.TuneKept()
		if hasClaude {
			// the cache this Claude Code keeps, with or without calls
			// read here, its way back to 5 minutes with it
			here := claude.TuneCacheHere()
			if in.key == "claude" && calls.Len() == 0 && (hasWSLClaude || !tuneClaudeHere(home)) {
				// this computer's with no calls, beside a WSL distro's or
				// with no Claude Code installed here: a cache nothing set
				// here is no Claude Code of this computer's, only a folder
				// (#8171: Windows' 5 minutes beside the distro's 1 hour,
				// for a Claude Code run in WSL only; #8114: a ~/.claude
				// holding only the Library's files, with no Claude Code at
				// all); one set here, or magpie's, keeps its row
				here = slices.DeleteFunc(here, func(k agent.TuneKnob) bool {
					return k.Setting.Value == "" && !k.Setting.Ours && k.Setting.Locked == ""
				})
			}
			for _, k := range kept {
				if !slices.ContainsFunc(here, func(o agent.TuneKnob) bool { return o.Knob == k.Knob && o.Model == k.Model }) {
					here = append(here, k)
				}
			}
			kept = here
		}
		if calls.Len() == 0 && len(kept) == 0 {
			continue
		}
		ta := tuneAgent{Agent: in.key, Calls: calls.Len(), Advice: []tuneAdvice{}}
		switch {
		case hasClaude:
			models := map[tune.Name]*tuneModel{}
			for _, r := range calls {
				var tm *tuneModel
				for i := range r {
					c := &r[i]
					if i == 0 || c.Model != r[i-1].Model {
						if tm = models[c.Model]; tm == nil {
							tm = &tuneModel{}
							models[c.Model] = tm
						}
					}
					tm.most, tm.long = max(tm.most, int(c.Prompt)), tm.long || c.Long
				}
			}
			for name, tm := range models {
				m := name.String()
				s, err := claude.TuneRead(agent.TuneCompact, m)
				if err != nil {
					continue
				}
				// Claude Code (v2.1.334+) gives native 1M models (Fable,
				// Sonnet 5+, Haiku 5.5+, Opus 4.7+) a 1M window by default
				// and auto-compacts near 400K unless CLAUDE_CODE_DISABLE_1M_CONTEXT
				// caps them to 200K (royce on Discord). Older models (Opus/
				// Sonnet 4.6) reach 1M only with [1m] or prompts seen past 200K.
				const claudeAuto1MCompact = 400000
				disable1M := claude.Tune1MDisabled()
				window, def := 200000, 0
				if agent.ClaudeNative1M(m) && !disable1M {
					window = 1000000
					def = claudeAuto1MCompact
				}
				if tm.most > 200000 || (tm.long && !disable1M) {
					window = 1000000
				}
				if def > 0 && tm.most > def {
					// Observed prompts already went past 400K without compacting
					// (e.g. Claude Code < v2.1.334, resumed >400K session, or
					// raised window): don't report 400K as Now.
					def = 0
				}
				cur, _ := strconv.Atoi(s.Value)
				o := tune.CompactOpts{Min: 100000, Max: 1000000, Step: 10000, Reserve: 33000, Window: window, Current: cur, Default: def, Weigh: weigh}
				mc := calls.Of(func(c *tune.Call) bool { return c.Model == name })
				if r := tune.Compact(mc, o); r != nil {
					ta.Advice = append(ta.Advice, tuneAdvice{Knob: agent.TuneCompact, Model: m, Setting: s, Compact: r})
				}
			}
			sort.SliceStable(ta.Advice, func(i, j int) bool {
				return ta.Advice[i].Compact.Facts.Calls > ta.Advice[j].Compact.Facts.Calls
			})
			for _, k := range []struct {
				knob string
				sub  bool
			}{{agent.TuneCache, false}, {agent.TuneSubCache, true}} {
				s, err := claude.TuneRead(k.knob, "")
				if err != nil {
					continue
				}
				part := calls.Of(func(c *tune.Call) bool { return c.Sub == k.sub })
				if r := tune.CacheTTL(part, s.Value, weigh); r != nil {
					ta.Advice = append(ta.Advice, tuneAdvice{Knob: k.knob, Setting: s, TTL: r})
				}
			}
		default:
			s, err := in.target.TuneRead(agent.TuneCompact, "")
			if err != nil {
				continue
			}
			st := settings.Load().ForAgent("codex")
			window, told, own, apart := codexWindow(calls, st, provider.Catalog(), provider.GroupFinder())
			// Long conversations' value is the setting; where Codex runs
			// now is that as magpie tells it for these models (their
			// windows, a provider's own Compact at)
			cur, _ := strconv.Atoi(s.Value)
			if cur == 0 || s.Source == agent.TuneLong {
				cur = told
			}
			// a value the user chose is never past the last one offered
			o := tune.CompactOpts{Min: 50000, Max: max(1000000, window, cur, st.CompactAt), Step: 10000, Window: window, Current: cur, Weigh: weigh}
			if r := tune.Compact(calls, o); r != nil {
				ad := tuneAdvice{Knob: agent.TuneCompact, Setting: s, Compact: r}
				if own != "" && s.Source == agent.TuneLong && r.Current == told {
					ad.Own = &tuneOwn{Model: own, Value: told}
				}
				if s.Source == agent.TuneLong {
					ad.Apart = apart
				}
				if pct, v, ok := codexAsyncAt(r); ok {
					as, _ := in.target.TuneRead(agent.TuneAsync, "")
					var held []agent.CodexReader
					if h, ok := in.target.(interface{ TuneAsyncHeld() []agent.CodexReader }); ok {
						held = h.TuneAsyncHeld()
					}
					ad.Async = &tuneAsync{Percent: pct, Value: v, Window: r.Window, Setting: as, Held: held}
					if h, ok := in.target.(interface{ TuneAsyncApp() bool }); ok {
						ad.Async.App = h.TuneAsyncApp()
					}
				}
				ta.Advice = append(ta.Advice, ad)
			}
		}
		// what tune put in stays on the card, Undo with it, when the range
		// has too few calls to advise on it (linkaww on Discord), and so
		// does Claude Code's cache as it is here
		for _, k := range kept {
			if !slices.ContainsFunc(ta.Advice, func(a tuneAdvice) bool { return a.Knob == k.Knob && a.Model == k.Model }) {
				ta.Advice = append(ta.Advice, tuneAdvice{Knob: k.Knob, Model: k.Model, Setting: k.Setting, Few: true})
			}
		}
		out.Agents = append(out.Agents, ta)
	}
	return out
}

// pricedWeights weighs a model's calls at what magpie bills them where the
// agent asked for a model magpie wrote into its config (provider/model, as
// Claude Code is given it, dashed): the price of the provider it resolves
// to, as the usage pages count it, so a Claude model on Copilot has its
// hour at the 5-minute write Copilot bills and one on Anthropic at 2× input
// (#3435). By its name alone a provider/model id was weighed as no Claude
// model, its hour costing what a 5-minute write does. A model the agent
// named itself never went through magpie and is weighed at its maker's list
// (tune.WeightsFor), as is one magpie has no cache price for.
func pricedWeights(st settings.Settings) tune.Weigh {
	memo := map[string]tune.Weights{}
	return func(model string) tune.Weights {
		if w, ok := memo[model]; ok {
			return w
		}
		w := tune.WeightsFor(model)
		if strings.Contains(model, "/") {
			if p, m, ok := provider.Resolve(provider.ClaudeRead(model)); ok {
				if pr, ok := provider.EffectivePriceIn(&st, p.ID, m); ok && pr.Input > 0 && pr.Output > 0 && pr.CacheRead > 0 && pr.CacheWrite > 0 {
					w = tune.Weights{Read: pr.CacheRead / pr.Input, Write: pr.CacheWrite / pr.Input,
						Write1h: pr.OneHour() / pr.Input, Out: pr.Output / pr.Input}
				}
			}
		}
		memo[model] = w
		return w
	}
}

// codexWindow is the window Codex runs the calls' models to, and where
// magpie has it compact them when its config.toml says nothing (told: the
// largest of the models Long conversations moves, 0 when magpie tells it
// none). A model outside the catalog, or one whose window magpie doesn't
// know, leaves told to the others: it once made told 0 for the whole
// range, so "Now" was guessed from the prompts instead, and the same
// setting read 380K over 7 days and 430K today (hoobnn on Discord).
//
// A model with a Compact at of its own (provider.CompactSetIn, on it or
// its provider) compacts there whatever Long conversations says, so it
// isn't in told while another model is: over 7 days such a model's 430K
// was "Now", a Use moved every other model to the advice, and the card
// still read 430K (hoobnn, 11-01). Those models are apart, each with
// where it compacts. Only when every model of the range has one is told
// the largest of theirs, and own the model it comes from: no Use moves
// it. A window the user typed is not one of these: it gives way to a size
// tune puts in Long conversations (CompactFor's rule).
//
// A model of magpie's catalog has the window it is listed with, one the
// user typed or the vendor's, and is told the threshold the user set on
// it, else Settings › Long conversations (provider.CompactFor, as
// codexcat writes it). One whose window magpie doesn't know caps nothing
// (window 0): the largest prompt it had been sent was taken for its
// window, and a 1M model set to compact at 750K was offered no more than
// 412K (zhemu on Discord). Codex's own models, outside magpie's catalog,
// run to the window Codex's catalog gives them (codexcat.OwnWindow, 272K
// when it has none) or the largest prompt seen.
func codexWindow(calls tune.Calls, st settings.Settings, entries []provider.Entry, find func(string) (provider.Group, []provider.Member, bool)) (window, told int, own string, apart []tuneOwn) {
	byID := make(map[string]provider.Entry, len(entries))
	for _, e := range entries {
		byID[strings.ToLower(e.ID)] = e
	}
	peak := map[tune.Name]int{}
	for _, r := range calls {
		for i := range r {
			peak[r[i].Model] = max(peak[r[i].Model], int(r[i].Prompt))
		}
	}
	unknown, moved, held := false, false, 0
	for name, p := range peak {
		m := name.String()
		e, ok := byID[strings.TrimPrefix(m, "magpie/")]
		switch {
		case !ok:
			// Codex's own model: the window its catalog gives it (GPT-6.1
			// Terra's 500K), else 272K
			window = max(window, cmp.Or(codexcat.OwnWindow(m), 272000), p)
		case e.Context <= 0:
			unknown = true
		default:
			window = max(window, e.Context, p)
			if n := provider.CompactSetIn(&st, e.ID, find); n > 0 {
				at := min(e.Context, n)
				apart = append(apart, tuneOwn{Model: e.ID, Value: at})
				held = max(held, at)
				continue
			}
			at := codexcat.Working(st, e.ID, e.Context)
			if n := provider.CompactFor(&st, e, find); n > 0 {
				at = min(e.Context, n)
			}
			told, moved = max(told, at), true
		}
	}
	// the same models, in the same order, in every read
	slices.SortFunc(apart, func(a, b tuneOwn) int {
		if a.Value != b.Value {
			return b.Value - a.Value
		}
		return strings.Compare(a.Model, b.Model)
	})
	if !moved && len(apart) > 0 {
		told, own, apart = held, apart[0].Model, nil
	}
	if unknown {
		window = 0
	}
	return window, told, own, apart
}

func tuneRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tune", func(rw http.ResponseWriter, r *http.Request) {
		days, _ := strconv.Atoi(r.URL.Query().Get("days"))
		if days <= 0 || days > 30 {
			days = 7
		}
		if ownSessionsOff() {
			writeJSON(rw, tuneState{Days: days, Agents: []tuneAgent{}, Gateway: true})
			return
		}
		writeJSON(rw, tuneFor(days))
	})
	// what Tuned for you changes is this computer's agents' settings,
	// which in gateway mode serve none of the requests it was shown for
	gatewayRefused := func(rw http.ResponseWriter) bool {
		if !ownSessionsOff() {
			return false
		}
		http.Error(rw, "gateway mode: the agents are on other computers; tune them there", http.StatusConflict)
		return true
	}
	type change struct {
		Agent, Knob, Model, Value string
	}
	mux.HandleFunc("POST /api/tune/apply", func(rw http.ResponseWriter, r *http.Request) {
		if gatewayRefused(rw) {
			return
		}
		var in change
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		s, err := tuneChange(in.Agent, in.Knob, in.Model, func(t tuneTarget) error {
			return t.TuneApply(in.Knob, in.Model, in.Value)
		})
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, s)
	})
	// Claude Code's prompt cache picked in its settings: "5m", "1h", or ""
	// for Claude Code's own default (agent.ClaudeCacheSet)
	mux.HandleFunc("GET /api/settings/claude-options/{id}", func(rw http.ResponseWriter, r *http.Request) {
		options, err := claudeOptionsFor(r.PathValue("id"))
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, claudeOptionsState(options))
	})
	mux.HandleFunc("POST /api/settings/claude-cache", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Agent, Knob, Value string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Agent != "" {
			changeClaudeOptions(rw, in.Agent, func(options *agent.ClaudeSettings) error {
				return options.SetCache(in.Knob, in.Value)
			})
			return
		}
		if err := agent.ClaudeCacheSet("", in.Knob, in.Value); err != nil {
			fail(rw, err)
			return
		}
		tuneForget()
		writeJSON(rw, settingsState())
	})
	// Claude Code's commit trailer (Co-Authored-By) on or off
	// (agent.ClaudeAttributionSet; 9_bishi on X)
	mux.HandleFunc("POST /api/settings/claude-attribution", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string
			On    bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Agent != "" {
			changeClaudeOptions(rw, in.Agent, func(options *agent.ClaudeSettings) error {
				return options.SetAttribution(in.On)
			})
			return
		}
		if err := agent.ClaudeAttributionSet("", in.On); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	// what Codex's config.toml sets before magpie, taken over on the
	// user's click (agent.TuneTakeOver): Undo puts it back
	mux.HandleFunc("POST /api/tune/takeover", func(rw http.ResponseWriter, r *http.Request) {
		if gatewayRefused(rw) {
			return
		}
		var in change
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		t, err := tuneTargetFor(in.Agent)
		if err != nil {
			fail(rw, err)
			return
		}
		takeover, ok := t.(interface{ TuneTakeOver() error })
		if !ok {
			fail(rw, fmt.Errorf("%s has nothing in its config that magpie can take over", in.Agent))
			return
		}
		if err := takeover.TuneTakeOver(); err != nil {
			fail(rw, err)
			return
		}
		tuneForget()
		knob := in.Knob
		if knob == "" {
			knob = agent.TuneCompact
		}
		s, _ := t.TuneRead(knob, "")
		writeJSON(rw, s)
	})
	mux.HandleFunc("POST /api/tune/undo", func(rw http.ResponseWriter, r *http.Request) {
		if gatewayRefused(rw) {
			return
		}
		var in change
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		s, err := tuneChange(in.Agent, in.Knob, in.Model, func(t tuneTarget) error {
			return t.TuneUndo(in.Knob, in.Model)
		})
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, s)
	})
}

// tuneChange makes a change of the card's to the install it names, and
// reads the setting back through that same install.
func tuneChange(id, knob, model string, change func(tuneTarget) error) (agent.TuneSetting, error) {
	t, err := tuneTargetFor(id)
	if err != nil {
		return agent.TuneSetting{}, err
	}
	if err := change(t); err != nil {
		return agent.TuneSetting{}, err
	}
	tuneForget()
	return t.TuneRead(knob, model)
}

// tuneKept is what tune has read of the Claude Code and Codex files: each
// file's calls made tune's, by the size and time it had. The Context tab
// asks for the advice at every refresh, 5s by default, and each ask read
// every session file of the range whole into sessions.Call (300k calls
// were ~500 MB at once, a second of CPU each time): a small server went
// down with the tab open (Yayoi_no_yume on X). Now a file is read again
// only when it changed, one at a time, and what is kept of a call is
// tune's 40 bytes and its message's 8.
var tuneKept = struct {
	sync.Mutex
	files map[string]tuneFile
}{files: map[string]tuneFile{}}

type tuneFile struct {
	size  int64
	mod   time.Time
	agent string // tuneCallsKey's
	calls []tune.Call
	// msgs is each of calls' message, hashed, 0 for one that names none;
	// failed is those of the calls tune leaves out
	msgs, failed []uint64
}

// tuneModel is what a model's calls say of the window it is run to.
type tuneModel struct {
	most int  // its longest prompt
	long bool // one was asked for with [1m]
}

// msgSet is a set of message hashes, none of them 0: a table of as many
// again free as taken, made once for all it will hold.
type msgSet []uint64

func newMsgSet(n int) msgSet { return make(msgSet, 1<<bits.Len(uint(2*n))) }

func (s msgSet) slot(m uint64) *uint64 {
	// msgHash sets the lowest bit of each
	for i := m >> 1; ; i++ {
		if p := &s[i&uint64(len(s)-1)]; *p == m || *p == 0 {
			return p
		}
	}
}

func (s msgSet) has(m uint64) bool { return *s.slot(m) == m }
func (s msgSet) add(m uint64)      { *s.slot(m) = m }

// tuneAnswer is the advice last given. Working it out goes over every
// call of the range, a week's 300k of them half a second of CPU and a few
// hundred MB at once, too much for each refresh of the Usage page (5s): it
// stands for ctxAgain, and a setting tune changes lets it go at once.
var tuneAnswer struct {
	sync.Mutex
	days int
	at   time.Time
	out  tuneState
}

// tuneFor is the advice over the last days.
func tuneFor(days int) tuneState {
	tuneAnswer.Lock()
	defer tuneAnswer.Unlock()
	if tuneAnswer.days == days && time.Since(tuneAnswer.at) < ctxAgain {
		return tuneAnswer.out
	}
	out := adviseOf(tuneCallsSince(time.Now().AddDate(0, 0, -days)), days, "")
	tuneAnswer.days, tuneAnswer.at, tuneAnswer.out = days, time.Now(), out
	return out
}

func tuneForget() {
	tuneAnswer.Lock()
	tuneAnswer.at = time.Time{}
	tuneAnswer.Unlock()
}

// tuneRead, in tests, is told each file tune reads.
var tuneRead func(path string)

func msgHash(s string) uint64 {
	if s == "" {
		return 0
	}
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64() | 1
}

// tuneCallsSince is each agent's calls since, as sessions.Calls has them:
// a message a resumed Claude Code session copied is the earlier file's.
// A WSL distro's Claude Code's are under its own id (tuneCallsKey).
func tuneCallsSince(since time.Time) map[string]tune.Calls {
	var srcs []sessions.CallSource
	for _, s := range sessions.CallSources() {
		if (s.Agent == "claude" || s.Agent == "codex") && !s.Modified.Before(since) {
			srcs = append(srcs, s)
		}
	}
	// earlier files own messages copied into a resumed Claude session
	sort.Slice(srcs, func(i, j int) bool {
		if !srcs[i].Modified.Equal(srcs[j].Modified) {
			return srcs[i].Modified.Before(srcs[j].Modified)
		}
		return srcs[i].Path < srcs[j].Path
	})
	tuneKept.Lock()
	defer tuneKept.Unlock()
	on := make(map[string]bool, len(srcs))
	for _, s := range srcs {
		on[s.Path] = true
		key := tuneCallsKey(s.Agent, s.WSL)
		if f, ok := tuneKept.files[s.Path]; ok && f.size == s.Size && f.mod.Equal(s.Modified) && f.agent == key {
			continue
		}
		if tuneRead != nil {
			tuneRead(s.Path)
		}
		f := tuneFile{size: s.Size, mod: s.Modified, agent: key}
		cs := sessions.ReadCallSource(s)
		f.calls, f.msgs = make([]tune.Call, 0, len(cs)), make([]uint64, 0, len(cs))
		for i := range cs {
			m := msgHash(cs[i].Msg)
			if c, ok := tune.FromCall(&cs[i]); ok {
				f.calls, f.msgs = append(f.calls, c), append(f.msgs, m)
			} else if m != 0 {
				f.failed = append(f.failed, m)
			}
		}
		f.calls, f.msgs = slices.Clip(f.calls), slices.Clip(f.msgs)
		tuneKept.files[s.Path] = f
	}
	for p := range tuneKept.files {
		if !on[p] {
			delete(tuneKept.files, p)
		}
	}
	n := 0
	for _, s := range srcs {
		f := tuneKept.files[s.Path]
		n += len(f.msgs) + len(f.failed)
	}
	from, seen, by := tune.Nanos(since), newMsgSet(n), map[string]tune.Calls{}
	for _, s := range srcs {
		f := tuneKept.files[s.Path]
		// the calls the range counts, as the parts of the file's between
		// those it doesn't: nothing is copied, and a file is written over
		// by a new one, never in place
		run := -1
		for i, m := range f.msgs {
			switch on := f.calls[i].At >= from && (m == 0 || !seen.has(m)); {
			case on && run < 0:
				run = i
			case !on && run >= 0:
				by[f.agent], run = append(by[f.agent], f.calls[run:i:i]), -1
			}
		}
		if run >= 0 {
			by[f.agent] = append(by[f.agent], f.calls[run:])
		}
		for _, ms := range [2][]uint64{f.msgs, f.failed} {
			for _, m := range ms {
				if m != 0 {
					seen.add(m)
				}
			}
		}
	}
	return by
}

// claudeCacheJSON is one of Claude Code's prompt-cache lifetimes: its
// knob (agent.TuneCache, agent.TuneSubCache), the value it runs at ("" for
// Claude Code's own default), and the variable that sets it, when one does.
type claudeCacheJSON struct {
	Knob   string `json:"knob"`
	Value  string `json:"value,omitempty"`
	Locked string `json:"locked,omitempty"`
}

func claudeCacheState() []claudeCacheJSON {
	return claudeCacheValues(func(knob string) (agent.TuneSetting, error) {
		return agent.TuneRead("", "claude", knob, "")
	})
}

func claudeCacheValues(read func(string) (agent.TuneSetting, error)) []claudeCacheJSON {
	var out []claudeCacheJSON
	for _, knob := range []string{agent.TuneCache, agent.TuneSubCache} {
		s, err := read(knob)
		if err != nil {
			continue
		}
		out = append(out, claudeCacheJSON{Knob: knob, Value: s.Value, Locked: s.Locked})
	}
	return out
}

type claudeOptionsJSON struct {
	Cache       []claudeCacheJSON `json:"claudeCache"`
	Attribution string            `json:"claudeAttribution"`
}

func claudeOptionsState(options *agent.ClaudeSettings) claudeOptionsJSON {
	return claudeOptionsJSON{Cache: claudeCacheValues(options.Cache), Attribution: options.Attribution()}
}

func claudeOptionsFor(id string) (*agent.ClaudeSettings, error) {
	selected, err := agentNamed(id)
	if err != nil {
		return nil, err
	}
	if selected.ID != id {
		return nil, fmt.Errorf("unknown agent %q", id)
	}
	return selected.ClaudeSettings()
}

func changeClaudeOptions(rw http.ResponseWriter, id string, change func(*agent.ClaudeSettings) error) {
	options, err := claudeOptionsFor(id)
	if err == nil {
		err = change(options)
	}
	if err != nil {
		fail(rw, err)
		return
	}
	// the Context tab's cards show every Claude Code's cache, a WSL
	// distro's too (#7460)
	tuneForget()
	writeJSON(rw, claudeOptionsState(options))
}
