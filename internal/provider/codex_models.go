package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/lazy"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// codexClientVersion is the oldest Codex CLI version the models list is
// asked for and requests say they are: npm's latest @openai/codex on
// 2026-11-18. The list leaves out models newer than the client asking
// (each entry's minimal_client_version): GPT-6.2 Sol and Astra need
// 0.166.0, and at the 0.159.0 this was before, a user with no newer Codex
// CLI never saw them (zzstar101 and m0eaki on X). A fixed version goes
// stale as Codex releases, so npm's latest counts too (codexPublished).
const codexClientVersion = "0.169.1"

// codexModels asks the ChatGPT backend which Codex models the account's own
// plan has — a Free account lists fewer than a Plus or Pro one, and one it
// doesn't have fails with a 400. It is the list Codex CLI keeps in
// models_cache.json, but that one is of whichever account Codex CLI last
// asked with, if it ran at all.
func codexModels(ctx context.Context, sign func(context.Context, *http.Request, []byte) error) ([]catalog.Model, error) {
	l, err := codexModelsAsked(ctx, sign)
	return l.models, err
}

// codexList is a ChatGPT account's list as it was fetched: its models, the
// slugs it marks hidden (parseCodexHidden), and the client version it was
// asked for: the backend lists a model only to a client new enough for it,
// so a list is kept with it (codexListBehind).
type codexList struct {
	models []catalog.Model
	hidden []string
	asked  string
}

// save keeps the list as user's own.
func (l codexList) save(user string) {
	catalog.SaveLiveHiding(accountModels("codex", user), CodexBase, l.asked, l.models, l.hidden)
}

// codexModelsAsked is codexModels, with all codexList keeps of the answer.
func codexModelsAsked(ctx context.Context, sign func(context.Context, *http.Request, []byte) error) (codexList, error) {
	l := codexList{asked: codexVersion()}
	b, err := codexModelsAt(ctx, sign, l.asked)
	if err != nil {
		return l, err
	}
	if l.models, l.hidden = parseCodexModels(b), parseCodexHidden(b); len(l.models) == 0 {
		return l, errors.New("ChatGPT listed no Codex models")
	}
	return l, nil
}

func codexModelsAt(ctx context.Context, sign func(context.Context, *http.Request, []byte) error, ver string) ([]byte, error) {
	u := CodexBase + "/models?client_version=" + url.QueryEscape(ver)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if err := sign(ctx, req, nil); err != nil {
		return nil, err
	}
	resp, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ChatGPT models: %s", resp.Status)
	}
	saveCodexPrompts(b)
	return b, nil
}

// CodexLiveList is the ChatGPT backend's model list for the account Codex
// is signed in to now, as the backend sends it: its entries, their
// base_instructions among them, untouched. magpie writes it for the Codex
// app beside the sign-in (agent.CodexDesktopList), whose picker shows only
// the models a flag of OpenAI's names unless Codex reads its list from a
// file. An error when Codex is not signed in to ChatGPT, the backend
// doesn't answer 200, or its answer lists no model: never an empty list.
// CodexListRevoked tells one that is the backend calling the sign-in
// revoked.
func CodexLiveList(ctx context.Context) ([]byte, error) {
	home, _ := os.UserHomeDir()
	p, ok := codexAccount(home)
	// a saved account served in Codex's place (codexStandIn) isn't one
	// Codex is signed in to
	if !ok || p.Account == nil || p.Account.sign == nil || p.Account.standIn {
		return nil, errors.New("Codex is not signed in to ChatGPT")
	}
	ctx = ViaSignedIn(ctx, "codex")
	u := CodexBase + "/models?client_version=" + url.QueryEscape(codexVersion())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if err := p.Account.sign(ctx, req, nil); err != nil {
		return nil, err
	}
	resp, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		// what it said, for CodexListRevoked
		return nil, fmt.Errorf("ChatGPT models: %w", &accountStatusError{status: resp.StatusCode, body: b[:min(len(b), 64<<10)]})
	}
	var list struct {
		Models []json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("ChatGPT models: %w", err)
	}
	if len(list.Models) == 0 {
		return nil, errors.New("ChatGPT listed no Codex models")
	}
	return b, nil
}

// CodexClientVersion is the Codex client version the backend's model
// list is asked for now (codexVersion): a list asked for an older one may
// lack a model the backend lists only to a newer client.
func CodexClientVersion() string { return codexVersion() }

// CodexVersionBehind says a list asked for Codex version asked is behind
// now, the version magpie asks as (CodexClientVersion), or its version
// isn't known (codexListBehind).
func CodexVersionBehind(asked, now string) bool {
	return asked == "" || asked != now && newerVersion(asked, now) != asked
}

var codexVersionCache struct {
	sync.Mutex
	v  string
	at time.Time
}

// codexVersion is the client version the models list is asked for: the
// newest of the Codex CLI installed, the codex the Codex app and the
// editor extensions carry (CodexAppVersions), the one Codex CLI last
// asked with, a Codex seen through the gateway, npm's latest
// (codexPublished) and codexClientVersion. The list leaves out models
// newer than the client asking, and Codex CLI's models_cache.json keeps
// the version it was written with until Codex next asks — after an update
// that brought new models (0.155 GPT-6 Luna and Sol), asking with it
// would leave them out. The Codex app runs ahead of npm's latest: ChatGPT
// 26.1209 carries codex 0.177.0-alpha.2.1 and asks as 0.177.0 (codex-rs
// client_version_to_whole), and the backend lists GPT-6.3 Astra
// (minimal_client_version 0.177.0) to it, while npm's latest was 0.176.1;
// magpie asked as 0.176.1, and the list it named for the app had no
// Astra until a turn through the gateway told it the app's version
// (Fawsxie on X).
func codexVersion() string {
	codexVersionCache.Lock()
	defer codexVersionCache.Unlock()
	if time.Since(codexVersionCache.at) >= 10*time.Minute {
		v := codexClientVersion
		newer := func(c string) {
			if c = claudeSemverRE.FindString(c); c != "" && compareClaudeVersion(c, v) > 0 {
				v = c
			}
		}
		var c struct {
			ClientVersion string `json:"client_version"`
		}
		if b, err := os.ReadFile(catalog.CodexModelsCache()); err == nil && json.Unmarshal(b, &c) == nil {
			newer(c.ClientVersion)
		}
		if exe := codexExecutable(); exe != "" {
			// "codex-cli 0.155.1"; read from its npm package, and not run
			// again once it failed (#864: macOS's malware alert each time)
			newer(codexCLIVersion(exe))
		}
		if CodexAppVersions != nil {
			for _, c := range CodexAppVersions() {
				newer(c)
			}
		}
		codexVersionCache.v, codexVersionCache.at = v, time.Now()
	}
	return newerVersion(newerVersion(codexVersionCache.v, codexSeen.get()), codexPublished())
}

// CodexAppVersions are the versions of the codex the Codex app and the
// editors' OpenAI extension carry on this machine ("0.177.0-alpha.2.1"),
// set by agent; nil reads none.
var CodexAppVersions func() []string

// codexNpmLatest is the @openai/codex the npm registry in use names as
// latest, the release its installs and `npm i -g @openai/codex` get: the
// registry set in magpie or in the user's setup, npm's own only when none
// is (plugin.NPMLatest, #8233); a var so tests can serve one.
var codexNpmLatest = func(ctx context.Context) (string, error) {
	return plugin.NPMLatest(ctx, "@openai/codex")
}

