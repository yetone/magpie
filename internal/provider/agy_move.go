package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// Antigravity's accounts, onto Antigravity (local agy CLI). The withdrawn
// Antigravity plugin (and the built-in before it) signed in with
// Antigravity's own Google OAuth client, the one agy's own sign-in uses
// (1071006060591-…), so agy takes those sign-ins as its own: agy-cli's
// auth.import gives each an agy home of its own and keeps it once agy runs
// with it there. The token goes nowhere it didn't go: agy sends it to
// Google, as Antigravity did (@tongzhenbao on X).
const (
	agyCLIID      = "agy-cli"
	agyCLIPackage = "@magpie-community/opencode-agy-cli-auth"
	// 0.1.293: on Windows, a folder on a stranger's computer named in a
	// request isn't looked at, which made Windows connect to it and offer
	// the user's sign-in;
	// 0.1.272: an agy that gave up on the bridge's tool server (agy 1.6
	// preloads it once, for 15s, and never tries again) no longer fails
	// every request with tools: the session opens again in a new agy,
	// and a 502 that still comes says agy gave up (GoldenLoaf12h on X);
	// 0.1.266: a prompt's images stay within the 30 MiB agy takes in one
	// (decoded): the newest message's whole, the newest three earlier ones
	// within 4 MiB, a note for each older one, so a long conversation of
	// screenshots no longer fails every turn with "total inline media
	// exceeds 30MB limit" (GoldenLoaf12h on X); 0.1.224: a list that isn't the account's says why, beside the
	// fellBack mark (Symbol.for("magpie.fellBackWhy")): agy not found and
	// where it looked, agy not signed in, `agy models` failing with agy's
	// own last line, or agy still listing, instead of the host's "couldn't
	// get its vendor's list" (DistantGuy on Discord); 0.1.223: a banned
	// account's notice with its appeal link fails the turn (plugins#2084);
	// 0.1.222: a launcher that can't run in an account home is not a
	// refused sign-in (plugins#1718);
	// 0.1.221: a client's read of agy's saved tool output
	// (brain/<session>/.system_generated/steps/<n>/output.txt) is answered
	// only from the sessions of the conversation asking, never another
	// conversation's (plugins#2027), and the sessions the bridge opened
	// are removed from agy's folder once past use (0.1.220, plugins#2024);
	// 0.1.219: a reply that agy ends with its status notice ("⚠
	// RESOURCE_EXHAUSTED (code 429): …") fails as the error that code
	// names, with the 429's reset as Retry-After, instead of reaching the
	// client as a 200 (0.1.216, plugins#1416), and a response agy-cli
	// estimated is marked magpie_estimated / magpie_deferred so a turn
	// books what agy counted, and a reused agy reads its step store
	// again (plugins#1917);
	// 0.1.218: what Google said of one account (disabled for its Terms
	// of Service, a #3501 refusal) is no longer said of another once agy
	// holds that one, and a request of the account agy holds now never
	// goes on in an agy started on the one before; a working account was
	// refused as disabled for ten minutes, and rested a month on that
	// refusal (nowayjose2022 on X);
	// 0.1.215: agy's quota is read on a folder of its own, with the
	// sign-in and settings and none of the conversations agy's backend
	// went through on each read's start (1.2s user and 3.9s system CPU
	// with 1,819 conversations, 0.3s and 0.1s without; tmr11235 on X,
	// 4,162 of them on a four-core server, read every ten minutes);
	// 0.1.214: agy's summaries cache (jetbox_summaries_proto.pb) is a
	// file again, not the folder 0.1.207 put there, so a new agy reads
	// the cache instead of every conversation's store (4,162
	// conversations, 6.35 GB, ~400s at ~1550% CPU per agy; tmr11235 on
	// X); the conversations agy would resume are taken out of it instead.
	// `agy usage` read every conversation too, and ran once per account
	// at the same time; now it reads the cache, one at a time;
	// 0.1.210: a new conversation opens its session in the agy of one
	// quiet for a minute instead of starting another, and at most two
	// quiet agy are kept (four requests at a time left seven agy of
	// ~750MB; tmr11235 on X);
	// 0.1.206: tool results that arrive after the model's final reply open
	// the next prompt instead of a second reply glued onto the first in
	// the same message (plugins#1961);
	// 0.1.203: a client's web search is answered with agy's own
	// search_web, as web_search blocks, when this magpie says it never
	// picks agy-cli to search for another model by itself
	// (magpie.askedOnlySearches; tmr11235 on X);
	// 0.1.186: a usage read asked as printOnly runs `agy -p /usage`
	// alone, never agy acp or agy's TUI, the one magpie makes when the
	// user refreshes agy's usage (agy_asked.go, plugins#1824);
	// 0.1.161: every agy session runs agy's default agent, not a custom
	// one, which agy 1.5.17 bills at about 4x the quota (plugins#1680,
	// google-antigravity/antigravity-cli#1890), and needs agy 1.5.19;
	// 0.1.145: a Claude Code conversation keeps its agy session when a
	// Bash cd moves its working folder or ToolSearch loads a tool mid-turn,
	// instead of replaying it into a new one (_paper_hands on X), and
	// AGY_BRIDGE_STRICT_REPLAY refuses a replay that would leave history
	// out (NullBurn, plugins#1495); 0.1.143: a Claude Code model switch,
	// which rewrites the system prompt's model line, keeps the agy session
	// instead of replaying the
	// conversation into a new one (chet030714 on X); 0.1.142: a tool loop
	// cut by a plugin host restart resumes its agy session with only the
	// step's results (chet030714, xuanbo1889245 on X);
	// 0.1.140: usage is read through agy alone (`agy -p /usage`), never
	// with agy's stored token against Google's quota endpoints, and a
	// slow read says agy is still reading instead of "timed out"
	// (9uK7K2AqpF10987, Jayc1world on X); 0.1.139: a replay over agy's
	// 128 KiB prompt cap goes in whole over
	// several prompts instead of being cut to the newest turns
	// (yayoi_no_yume on X); 0.1.133: each account moved gets an agy home
	// of its own, and a request of one never goes on in another's agy, so
	// one account's 429 no longer rests the other (Archivemylife on X);
	// 0.1.68: auth.import takes the old plugin's sign-ins
	agyCLIMin = "0.1.293"
)