// codexAskInTests is whether a test binary asks it: never, unless a test
// serves one.
var codexAskInTests = false

// codexPublishedEvery is how often npm is asked again.
const codexPublishedEvery = 6 * time.Hour

var codexPublishedCache struct {
	sync.Mutex
	v      string    // the latest read, "" before one is
	at     time.Time // when it was last asked
	asking bool
}

// codexPublished is npm's latest Codex CLI as last read, "" before it is:
// asked in the background at most every codexPublishedEvery, of the
// registry in use (its mirror first with the 「国内镜像」 switch, when it is
// npm's own), and never from a test binary unless a test serves one
// (codexAskInTests).
func codexPublished() string {
	codexPublishedCache.Lock()
	defer codexPublishedCache.Unlock()
	v := codexPublishedCache.v
	if codexPublishedCache.asking || time.Since(codexPublishedCache.at) < codexPublishedEvery || testing.Testing() && !codexAskInTests {
		return v
	}
	codexPublishedCache.asking = true
	go func() {
		found := codexAskPublished()
		codexPublishedCache.Lock()
		if found != "" {
			codexPublishedCache.v = found
		}
		codexPublishedCache.at, codexPublishedCache.asking = time.Now(), false
		codexPublishedCache.Unlock()
	}()
	return v
}

var codexReleaseRe = lazyre.New(`^\d{1,4}\.\d{1,4}\.\d{1,6}$`)

// codexAskPublished is the version the registry says is latest, or ""
// when it can't be read or isn't a release version (an alpha is never
// named: the backend's lists and requests are a release's). A registry
// of the user's that doesn't answer leaves it unread; npm's own is not
// asked in its place.
func codexAskPublished() string {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	v, err := codexNpmLatest(ctx)
	if err != nil || !codexReleaseRe.MatchString(v) {
		return ""
	}
	return v
}

// codexCLIVersion is what the codex CLI at exe says its version is; a var
// so tests can fake it.
var codexCLIVersion = proc.Version

// newerVersion is the later of two versions, a when b isn't one, or isn't
// one of a release's shape: b may be what a request says of its client, and
// what is kept of it goes in the headers of every request after it.
func newerVersion(a, b string) string {
	if b = claudeSemverRE.FindString(b); codexReleaseRe.MatchString(b) && (a == "" || compareClaudeVersion(b, a) > 0) {
		return b
	}
	return a
}

// codexSeen is the newest version a Codex client that came through the
// gateway said it was. Codex CLI is often out of magpie's reach — installed
// where a desktop app's PATH doesn't go, its models_cache.json written by
// the version before an update — and the backend serves a model only to a
// client new enough for it: signed by the pool as an older Codex, a model
// Codex CLI reaches on its own answers 400 "The 'gpt-6.1-sol' model is not
// supported when using Codex with a ChatGPT account".
var codexSeen seenVersion

type seenVersion struct {
	sync.Mutex
	v string
}

func (s *seenVersion) get() string {
	s.Lock()
	defer s.Unlock()
	return s.v
}

func (s *seenVersion) saw(v string) {
	s.Lock()
	s.v = newerVersion(s.v, v)
	s.Unlock()
}

// SawCodexClient notes the version a Codex client's request says it is —
// its `version` header, else the one in its User-Agent (codex_cli_rs/0.159.0,
// Codex Desktop/0.159.0) — when the request is Codex's (it names an
// originator, or its User-Agent is codex_…), and what the Codex app says
// of itself (codexAppSeen).
func SawCodexClient(h http.Header) {
	ua := h.Get("User-Agent")
	if h.Get("originator") == "" && !strings.HasPrefix(strings.ToLower(ua), "codex") {
		return
	}
	if m := codexBuildRe.FindStringSubmatch(ua); m != nil && codexVersionRe.MatchString(m[1]) {
		codexAppSeen.saw(m[1], m[2])
	}
	v := claudeSemverRE.FindString(h.Get("version"))
	if v == "" {
		if _, rest, ok := strings.Cut(ua, "/"); ok {
			if m := claudeSemverRE.FindStringIndex(rest); m != nil && m[0] == 0 {
				v = rest[:m[1]]
			}
		}
	}
	if v == "" {
		return
	}
	codexSeen.saw(v)
}

// ForgetCodexClientsForTest forgets the Codex versions the gateway saw a
// client say it was and the one it found installed, for a test that asks
// what the pool says it is: both are kept for the process's life (the
// installed one for ten minutes, read in whichever test's HOME asked
// first), so an earlier test's Codex 0.165.0 spoke for the next test's
// 0.161.0 (#4807).
func ForgetCodexClientsForTest() {
	codexSeen.Lock()
	codexSeen.v = ""
	codexSeen.Unlock()
	codexAppSeen.forget()
	codexVersionCache.Lock()
	codexVersionCache.v, codexVersionCache.at = "", time.Time{}
	codexVersionCache.Unlock()
}

// codexExecutable finds the codex CLI; a var so tests can fake it. Beyond
// PATH it looks where npm, nvm, bun, volta, pnpm, mise and the standalone
// installer put it, which a desktop app's PATH lacks.
var codexExecutable = func() string {
	if p, err := proc.LookPath("codex"); err == nil {
		return p
	}
	// on Windows npm's codex.cmd, never the sh shim npm leaves alone when
	// an install fails partway, which Windows can't run (CLJY on Discord)
	return proc.ToolIn("codex", proc.UserBinDirs())
}