// AgyCLIID and AgyCLIPackage are agy-cli's plugin: its users keep it,
// and the withdrawn plugin's accounts move into theirs (its
// auth.import). magpie installs it for nobody new, a move included: it
// isn't on npm (plugin.HeldBack).
const (
	AgyCLIID      = agyCLIID
	AgyCLIPackage = agyCLIPackage
)

// AgyTUIID and AgyTUIPackage are the plugin new Antigravity sign-ins go
// through, the only one magpie suggests for Antigravity (the owner,
// 12-11: 只建议用 agy-tui): `magpie accounts add antigravity` adds it
// when it isn't here (#7828), and the withdrawn plugin's line points to
// it.
const (
	AgyTUIID      = agyTUIID
	AgyTUIPackage = "@magpie-community/opencode-agy-tui-auth"
	AgyTUIName    = "Antigravity (agy TUI)"
)

// agyMoving are the Antigravity accounts agy-cli doesn't have yet, as the
// withdrawn plugin keeps them: its own sign-ins, then the built-in's that
// never moved onto it. One agy-cli has (by email) is left out. None
// without agy-cli listed here: the move only ever went through installing
// it, which npm doesn't have (iGuangAI on X), and the withdrawn plugin's
// line points the user to agy-tui instead.
func agyMoving() []map[string]any {
	if settings.AccountDiscoveryOff() || !agyCLIListed() {
		return nil
	}
	have := map[string]bool{}
	for _, a := range plugin.Auths(agyCLIID) {
		if who := agyWho(a); who != "" {
			have[who] = true
		}
	}
	seen := map[string]bool{}
	var out []map[string]any
	add := func(a map[string]any) {
		rt, _, _ := strings.Cut(str(a["refresh"]), "|")
		who := agyWho(a)
		if a["type"] != "oauth" || rt == "" || seen[rt] || (who != "" && (have[who] || seen[who])) {
			return
		}
		seen[rt] = true
		if who != "" {
			seen[who] = true
		}
		out = append(out, a)
	}
	auths := plugin.Auths("antigravity")
	// the provider's first account first, then the rest by key
	keys := make([]string, 0, len(auths))
	for k := range auths {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keyBefore(keys[i], keys[j]) })
	for _, k := range keys {
		add(auths[k])
	}
	if mv := movers["antigravity"]; mv != nil && !Moved("antigravity") {
		if accts, err := mv.out(); err == nil {
			for _, m := range accts {
				add(m.Auth)
			}
		}
	}
	return out
}

// keyBefore puts a provider's bare key (its first account) before its
// "#…" ones, the rest in order.
func keyBefore(a, b string) bool {
	ah, bh := strings.Contains(a, "#"), strings.Contains(b, "#")
	if ah != bh {
		return !ah
	}
	return a < b
}

func agyWho(a map[string]any) string {
	who := str(a["accountId"])
	if who == "" {
		if md, ok := a["metadata"].(map[string]any); ok {
			who = str(md["email"])
		}
	}
	if who == "" {
		who = str(a["email"])
	}
	return strings.ToLower(strings.TrimSpace(who))
}

// agyCLIListed is whether this magpie has agy-cli in its plugin list, on
// or off: a user of it, whose own copy a move may bring up to date.
func agyCLIListed() bool {
	return slices.ContainsFunc(plugin.Load().Plugins, func(e plugin.Entry) bool { return plugin.PackageName(e.Spec) == agyCLIPackage })
}

// AgyMoveUsers are the accounts MoveToAgy would bring in, by email ("" for
// one that doesn't say), for the Providers page's line.
func AgyMoveUsers() []string {
	var out []string
	for _, a := range agyMoving() {
		out = append(out, agyWho(a))
	}
	return out
}

// AgyHasEvery reports whether Antigravity (local agy CLI) is signed in
// and has every account of the withdrawn Antigravity plugin, by email:
// then nothing is left to move, and the old plugin only sends requests
// agy-cli could. An old account with no email can't be matched, so it
// counts as not there. Account discovery being off changes nothing here:
// these are the user's own sign-ins.
func AgyHasEvery() bool {
	have := map[string]bool{}
	for _, a := range plugin.Auths(agyCLIID) {
		if who := agyWho(a); who != "" {
			have[who] = true
		}
	}
	if len(have) == 0 {
		return false
	}
	for _, a := range plugin.Auths("antigravity") {
		if a["type"] == "oauth" && !have[agyWho(a)] {
			return false
		}
	}
	return true
}

// MoveToAgy brings Antigravity's accounts into the user's agy-cli: the
// plugin brought up to the version that takes them and agy installed with
// it, then each account checked with agy and kept as agy-cli's. The old
// sign-ins are left as they are; one agy refuses is said, not moved. A
// magpie without agy-cli is told to use agy-tui: nothing is installed.
func MoveToAgy(ctx context.Context) ([]ImportedAccount, error) {
	if !agyCLIListed() {
		return nil, fmt.Errorf("Antigravity's accounts move only into the %s plugin already installed here, and it isn't: use %s for Antigravity (magpie plugin add %s)", agyCLIID, AgyTUIName, AgyTUIPackage)
	}
	accts := agyMoving()
	if len(accts) == 0 {
		return nil, errors.New("no Antigravity account is left to move")
	}
	if err := installPlugin(ctx, agyCLIPackage, agyCLIMin); err != nil {
		return nil, installFailed(agyCLIPackage, err)
	}
	pps, err := pluginProviders(ctx)
	if err != nil {
		return nil, err
	}
	found := false
	for _, p := range pps {
		if p.ID == agyCLIID {
			found = p.Importable
		}
	}
	if !found {
		return nil, fmt.Errorf("%s takes no Antigravity accounts", agyCLIPackage)
	}
	forgetAccountCaches()
	// agy is downloaded from Google and checks each account with Google,
	// so it goes the way Antigravity's requests went: where Google is
	// reached only through Antigravity's own proxy (magpie in a container
	// in China), going direct failed the install every time (huiqiang6 on
	// X). agy-cli keeps that proxy for its requests after the move too.
	if err := carryAgyProxy(accts); err != nil {
		return nil, err
	}
	ctx = Via(ctx, PluginID(agyCLIID))
	if agyCLIMissing(agyCLIID) != "" {
		if err := installAgy(ctx, agyCLIID); err != nil {
			return nil, err
		}
	}
	text, err := json.Marshal(accts)
	if err != nil {
		return nil, err
	}
	return importPlugin(ctx, PluginID(agyCLIID), []string{string(text)})
}

// carryAgyProxy gives agy-cli the proxy Antigravity's requests went
// through: Antigravity's own, when agy-cli has no account yet and no proxy
// of its own; and each moving account's, where agy-cli would take another
// for it and has none of the account's own. A proxy the user chose in
// agy-cli is kept.
func carryAgyProxy(accts []map[string]any) error {
	from, ok := agyProxyFrom()
	if !ok {
		return nil
	}
	id := PluginID(agyCLIID)
	f, err := read()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(f.Providers, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		f.Providers = append(f.Providers, Provider{ID: id})
		i = len(f.Providers) - 1
	}
	p := &f.Providers[i]
	changed := false
	if p.Proxy == "" && from.Proxy != "" && len(plugin.Auths(agyCLIID)) == 0 {
		p.Proxy, changed = from.Proxy, true
	}
	own := maps.Clone(p.AccountProxies)
	if own == nil {
		own = map[string]string{}
	}
	for _, a := range accts {
		k := accountKey(agyWho(a))
		want := from.AccountProxies[k]
		if want == "" {
			want = from.Proxy
		}
		if k != "" && want != "" && want != p.Proxy && own[k] == "" {
			own[k], changed = want, true
		}
	}
	if !changed {
		return nil
	}
	p.AccountProxies = normalAccountProxies(own)
	return storeKept(f) // carried over once, not the user's edit
}

// agyProxyFrom is where Antigravity's proxy is kept: under the id its
// accounts were served by (the plugin's own, "antigravity-plugin", while
// the built-in was beside it), the first of them that has one.
func agyProxyFrom() (Provider, bool) {
	for _, id := range []string{PluginID("antigravity"), "antigravity", "antigravity-plugin"} {
		if p, ok := storedPicks(id); ok && (p.Proxy != "" || len(p.AccountProxies) > 0) {
			return *p, true
		}
	}
	return Provider{}, false
}

// agyCLIMissing, installAgy and importPlugin are PluginCLIMissing,
// InstallPluginCLI and ImportPluginFiles, for tests to stand in for.
var (
	agyCLIMissing = PluginCLIMissing
	installAgy    = InstallPluginCLI
	importPlugin  = ImportPluginFiles
)