// parseCodexModels reads the backend's list, the listed ones in its order.
func parseCodexModels(b []byte) []catalog.Model {
	var list struct {
		Models []struct {
			Slug        string   `json:"slug"`
			DisplayName string   `json:"display_name"`
			Visibility  string   `json:"visibility"`
			Priority    int      `json:"priority"`
			Input       []string `json:"input_modalities"`
			Levels      []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
			Context int `json:"context_window"`
			Max     int `json:"max_context_window"`
			Tiers   []struct {
				ID string `json:"id"`
			} `json:"service_tiers"`
			Programs struct {
				Cyber []string `json:"cyber"`
			} `json:"available_access_programs"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	sort.SliceStable(list.Models, func(i, j int) bool { return list.Models[i].Priority < list.Models[j].Priority })
	var out []catalog.Model
	for _, m := range list.Models {
		if m.Slug == "" || m.Visibility == "hide" {
			continue
		}
		mm := catalog.Model{ID: m.Slug, Name: m.DisplayName, Provider: "openai", Context: m.Context}
		if m.Max > m.Context {
			mm.MaxContext = m.Max
		}
		if m.Input != nil {
			yes := slices.Contains(m.Input, "image")
			mm.ImageInput, mm.Images = &yes, yes
			// every kind it lists, audio too, not image alone: a model
			// Codex sends a sound to (gpt-6.3-astra) is listed as one
			// that takes it, and the gateway sends it one (takesAudio)
			mm.InputModalities = catalog.Kinds(m.Input)
		}
		for _, l := range m.Levels {
			mm.Efforts = append(mm.Efforts, l.Effort)
		}
		for _, t := range m.Tiers {
			mm.Tiers = append(mm.Tiers, t.ID)
		}
		// the Cyber programs it offers, those Codex knows only, as Codex
		// reads them (codex-rs deserialize_known_cyber_access_programs)
		for _, c := range m.Programs.Cyber {
			if slices.Contains(cyberPrograms, c) && !slices.Contains(mm.Cyber, c) {
				mm.Cyber = append(mm.Cyber, c)
			}
		}
		out = append(out, mm)
	}
	return out
}

// parseCodexHidden is the slugs the backend's list has with their
// visibility set to hide: a model ChatGPT is retiring, which it still
// answers, and the ones Codex uses for jobs of its own (codex-auto-review).
// Codex shows none of them in its picker.
func parseCodexHidden(b []byte) []string {
	var list struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	var out []string
	for _, m := range list.Models {
		if m.Slug != "" && m.Visibility == "hide" {
			out = append(out, m.Slug)
		}
	}
	return out
}

// accountModels names where one account's own model list is kept.
func accountModels(agent, user string) string {
	return agent + "@" + keyID(strings.ToLower(user))
}

// Lists reports whether the account's plan has the model, as far as magpie
// knows: one whose list was never fetched is taken to have them all.
func (a *Account) Lists(model string) bool {
	if a == nil {
		return true
	}
	if a.plugin != nil {
		return a.pluginLists(model)
	}
	if a.Agent == "codex" && (model == CodexTranscriber || SkydiveModel(model)) {
		return true
	}
	if a.Agent == "claude" {
		// what the account's Claude Code was told it has: a gated model
		// (Claude Mythos 5.1) goes to the accounts entitled to it
		if has, ok := claudeLists(a.User, model); ok {
			return has
		}
	}
	live, _, ok := catalog.Live(accountModels(a.Agent, a.User))
	if !ok {
		return true
	}
	if a.Agent == "antigravity" {
		// Clients pick the family, while each account lists raw effort
		// variants. A secondary account may be the only one listing it.
		if variants, family := AntigravityVariants(model); family {
			return slices.ContainsFunc(live, func(m catalog.Model) bool {
				for _, id := range variants {
					if m.ID == id {
						return true
					}
				}
				return false
			})
		}
	}
	return slices.ContainsFunc(live, func(m catalog.Model) bool { return m.ID == model })
}

// listLags says the account's own list, which leaves model out
// (Lists), can't say the plan lacks it: the list is older than the model,
// as magpie knows it. That is so when an account in listing (those whose
// lists have it) has had it only since after this one's list was fetched,
// the vendor giving the model since, or when a ChatGPT account's list was
// asked for an older Codex than magpie speaks as now, or for one it didn't
// keep, as the backend lists a model only to a client new enough for it
// (wudao_85256 on Discord: two Plus accounts, the second's list asked
// before gpt-6.1-sol was listed to the Codex asking, and Routing said "its
// plan doesn't list gpt-6.1-sol", never asking it, not even with the
// first out of its allowance). Such a list says nothing of the model:
// unknown, the account asked as one that lists it.
func (a *Account) listLags(model string, listing []AccountOn) bool {
	if a == nil || a.plugin != nil || a.Agent == "claude" {
		return false // their lists are of another kind (pluginLists, claudeLists)
	}
	key := accountModels(a.Agent, a.User)
	_, fetched, ok := catalog.LiveShared(key)
	if !ok {
		return false
	}
	if a.Agent == "codex" && codexListBehind(catalog.LiveAsked(key)) {
		return true
	}
	ids := []string{model}
	if a.Agent == "antigravity" {
		if variants, family := AntigravityVariants(model); family {
			ids = ids[:0]
			for _, id := range variants {
				ids = append(ids, id)
			}
		}
	}
	for _, o := range listing {
		if o.Account == nil || o.Account.plugin != nil || o.Account.Agent != a.Agent {
			continue
		}
		for _, id := range ids {
			if since, ok := catalog.LiveSince(accountModels(o.Account.Agent, o.Account.User), id); ok && since.After(fetched.Add(listRound)) {
				return true
			}
		}
	}
	return false
}

// listRound is how far apart two accounts' lists may be fetched and still
// count as one look: lists fetched in one refresh are moments apart, and a
// model one has and the other lacks there is the plans' difference, not
// a list older than the model (TestCodexProviderListsEveryAccountsModels,
// TestAntigravityPoolRoutesDiscoveredModels).
const listRound = 10 * time.Minute

// codexListBehind says a ChatGPT account's list asked for Codex version
// asked is behind the one magpie asks as now, or its version wasn't kept:
// a model the backend lists only to a newer client may be missing from it.
func codexListBehind(asked string) bool { return CodexVersionBehind(asked, codexVersion()) }

// Levels are the reasoning levels the account's own list gives the model —
// a Free ChatGPT plan's may be fewer than a Plus one's — and ok is false
// when that list wasn't fetched, doesn't have the model or gives it none.
func (a *Account) Levels(model string) (levels []string, ok bool) {
	if a == nil || a.plugin != nil {
		return nil, false
	}
	live, _, found := catalog.Live(accountModels(a.Agent, a.User))
	if !found {
		return nil, false
	}
	if a.Agent == "antigravity" {
		live = collapseAntigravityModels(live)
	}
	for _, m := range live {
		if m.ID == model && len(m.Efforts) > 0 {
			return m.Efforts, true
		}
	}
	return nil, false
}

// Tiers are the service tiers the account's own model list offers on
// model, when its list says: a list that gives no model a tier doesn't
// say, as one fetched before ChatGPT listed them.
func (a *Account) Tiers(model string) (tiers []string, ok bool) {
	if a == nil || a.plugin != nil {
		return nil, false
	}
	live, _, found := catalog.Live(accountModels(a.Agent, a.User))
	if !found || !slices.ContainsFunc(live, func(m catalog.Model) bool { return len(m.Tiers) > 0 }) {
		return nil, false
	}
	for _, m := range live {
		if m.ID == model {
			return m.Tiers, true
		}
	}
	return nil, false
}

// codexPoolModels is ms — the list of the account Codex is signed in to —
// with what the other accounts on add to it. A model only another account's
// plan has joins it (Raven on Discord: Codex signed in to a Free account
// beside a Pro 5x one, and the codex provider listed only the Free plan's
// three), right after the model before it in that account's list, as
// Antigravity's pool does (mergeAntigravityModels). And each model takes
// the reasoning levels any of them gives it: the provider's levels are what
// its accounts together take, so a Free account signed in, whose plan lacks
// high, doesn't lower the request a Plus one beside it answers (#520). The
// gateway sends each account only the models and levels its own list has
// (Account.Lists, Account.Levels) first.
func codexPoolModels(ms []catalog.Model) []catalog.Model { return poolModels("codex", ms) }

// codexPoolHidden is hidden, the slugs the list of the ChatGPT account in
// use marks hidden, with those of the accounts codexPoolModels adds to ms:
// less the ones any of them lists, which ms has.
func codexPoolHidden(ms []catalog.Model, hidden []string) []string {
	out := slices.Clone(hidden)
	for _, l := range Logins("codex") {
		if !l.Active && !l.first && l.On {
			out = append(out, catalog.LiveHidden(accountModels("codex", l.User))...)
		}
	}
	return slices.DeleteFunc(out, func(slug string) bool {
		return slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == slug })
	})
}

// poolModels is ms, the list of agent's account in use first, with what
// the agent's other accounts on add to it, as codexPoolModels says: a
// Copilot account's plan lists other models than another's too
// (copilotPoolModels).
func poolModels(agent string, ms []catalog.Model) []catalog.Model {
	var lists [][]catalog.Model
	for _, l := range Logins(agent) {
		if l.Active || l.first || !l.On {
			continue
		}
		if live, _, ok := catalog.Live(accountModels(agent, l.User)); ok {
			lists = append(lists, live)
		}
	}
	if len(lists) == 0 {
		return ms
	}
	out := slices.Clone(ms)
	for _, live := range lists {
		next := 0
		for _, o := range live {
			i := slices.IndexFunc(out, func(m catalog.Model) bool { return m.ID == o.ID })
			if i < 0 {
				o.Efforts = slices.Clone(o.Efforts)
				out = slices.Insert(out, next, o)
				next++
				continue
			}
			next = max(next, i+1)
			if len(out[i].Efforts) == 0 {
				continue
			}
			efforts := slices.Clone(out[i].Efforts)
			for _, e := range o.Efforts {
				if !slices.Contains(efforts, e) {
					efforts = append(efforts, e)
				}
			}
			if len(efforts) > len(out[i].Efforts) {
				slices.SortStableFunc(efforts, func(a, b string) int { return levelRank(a) - levelRank(b) })
				out[i].Efforts = efforts
			}
		}
	}
	return out
}

// levelRank is a reasoning level's place among Levels; one it lacks goes last.
func levelRank(e string) int {
	if i := slices.Index(Levels, e); i >= 0 {
		return i
	}
	return len(Levels)
}

// codexSavedListAge is how old a saved account's list is before it is
// asked for again, and codexSavedAtOnce how many of those one fetch of the
// active account's list asks. The active account's list is asked every
// accountListAge (KeepAccountsListed) as Codex asks its own; asking every
// switched-on saved account's beside it each hour was a burst of N
// /codex/models calls from one address for accounts no Codex was using
// (the audit after owl's deactivated accounts, 10-30). A plan's models
// change seldom: once a day, one account a look, so they drift apart.
// codexBehindRetry is how long a saved account's list asked for an older
// Codex (codexListBehind) waits after a try before it is asked again:
// each such list is asked at once, as one with none, but one that keeps
// failing waits.
const (
	codexSavedListAge = 24 * time.Hour
	codexSavedAtOnce  = 1
	codexBehindRetry  = time.Hour
)

// codexSavedAsked is when each saved account's list was last asked for,
// fetched or not, so one that keeps failing (a deactivated account) waits
// its day like the others instead of being first every look.
var codexSavedAsked = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

// codexSavedNow is codexFetchSaved's clock; a var so tests can move it.
var codexSavedNow = time.Now

// codexFetchSaved asks for the models of the saved ChatGPT accounts that
// stand behind the one Codex is signed in to, with each account's own
// sign-in, so the gateway doesn't send one a model its plan lacks. An
// account with no list yet is asked at once; of the rest, the one asked
// longest ago, once codexSavedListAge has passed, and no more than
// codexSavedAtOnce of them. One that can't be asked now keeps what it
// listed last.
func codexFetchSaved(ctx context.Context) {
	now := codexSavedNow()
	type due struct {
		user string
		at   time.Time
	}
	var fresh, stale []due
	ls := Logins("codex")
	codexSavedAsked.Lock()
	for _, l := range ls {
		if l.Active || l.first || !l.On {
			continue
		}
		key := accountModels("codex", l.User)
		_, at, ok := catalog.LiveShared(key)
		if !ok {
			fresh = append(fresh, due{l.User, at})
			continue
		}
		asked := codexSavedAsked.m[strings.ToLower(l.User)]
		if codexListBehind(catalog.LiveAsked(key)) && now.Sub(asked) >= codexBehindRetry {
			// asked for an older Codex than magpie speaks as now: its
			// list may lack what the backend lists to the newer one
			fresh = append(fresh, due{l.User, at})
			continue
		}
		if now.Sub(asked) >= codexBehindRetry && slices.ContainsFunc(ls, func(o Login) bool {
			return !strings.EqualFold(o.User, l.User) && catalog.LiveNewest(accountModels("codex", o.User)).After(at.Add(listRound))
		}) {
			// another account's list has had a model only since this one
			// was fetched: asked again, so it says whether the plan has it
			fresh = append(fresh, due{l.User, at})
			continue
		}
		if asked.After(at) {
			at = asked
		}
		if now.Sub(at) >= codexSavedListAge {
			stale = append(stale, due{l.User, at})
		}
	}
	sort.SliceStable(stale, func(i, j int) bool { return stale[i].at.Before(stale[j].at) })
	ask := append(fresh, stale[:min(len(stale), codexSavedAtOnce)]...)
	for _, d := range ask {
		codexSavedAsked.m[strings.ToLower(d.user)] = now
	}
	codexSavedAsked.Unlock()
	for i, d := range ask {
		if !spaceAsk(ctx, len(ask)) {
			// out of time: those not asked are at the next fetch
			codexSavedAsked.Lock()
			for _, d := range ask[i:] {
				delete(codexSavedAsked.m, strings.ToLower(d.user))
			}
			codexSavedAsked.Unlock()
			return
		}
		user := d.user
		sign := codexSign(func(ctx context.Context) (string, string, error) { return savedLoginToken(ctx, "codex", user) })
		// through the account's own proxy, if it has one
		if l, err := codexModelsAsked(ViaLogin(ctx, "codex", user), sign); err == nil {
			l.save(user)
		}
	}
}

// CodexListed is the catalog as a Codex signed in to ChatGPT is handed it,
// after the backend's own models: all but a ChatGPT account's in magpie,
// which the backend lists already. A group answers for its first member
// but is not that provider's.
func CodexListed() []catalog.Model {
	shown, _ := CatalogFor("codex")
	return codexListed(shown, GroupFinder(), false)
}

// CodexListedBeside is CodexListed for a Codex whose sign-in's list, from
// the backend, has the slugs in backend: with a ChatGPT account's own
// models that list lacks among them, by magpie's id (codex/<slug>), which
// reaches them through magpie on the account that has them. Codex signed
// in to a Free account, a Team one on in magpie beside it, was handed the
// Free plan's list alone, and the Team plan's models were in every agent
// but Codex (bigfisheatsmall on X), though the codex provider lists them
// (codexPoolModels) and routing sends them to that account.
func CodexListedBeside(backend map[string]bool) []catalog.Model {
	shown, _ := CatalogFor("codex")
	return codexListedIf(shown, GroupFinder(), func(e Entry) bool { return !CodexOwn(e) || !backend[e.Model] })
}

// CodexTyped is the ChatGPT account's own model slugs the user has Codex
// offered though no account's list offers them: ids typed in by hand, and
// picks the list still has but hides (keptPick). The sign-in's list hides
// gpt-5.6-sol while ChatGPT retires it, and Codex shows no hidden model, so
// the gateway hands Codex that entry shown (codexMerged). One the user took
// out of Codex's list, disabled, or whose provider is off isn't among them,
// nor is any other model the list hides.
func CodexTyped() map[string]bool {
	p, ok := find(All(), "codex")
	if !ok || p.Off {
		return nil
	}
	live, _, listed := p.live()
	var out map[string]bool
	shown, _ := CatalogFor("codex")
	for _, e := range shown {
		if !CodexOwn(e) || e.Provider.ID != p.ID {
			continue
		}
		if !p.typedByHand(e.Model) && (!listed || slices.ContainsFunc(live, func(m catalog.Model) bool { return m.ID == e.Model })) {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[e.Model] = true
	}
	return out
}

// CodexHides is the slugs the ChatGPT accounts' lists mark hidden, as they
// were last fetched. Codex's models_cache.json keeps what magpie handed it,
// a typed model's entry shown among it (CodexTyped): read back once the
// user took that model out, it is hidden again by this.
func CodexHides() []string { return catalog.LiveHidden("codex") }

// CodexCatalog is shown as a Codex that names magpie its model_provider is
// handed it from GET /v1/codex/models (#1281): every model, a ChatGPT
// account's own among them, since that Codex reaches them through magpie's
// /v1 by magpie's id, not through the ChatGPT backend's list.
func CodexCatalog(shown []Entry) []catalog.Model {
	return codexListed(shown, GroupFinder(), true)
}

// CodexNativeHidden is the ChatGPT account's own model slugs the user took
// out of Codex's list (HiddenModels), or didn't pick for it when it is
// shown only the models picked (PickedModels), or turned off for every
// agent (AgentsOff), or every one of them when the account is kept to other
// agents (OnlyAgents): the backend lists them, and the gateway drops them
// from its /models answer as it does the ones not picked.
func CodexNativeHidden() map[string]bool {
	_, only := PickedModels("codex")
	bars := KeptFrom("codex")
	if !only && len(HiddenModels("codex")) == 0 && len(AgentsOff()) == 0 && bars == nil {
		return nil
	}
	return codexNativeOut(ModelOff("codex"), bars)
}

// CodexNativeOff is CodexNativeHidden without what the user only left out
// of Codex's own list: the account's slugs Codex's background work isn't
// put on either (CodexBackgroundModels).
func CodexNativeOff() map[string]bool {
	off, bars := AgentsOff(), KeptFrom("codex")
	if len(off) == 0 && bars == nil {
		return nil
	}
	return codexNativeOut(func(id string) bool { return off[id] }, bars)
}

// codexNativeOut is the slugs of the ChatGPT accounts' own models that off
// or bars leaves out.
func codexNativeOut(off func(id string) bool, bars func(Entry) bool) map[string]bool {
	out := map[string]bool{}
	// read where catalogOf("codex") copies them from: it keeps every one
	// of the accounts' own (CodexOwn) and no group is one, and its copy of
	// the whole catalog was 9 MB of what 16 GUI polls allocated in a
	// sandbox, and on every Codex request for its models
	for _, e := range providerEntries() {
		if CodexOwn(e) && (off(e.ID) || bars != nil && bars(e)) {
			out[e.Model] = true
		}
	}
	return out
}

// CodexOwnLeftOut is the rule for Show Codex's own models turned off
// (OwnModelsHidden, iiiiiimone on X): it says of a slug in the sign-in's
// list whether Codex's list leaves it out, so the picker offers magpie's
// models alone. A model magpie serves on a ChatGPT account of the user's
// stays, as the Agents page's picker keeps it (Served), and so does keep,
// the one Codex is set to, which Codex would otherwise run on fallback
// metadata. nil while the switch is on. Hidden jobs (codex-auto-review) are
// the caller's to leave.
func CodexOwnLeftOut(keep string) func(slug string) bool {
	if !OwnModelsHidden("codex") {
		return nil
	}
	shown, _ := CatalogFor("codex")
	served := map[string]bool{keep: true}
	for _, e := range shown {
		if CodexOwn(e) {
			served[e.Model] = true
		}
	}
	return func(slug string) bool { return !served[slug] }
}

// CodexOrder is where each model of Codex's list goes when the user put
// them in an order of their own on the Agents page (#855), by the slug
// Codex knows it by — a ChatGPT account's own by its bare one, as the
// backend lists it, and by magpie's id, as magpie lists one the backend's
// list lacks — and whether they did. A model it doesn't name goes after
// the last of its provider's it does, as InOrder puts it (orderPlaces);
// one with none of its provider's named keeps its place after them all.
func CodexOrder() (map[string]int, bool) {
	es := catalogOf("codex")
	idx, placed, ok := orderPlaces("codex", es)
	if !ok {
		return nil, false
	}
	out := map[string]int{}
	for i, at := range idx[:placed] {
		e := es[at]
		put := func(slug string) {
			if cur, seen := out[slug]; !seen || i < cur {
				out[slug] = i
			}
		}
		put(e.ID)
		// the account's own goes by its bare slug where the backend's list
		// has it, and by magpie's id where that list lacks it
		// (CodexListedBeside): GPT-6.2, beside a list asked for before it
		// came, went last in the Codex app's picker wherever it was put
		// (Wangalan167673 on X)
		if CodexOwn(e) {
			put(e.Model)
		}
	}
	return out, true
}

// CodexListTag names the list Codex is handed, for its ETag: magpie's models,
// the account's own taken out of it, the order they are in, the windows set on them, the auto-review model, and whether its OpenAI models say
// multi-agent V1 (settings.CodexAgentsV1), so any of them changing has
// Codex ask for the list again.
func CodexListTag() string { return codexListTag("") }

// CodexOwnListTag names the list a Codex that reaches magpie for account
// failover alone is handed, its own models without magpie's (#1385). Neither
// it nor CodexListTag's is a part of the other, so Codex asks again when it
// moves from one list to the other; a V1 list's mark stays in front.
func CodexOwnListTag() string { return codexListTag("own") }

// buildCodexListTag is codexListTag built afresh from the catalog.
func buildCodexListTag(kind string) string {
	ms := CodexListed()
	// and a ChatGPT account's own models, listed by magpie's id where the
	// sign-in's list lacks them (CodexListedBeside): another account on
	// gaining or losing one has Codex ask for the list again
	if kind != "own" {
		shown, _ := CatalogFor("codex")
		for _, e := range shown {
			if CodexOwn(e) {
				ms = append(ms, catalog.Model{ID: "+" + e.ID})
			}
		}
	}
	// and the hidden ones its list has shown, typed in by the user
	// (CodexTyped): the entry is the backend's in both of its lists
	for _, slug := range slices.Sorted(maps.Keys(CodexTyped())) {
		ms = append(ms, catalog.Model{ID: "~typed:" + slug})
	}
	// and Codex's own models left out of its list (OwnModelsHidden)
	if OwnModelsHidden("codex") {
		ms = append(ms, catalog.Model{ID: "~ownoff"})
	}
	off := slices.Sorted(maps.Keys(CodexNativeHidden()))
	for _, slug := range off {
		ms = append(ms, catalog.Model{ID: "-" + slug})
	}
	// and the account's own kept to the codex provider's picks, none of
	// them under Usage only (#2530), so a change of either has Codex ask
	// for the list again rather than keep the one it has
	if keep, narrowed := CodexNativePicked(); narrowed {
		ms = append(ms, catalog.Model{ID: "~picked"})
		for _, slug := range slices.Sorted(maps.Keys(keep)) {
			ms = append(ms, catalog.Model{ID: "~picked:" + slug})
		}
	}
	// and the models the user disabled (#1867)
	for _, pat := range DisabledModels() {
		ms = append(ms, catalog.Model{ID: "!" + pat})
	}
	// and the order the user put them in, the account's own among them
	for _, id := range ModelOrder("codex") {
		ms = append(ms, catalog.Model{ID: "^" + id})
	}
	ms = append(ms, codexWindowsTag()...)
	// and where a model with no threshold of its own is compacted, when
	// that isn't magpie's default (a 272K typed is not: it holds where
	// the default gives way)
	if a := settings.Load().ForAgent("codex"); a.CompactAt > 0 || a.Compact() != settings.WorkingWindow {
		ms = append(ms, catalog.Model{ID: "~compact", Context: a.Compact()})
	}
	// and the percent of that window Codex compacts at (AgentCompactPcts)
	if p := settings.Load().CompactPercent("codex"); p > 0 {
		ms = append(ms, catalog.Model{ID: "~compactpct", Context: p})
	}
	// and the model Codex's auto-review runs on (#938)
	if v := codexcat.AutoReviewModel(); v != "" {
		ms = append(ms, catalog.Model{ID: "~autoreview:" + v})
	}
	// and the effort new sessions start at, which magpie's models take as
	// their default (codexcat.ModelDefault): another one set, Codex asks
	// for the list again
	if v := codexcat.NewSessionEffort(); v != "" {
		ms = append(ms, catalog.Model{ID: "~effort:" + v})
	}
	return codexcat.PolicyTag(kind + codexcat.Tag(ms))
}

// CodexNativePicked is the set of the ChatGPT account's own model slugs the
// user kept, and whether they narrowed that list at all. The backend lists
// every model the account can reach; when the user has picked among them on
// the codex provider, the gateway keeps its /models answer to those (see
// codexModels). Not narrowed — the account's list is left whole. The picks
// are Picks: a model the vendor listed since they were saved is kept, as
// magpie's catalog serves it, or the account's own list froze at what was
// listed when the user picked (#5062).
//
// A provider switched off picks nothing, as it serves no agent anything
// (Provider.Off): its picks are kept for when it is switched on again and
// are not a narrowing now. Usage only narrows the visible native list to
// none, as it does the general catalog, till the user switches Codex's own
// models on (OwnModelsLeftOut); codexModels keeps hidden jobs. Best
// in family narrows it to the newest of each family the account lists, Free
// only to the models it lists free.
func CodexNativePicked() (map[string]bool, bool) {
	p, ok := find(All(), "codex")
	if !ok || p.Off {
		return nil, false
	}
	if p.ServesNone() {
		// unless the user switched Codex's own models on since
		// (codexOwnUsageOnly): the list left whole
		return nil, codexOwnUsageOnly()
	}
	if !p.picking() && p.BestInFamily {
		// Best in family: the newest of each family the account lists
		keep := map[string]bool{}
		for _, m := range catalog.BestInFamily(p.Available()) {
			keep[m.ID] = true
		}
		// with no list known, the account's own is left whole
		return keep, len(keep) > 0
	}
	if !p.picking() && p.FreeOnly {
		// Free only: the models the account lists free, none when it lists
		// none free, as Exposed has it; with no list known, the account's
		// own is left whole
		avail := p.Available()
		keep := map[string]bool{}
		for _, m := range p.FreeOf(settings.Ref(), avail) {
			keep[m.ID] = true
		}
		return keep, len(avail) > 0
	}
	if !p.picking() {
		return nil, false
	}
	picks := p.ChosenOf(p.Available())
	keep := make(map[string]bool, len(picks))
	for _, id := range picks {
		keep[id] = true
	}
	return keep, true
}

// CodexNativeWindow is the context window Codex is handed for one of the
// ChatGPT account's own models, by the backend's slug, and the most it may
// be raised to (0: as the entry says): the window the user set for it on
// the Agents page's Codex (AgentContexts, agentWindow's keys, a "*" only
// shortening the window the entry has, #8518), else the one set on the
// codex provider (Provider.ContextOf), as /v1/models says it (#674). ok is
// false for a model the user set none for, whose entry keeps the backend's
// window
// — unless restore, for an entry not fresh from the backend: Codex's
// models_cache.json keeps what magpie last handed it, a window since taken
// away among it, so such an entry takes the account's own list's again.
// Under Full window (settings.FullWindowChosen) a model the user set none
// for is handed the most its entry says it takes, backendMost (the
// backend's max_context_window, 872K over GPT-6.2 Astra's 272K), as
// magpie's own entries are (withFullWindows).
func CodexNativeWindow(restore bool) func(slug string, backendWindow, backendMost int) (n, most int, ok bool) {
	p, _ := find(All(), "codex")
	live, _, _ := catalog.Live("codex")
	capped := settings.Shared()
	full := capped.FullWindowChosen("codex")
	return func(slug string, backendWindow, backendMost int) (int, int, bool) {
		n, most, ok, typed := 0, 0, false, false
		if own := p.ContextOf(slug); own > 0 {
			n, ok, typed = capped.CappedOwn(own), true, true
		} else if restore {
			for _, m := range live {
				if m.ID == slug && m.Context > 0 {
					// a list without the max (saved before magpie kept
					// it) leaves the cache's own; Window still raises it
					// to the window when it's below
					n, most, ok = capped.Capped(m.Context), capped.Capped(m.MaxContext), true
					// what Codex's cache has is what magpie handed it,
					// the raised window among it: the list's own max is
					// the one Full window goes by
					backendMost = m.MaxContext
					break
				}
			}
		}
		if ok {
			backendWindow = n
		}
		e := Entry{Provider: &p, ID: "codex/" + slug, Model: slug, Context: backendWindow, MaxContext: backendMost}
		if override, set := agentWindow(capped.AgentContexts["codex"], e); set {
			return capped.CappedOwn(override), 0, true
		}
		if full && !typed && backendWindow > 0 {
			if w := capped.Capped(backendMost); w > backendWindow {
				return w, most, true
			}
		}
		return n, most, ok
	}
}

// CodexWindow is the context window Codex works in for one of its own
// models, by the backend's slug, for a request to the ChatGPT backend or
// OpenAI's API that Codex sent through magpie: the window the user set on
// the codex provider, else the one the account's own list gives (user, ""
// for any), else magpie's Codex subscription's, else Codex CLI's
// models_cache.json's; 0 when none says. models.dev's input limit for the
// same id is OpenAI's API's (gpt-5.5's 922K), not the window Codex holds
// a conversation to (272K): netube on Discord saw Routing say 922K for a
// Codex Plus account.
func CodexWindow(user, slug string) int {
	p, _ := find(All(), "codex")
	capped := settings.Shared()
	if n := p.ContextOf(slug); n > 0 {
		return capped.CappedOwn(n)
	}
	var lists [][]catalog.Model
	if user != "" {
		if live, _, ok := catalog.Live(accountModels("codex", user)); ok {
			lists = append(lists, live)
		}
	}
	if live, _, ok := catalog.Live("codex"); ok {
		lists = append(lists, live)
	}
	lists = append(lists, catalog.Codex())
	for _, ms := range lists {
		for _, m := range ms {
			if n := catalog.Window(m.Context); m.ID == slug && n > 0 {
				return capped.Capped(n)
			}
		}
	}
	return 0
}

// CodexNativeCompact is where Codex compacts one of the ChatGPT account's
// own models, by the backend's slug: the threshold the user set on it on
// the codex provider, else the one for all of its models (compactOf),
// else the Compact at the user picked for Codex in Long conversations
// (settings.CompactTyped, which holds where magpie's default gives way),
// at the percent picked for Codex, as magpie's own entries take it. 0 when
// none is set: Codex then compacts at its own share of the window.
// ssuuuuooo on X set the codex provider to a 1M window with Compact at
// 272K: the window reached Codex's own entries (CodexNativeWindow), the
// threshold didn't, and a conversation ran past 744K without compacting.
// hxy920830 on X picked 272K in Long conversations and an 872K window on
// the codex provider, and Codex ran toward 90% of the 872K.
func CodexNativeCompact() func(slug string) int {
	s := settings.Shared()
	typed := s.ForAgent("codex").CompactTyped()
	pct := s.CompactPercent("codex")
	return func(slug string) int { return settings.AtPercent(cmp.Or(compactOf(&s, "codex", slug), typed), pct) }
}

// CodexNativeSizes puts the windows and thresholds the user set for the
// ChatGPT account's own models on an entry of Codex's list: the gateway does
// it to each entry it hands Codex, and the Agents page to the one it counts
// Codex's compaction points from (agent.CodexAsyncPointsNow). cached is an
// entry of Codex's own cache, which keeps what magpie handed Codex last and
// takes the account's own window back when none is set.
func CodexNativeSizes(cached bool) func(e map[string]any) {
	window, capAt := CodexNativeWindow(cached), settings.Ref().ContextCap
	compact := CodexNativeCompact()
	return func(e map[string]any) {
		slug, _ := e["slug"].(string)
		base, _ := e["context_window"].(float64) // decoded backend or cache JSON
		top, _ := e["max_context_window"].(float64)
		if n, most, ok := window(slug, int(base), int(top)); ok {
			codexcat.Window(e, n, most)
		} else {
			// none the user set: the longest context for every model
			// holds (settings.ContextCap)
			codexcat.Cap(e, capAt)
		}
		codexcat.Compacts(e, compact(slug), cached)
	}
}

// codexWindowsTag is the windows and thresholds the user set on the codex
// provider, for the ETag of Codex's list: setting one, or taking it away,
// has Codex ask for the list again.
func codexWindowsTag() []catalog.Model {
	p, _ := find(All(), "codex")
	var out []catalog.Model
	for k, n := range settings.Ref().ModelCompacts {
		if model, ok := strings.CutPrefix(k, "codex/"); ok {
			out = append(out, catalog.Model{ID: "~compact-at:" + model, Context: n})
		}
	}
	slices.SortFunc(out, func(a, b catalog.Model) int { return strings.Compare(a.ID, b.ID) })
	if n := settings.Ref().ContextCap; n > 0 {
		id := "~cap"
		if settings.Ref().ContextCapAll {
			id = "~capall"
		}
		out = append(out, catalog.Model{ID: id, Context: n})
	}
	for _, k := range slices.Sorted(maps.Keys(p.Contexts)) {
		out = append(out, catalog.Model{ID: "=" + k, Context: p.Contexts[k]})
	}
	agent := settings.Ref().AgentContexts["codex"]
	for _, k := range slices.Sorted(maps.Keys(agent)) {
		out = append(out, catalog.Model{ID: "~agent-window:" + k, Context: agent[k]})
	}
	return out
}

// codexListed marks a group Fast when a ChatGPT account's GPT model is in
// it, so Codex offers /fast there too; the tier goes out only to that
// account (buildResponses). own keeps a ChatGPT account's own models in,
// which a signed-in Codex has from the backend already.
func codexListed(shown []Entry, find func(id string) (Group, []Member, bool), own bool) []catalog.Model {
	return codexListedIf(shown, find, func(e Entry) bool { return own || !CodexOwn(e) })
}

// codexListedIf is codexListed for the entries of shown listed says.
func codexListedIf(shown []Entry, find func(id string) (Group, []Member, bool), listed func(Entry) bool) []catalog.Model {
	var ms []catalog.Model
	// named among all shown: the account's own, which the backend lists,
	// are in Codex's picker beside these
	labels := LabelsFor("codex", shown)
	vendors := VendorLabels("codex", shown, labels)
	seen := described()
	s := settings.Load().ForAgent("codex")
	if find == nil {
		find = func(string) (Group, []Member, bool) { return Group{}, nil, false }
	}
	members := func(id string) []Member {
		_, ms, _ := find(id)
		return ms
	}
	apart := codexApart(shown, labels, listed)
	// read once a list, and only where a model may need it (UltraOn)
	ultra := lazy.Value(UltraModels)
	for i, e := range shown {
		if !listed(e) {
			continue
		}
		// with the kinds its source lists, audio among them, which
		// codexcat says to a Codex that knows the word (codexcat.inputKinds)
		inputs, _ := e.Modalities()
		m := catalog.Model{ID: e.ID, Name: vendors[i], Efforts: CodexEfforts(e), Images: e.Images || seen, InputModalities: inputs, Context: e.Context, AgentsV1: e.AgentsV1, AgentsV2: e.AgentsV2, Codex: e.Codex, Apart: apart[i], Note: e.Note, LevelsNamed: e.LevelsNamed}
		if labels[i] != vendors[i] {
			m.Shown = labels[i]
		}
		if e.Group != "" {
			// the group's members, as the ids they are served under here:
			// codexcat gives the group its members' instructions when they
			// all resolve to the same ones (#10198)
			for _, member := range members(e.ID) {
				m.Members = append(m.Members, member.Provider.ID+"/"+member.Model)
			}
		}
		m.Compact = CompactFor(&s, e, find)
		CodexTiersWith(&m, e, members, ultra)
		CodexSeals(&m, e, members)
		ms = append(ms, m)
	}
	return ms
}

// codexUnknownLevels are the levels Codex is offered on a model magpie
// has no word on (CodexEfforts): the three every API that takes a
// reasoning effort reads, OpenAI's Chat and Responses and the relays
// copying them.
var codexUnknownLevels = []string{"low", "medium", "high"}

// CodexEfforts are the levels Codex's picker offers for e: its own, or,
// for a model nothing magpie reads says anything about — a custom
// provider's model-code, a relay's alias — low, medium and high. Codex
// sends such a model an effort whatever its entry lists (medium, or the
// one config.toml starts sessions at), and the gateway passes an effort
// on as asked where the model's levels aren't known (fitEffort), so with
// no levels in its entry the effort was sent and couldn't be changed
// (ccdcn on X: no effort choice for a custom provider's models). A model
// known to have no levels keeps none: one its vendor's catalog or
// models.dev lists without them, one the user said takes no reasoning
// ask, and a routing group, whose levels are its members'.
func CodexEfforts(e Entry) []string {
	if len(e.Efforts) > 0 || !e.levelsUnknown() {
		return e.Efforts
	}
	return slices.Clone(codexUnknownLevels)
}

// levelsUnknown reports whether nothing magpie reads says which reasoning
// levels e's model has, or that it has none: not its vendor's own list
// (levels, or an entry in Codex's shape), not the vendor's catalog, not
// models.dev under any provider, not the user.
func (e Entry) levelsUnknown() bool {
	if e.Group != "" || len(e.Efforts) > 0 || e.Reasonless || e.Model == "" {
		return false
	}
	if lv, ok := catalog.CodexLevels(e.Codex); ok && (len(lv) > 0 || e.Provider != nil && e.Provider.IsRemoteMagpie()) {
		return false
	}
	if _, ok := catalog.ListedBy(e.Provider.Catalogs(), e.Model); ok {
		return false
	}
	// models.dev lists it (glm-4.5-air, with no reasoning) or knows it
	// under another spelling: what it says stands
	return !catalog.Lists(e.Model) && !catalog.Knows(e.Model)
}

// CodexApart is codexApart for every entry of shown, as a Codex handed the
// whole list is named it: what tells an entry from another its label
// (labels) would call the same in Codex's picker. The catalogs magpie
// writes for a Codex here (magpie-models.json, a profile's, T3 Code's) name
// their entries so too, and not only the gateway's own answer: two groups
// alike, a group magpie found (auto/<model>) and one the user made
// (group/<id>) named the same, were the same row in Codex's /model (#10092).
func CodexApart(shown []Entry, labels []string) []string {
	return codexApart(shown, labels, func(Entry) bool { return true })
}

// codexApart is, for each of shown that is listed, what tells it from
// another listed entry its label (labels) would call the same in Codex's
// picker (catalog.Model.Apart): its provider's id, or its own id where
// that doesn't tell them apart (a routing group, or two of one provider).
// "" for every other entry, whose picker name stays as it was.
func codexApart(shown []Entry, labels []string, listed func(Entry) bool) []string {
	out := make([]string, len(shown))
	same := map[string][]int{}
	for i, e := range shown {
		if listed(e) {
			k := strings.ToLower(labels[i])
			same[k] = append(same[k], i)
		}
	}
	for _, is := range same {
		if len(is) < 2 {
			continue
		}
		ids := map[string]int{}
		for _, i := range is {
			ids[strings.ToLower(shown[i].Provider.ID)]++
		}
		for _, i := range is {
			e := shown[i]
			if e.Group == "" && e.Provider.ID != "" && ids[strings.ToLower(e.Provider.ID)] == 1 {
				out[i] = e.Provider.ID
			} else {
				out[i] = e.ID
			}
		}
	}
	return out
}

// CodexTiers sets on m what Codex is offered on e's service tiers
// (codexcat.Entries turns them into the entry's service_tiers): one source
// for every list Codex is handed, the gateway's and the models.json file
// magpie writes for a Codex CLI that names magpie its provider (#1530), and
// the /v1/models another magpie that has this one as its provider reads
// them from (RemoteTiers, #1234).
func CodexTiers(m *catalog.Model, e Entry, members func(id string) []Member) {
	CodexTiersWith(m, e, members, lazy.Value(UltraModels))
}

// CodexTiersWith is CodexTiers with UltraModels read through ultra, once
// for a whole list.
func CodexTiersWith(m *catalog.Model, e Entry, members func(id string) []Member, ultra func() map[string]bool) {
	// a provider the user added by its address is sent the tier Codex
	// asks for as it is (hsiangron on X)
	m.OwnTier = e.Group == "" && e.Provider.Preset == "" && e.Provider.Account == nil && e.Provider.ID != ""
	// and one the user said serves Fast (#8107) is offered it, on the
	// entry its vendor lists it under too
	m.FastOffered = e.Group == "" && e.Provider != nil && FastOffered(*e.Provider, e.Model)
	m.PersistentToo = e.Group == "" && persistentStandIn(*e.Provider, e.Model)
	// another magpie offers the tiers its own Codex is offered on the
	// model, and is sent the one Codex asks for as it is (#1234); a
	// provider plugin, those it says its vendor serves the model at, and
	// is sent the one Codex asks for when it is among them (#2514)
	if e.Group == "" && (e.Provider.IsRemoteMagpie() || e.Provider.IsPlugin() && len(e.Tiers) > 0) {
		m.Tiers = e.Tiers
	}
	if e.Group != "" {
		fast, ultrafast := false, false
		for _, mb := range members(e.ID) {
			// by the vendor's id: a member listed by one the user gave it
			// (SetModelID) is still Codex's GPT model
			if a := mb.Provider.Account; a != nil && a.Agent == "codex" && strings.HasPrefix(mb.Provider.OwnModelID(mb.Model), "gpt-") {
				m.Fast = true
			}
			fast = fast || CanFast(mb.Provider, mb.Model)
			ultrafast = ultrafast || UltraOn(mb.Provider, mb.Model, ultra())
			// an auto group of Copilot's Astra and another account's alone
			m.PersistentToo = m.PersistentToo || persistentStandIn(mb.Provider, mb.Model)
		}
		// a group with another member that has a fast mode (an OpenAI or
		// Anthropic key's, a relay's GPT, Cursor's, a plugin's) is offered
		// Fast too: Codex sends /fast's service_tier only on a model whose
		// entry lists it, and the gateway asks each member for it in its
		// vendor's words, or not at all where it has none (cute_lynx_36404
		// on Discord: /fast did nothing through a group)
		if !m.Fast && fast {
			m.Tiers = []string{codexFastTier}
		}
		// and Ultrafast where a member offers it, which the gateway asks of
		// that member, asking one that has none for priority in its place
		// (tierMate): a magpie that has this one as its provider was
		// offered Fast alone on such a group (OoopsHh on X)
		if ultrafast {
			m.Tiers = []string{codexFastTier, codexUltraTier}
		}
		return
	}
	// so is a model of its own that has one, which no tier above names
	// (an Anthropic key's Opus, an OpenAI key's GPT, a Cursor account's)
	if len(m.Tiers) == 0 && CanFast(*e.Provider, e.Model) {
		m.Tiers = []string{codexFastTier}
	}
	// and Ultrafast where its key or account offers it (UltraOn: an OpenAI
	// key's gpt-6.2-sol, a ChatGPT account whose plan has it), which only
	// Codex's own list said: a magpie in Docker, with no Codex there,
	// offered Fast alone to the magpie that has it as its provider
	// (OoopsHh on X)
	if slices.Contains(m.Tiers, codexFastTier) && !slices.Contains(m.Tiers, codexUltraTier) && UltraOn(*e.Provider, e.Model, ultra()) {
		m.Tiers = append(slices.Clip(m.Tiers), codexUltraTier)
	}
}

// CodexSeals sets m.Seals: e's provider, or a member of its group, is one
// of no sign-in on the Responses API, which may seal a V2 lead's subagent
// tasks as the ChatGPT backend does (#1109). A ChatGPT account's model says
// so already (codex/, a group's Fast); another account's (Copilot) seals
// none.
func CodexSeals(m *catalog.Model, e Entry, members func(id string) []Member) {
	if e.Group == "" {
		m.Seals = CodexMaySeal(*e.Provider)
		return
	}
	for _, mb := range members(e.ID) {
		if CodexMaySeal(mb.Provider) {
			m.Seals = true
			return
		}
	}
}

// CodexMaySeal says p is a no-sign-in Responses relay that can seal a
// Codex lead's subagent task, or a plugin's provider whose config hook
// says its upstream seals them (PluginSeals, #10456). OpenCode Go speaks
// Responses too, but its gateway serves other vendors' models and does
// not use ChatGPT's task encryption.
func CodexMaySeal(p Provider) bool {
	return (p.Account == nil || p.PluginSeals()) && p.ID != "" && p.Base(Responses) != "" && p.Preset != "opencode-go" && !p.atOpenCodeGo()
}

// codexFastTier is Fast's service tier as Codex sends it.
const codexFastTier = "priority"

// codexUltraTier is Codex's Ultra Fast, the tier faster than priority.
const codexUltraTier = "ultrafast"

// CodexListRevoked says err, from CodexLiveList, is the backend calling
// Codex's sign-in revoked (SignInRevoked), not a refusal a refresh mends,
// a 5xx or a network error.
func CodexListRevoked(err error) bool { return codexRevoked(err) }
