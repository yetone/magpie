package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// longerUAFirst is known with each agent whose User-Agent goes on from
// another's put before that one. usage takes the first agent whose UA a
// product's name begins with, and "opencodereview" is Open Code Review's,
// though OpenCode's ("opencode") begins it too.
func longerUAFirst(known []usage.Known) []usage.Known {
	var out []usage.Known
	for _, k := range known {
		at := slices.IndexFunc(out, func(o usage.Known) bool {
			return slices.ContainsFunc(k.UA, func(long string) bool {
				return slices.ContainsFunc(o.UA, func(ua string) bool { return len(long) > len(ua) && strings.HasPrefix(long, ua) })
			})
		})
		if at < 0 {
			at = len(out)
		}
		out = slices.Insert(out, at, k)
	}
	return out
}

// The gateway knows each agent's requests by what this package says of it.
func init() {
	usage.Agents = func() []usage.Known {
		var out []usage.Known
		for _, a := range Clients() {
			out = append(out, usage.Known{ID: a.ID, Name: a.Name, Names: append([]string{a.ID}, a.Aliases...), UA: a.UA})
		}
		return longerUAFirst(out)
	}
	// the model that checks a Claude Code's actions in Manual mode
	gateway.ClaudeCheckFor = claudeCheckFor
	// a search's agent is any of the names the agent goes by
	sessions.AgentNames = func() map[string][]string {
		names := map[string][]string{}
		for _, a := range All() {
			names[a.ID] = append(append(names[a.ID], a.SharedName(), a.Name), a.Aliases...)
		}
		return names
	}
	// the Sessions page reads the sessions of the agents in WSL distros
	sessions.WSLHomes = wslHomes
	sessions.WSLRunning = WSLRunning
	sessions.WSLListed = wslAnswered
	sessions.WSLOff = func() bool { return !wslLooks() }
	// with the Codex desktop app and no codex CLI, the app's own resumes
	sessions.CodexApp = codexAppCLI
	// an agy conversation started on magpie's gateway is picked up again
	// there, with the variables and --model it was started with
	sessions.AgyStart = func() string {
		if a, _ := FindIn(local(), "agy"); a != nil && a.Launch != nil {
			return a.Launch()
		}
		return ""
	}
	sessions.WSLPi = wslPiOffPath
	// a comment sent to agy starts it as `magpie agy run` does: on
	// magpie's gateway, with its settings and model
	gateway.SendStart = func(id string) (env, args []string) {
		a := Starter(id)
		if a == nil {
			return nil, nil
		}
		s := a.Start()
		args = slices.Clone(s.Args)
		if s.Flag != "" && s.Model != "" {
			args = append(args, s.Flag, s.Model)
		}
		return s.Env, args
	}
	// a visitor's comment goes to Claude Code on the model it is set to
	// here, and only while it asks with magpie's key
	gateway.ClaudeWired = claudeWired
	// a Copilot CLI signed in inside a running distro (#723)
	provider.CopilotWSLDirs = copilotWSLDirs
	// the Codex app's app-server is restarted when magpie becomes Codex's
	// provider for its used-up ChatGPT account, and when it stops being it;
	// and when Codex is connected or disconnected, or its route otherwise
	// changes, so a running app sends where its config now says
	provider.CodexAppRoute = codexAppRoute
	provider.CodexBeforeAppEnd = codexRetagOpenThreads
	// but not when Codex's account is switched while its provider takes
	// no ChatGPT account: the app-server goes by none
	provider.CodexNoAccount = codexNoAccount
	// and whether the takeover was turned off by the user rather than
	// ended by the reset (Keep on ChatGPT, the sign-in ChatGPT, a Disconnect)
	// and when magpie's list is named for the Codex app after its
	// app-servers started, which list Codex's models alone till then
	provider.CodexAppDesk = func() time.Time {
		home, _ := homes()
		// asked every 3s too: DeskAt is zero with no list named for the
		// app (codex.desk_at, or codex.own_at with magpie Codex's provider)
		// or no catalog in Codex's config, and a profile's agent has none,
		// so the agent isn't built for those
		at := here(home)
		if codexProfileOnly(at) || stashShared()[at.key("codex.desk_at")] == "" && stashShared()[at.key("codex.own_at")] == "" {
			return time.Time{}
		}
		if c, _ := edit.GetTOMLTop(codexConfigAt(at), "model_catalog_json"); c == "" {
			return time.Time{}
		}
		a := codex(home)
		if a.DeskAt == nil {
			return time.Time{}
		}
		return a.DeskAt()
	}
	provider.CodexAppDeskList = func() string {
		home, _ := homes()
		a := codex(home)
		if a.DeskList == nil {
			return ""
		}
		return a.DeskList()
	}
	// and whether that list, wanted, is no longer named, for the
	// gateway's loop to write it again (KeepCodexDeskFresh)
	gateway.CodexDeskMissing = func() bool {
		home, _ := homes()
		if codexProfileOnly(here(home)) {
			return false
		}
		a := codex(home)
		return a.DeskMissing != nil && a.DeskMissing()
	}
	provider.CodexTakeoverOff = func() bool {
		home, _ := homes()
		a := codex(home)
		return a.AppOutOff != nil && a.AppOutOff()
	}
	// and when none starts in place of the one ended, the app is
	// reopened on Windows, where its stdout was held open
	provider.CodexAppOpen = codexAppOpen
	provider.CodexAppReopen = codexAppReopen
	provider.CodexAppCrashed = codexAppCrashed
	provider.CodexAppRelaunch = codexAppRelaunch
	// and the idle Antigravity app is quit and opened again around a
	// switch of agy's account the user picked (agy_app.go)
	if restartOnMac || restartOnWindows {
		provider.AgyAppQuit = agyAppQuit
	}
	// and whether agy has `agy usage`, which magpie reads the account agy
	// is on with by itself (agy_auto_read.go): its --version, kept per
	// binary
	provider.AgyVersion = func() string {
		home, _ := homes()
		return agy(home).InstalledVersion()
	}
	// and what the Codex app holds is read while Codex takes magpie's
	// models beside its sign-in, Codex switched off in magpie or not
	// Claude Code's own sign-in is left where the user put it while its
	// requests go through the gateway, which moves them to an account with
	// room by itself (oreoft on Discord)
	// pi's auth.json, where its own ChatGPT login is (provider/pi_login.go)
	provider.PiAuthPath = func() string {
		home, _ := homes()
		if home == "" {
			return ""
		}
		return filepath.Join(PiDir(home), "auth.json")
	}
	provider.ClaudeThroughMagpie = func() bool {
		home, _ := homes()
		at := here(home)
		return claudeRouted(at, filepath.Join(at.claudeDir(), "settings.json"))
	}
	provider.ClaudeFolderThroughMagpie = func(dir string) bool {
		home, _ := homes()
		return claudeRouted(place{home: home, dir: dir}, filepath.Join(dir, "settings.json"))
	}
	// and the codex the Codex app and the editor extensions carry, which
	// the backend's model list is asked for too: the app runs ahead of
	// npm's latest, and lists models no release asks for yet
	provider.CodexAppVersions = func() []string {
		home, _ := homes()
		var out []string
		for _, r := range codexReaders(here(home)) {
			if r.Kind != "cli" && r.Version != "" {
				out = append(out, r.Version)
			}
		}
		return out
	}
	// and whether every Codex that reads the catalogs magpie writes here
	// knows "audio" as an input kind (codexAudioAt)
	codexcat.ReadersTakeAudio = func() bool {
		home, _ := homes()
		return codexAudioAt(here(home))
	}
	provider.CodexHoldMatters = func() bool {
		home, _ := homes()
		a := codex(home)
		return a.HoldMatters != nil && a.HoldMatters()
	}
}

// codexConfigAt is the file the Codex agent built at the place goes by
// (its Path): config.toml, or magpie's profile file when Codex is wired
// through the profile alone.
func codexConfigAt(at place) string {
	if codexProfileOnly(at) {
		return filepath.Join(at.codexHome(), codexProfileFile)
	}
	return filepath.Join(at.codexHome(), "config.toml")
}

// codexAppRoute is where Codex's config sends it, as the app-server reads
// it at its start: the keys magpie writes for that, never one the Codex
// app writes itself (model, model_reasoning_effort); and whether magpie
// is Codex's provider for its used-up ChatGPT account (AppOut). Not known
// when Codex's config can't be read.
//
// The model list (model_catalog_json, the file and what it holds) is not
// in it. A change of route ends the app's app-server, and the ChatGPT app
// takes that as a crash and relaunches. The catalog follows magpie's names
// and the effort new sessions start at, which the app saves on each pick,
// so a route that hashed it ended the app every few minutes
// (indekkusu141209 on X, #4550). A new list is read at the app's next
// launch, and the Agents row offers a Restart for it (StaleCopies). The
// list named where none was is another matter (CodexAppDesk).
func codexAppRoute() (route string, out, known bool) {
	// asked every 3s for as long as magpie runs: the config looked at once
	// for its keys, not once for each (#1665)
	defer filememo.Hold()()
	home, _ := homes()
	at := here(home)
	// the agent itself, some 200 closures, is built only when it can be out
	path := codexConfigAt(at)
	// opened, not read: a config.toml of 1.5 MB (Codex keeps every
	// project's trust level in it) read whole every 3s was 1.55 GB of a
	// live magpie's 33 GB in 53 minutes; the keys below come from filememo
	if f, err := os.Open(path); err == nil {
		f.Close()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false, false
	}
	var b strings.Builder
	var mp string
	for _, k := range []string{"model_provider", "openai_base_url"} {
		v, _ := edit.GetTOMLTop(path, k)
		if k == "model_provider" {
			mp = v
		}
		b.WriteString(k + "=" + v + "\n")
	}
	// AppOut needs magpie as Codex's provider and codex.out marked
	// (codexIn): without either it is false, and the agent isn't built.
	// Built every 3s for that alone, it was a quarter of an idle magpie's
	// allocations (TestCodexAppRouteOutAsTheAgentSays)
	if mp == magpieID && stashShared()[at.key("codex.out")] == "1" {
		a := codex(home)
		out = a.AppOut != nil && a.AppOut()
	}
	t, _ := edit.GetTOMLTable(path, "model_providers."+magpieID)
	b.WriteString("magpie.base_url=" + t["base_url"] + "\n")
	// and, while magpie's table is Codex's provider, whether it requires
	// OpenAI auth, which decides whether the app has its ChatGPT account
	// at all (openaiAuth in codex.go): read as the app-server starts, like
	// the rest. The app-server reads the account of the provider Codex is
	// on (codex-rs account_state), so beside the sign-in, on Codex's
	// built-in provider, the key follows the account running out and
	// coming back (openaiAuth) with nothing for the app to read again:
	// counted there, it ended the app's app-server at the limit and again
	// at the reset, and the ChatGPT app showed an error and relaunched
	// each time (xiaoq6285 on Discord, #4550)
	if mp == magpieID {
		b.WriteString("magpie.requires_openai_auth=" + t["requires_openai_auth"] + "\n")
	}
	if out {
		b.WriteString(provider.CodexRouteOut)
	}
	return b.String(), out, true
}

// codexNoAccount is whether the provider Codex's config.toml names takes
// no ChatGPT account: a model_provider whose [model_providers] table
// doesn't say requires_openai_auth = true (magpie's with the user's own
// false, or magpie as the provider with no sign-in to keep). Codex then
// sends the table's own key and its app-server reads no account
// (codex-rs ModelProviderInfo::account_state, resolve_provider_auth), so
// switching the account in auth.json changes nothing a running Codex
// goes by. The built-in openai provider, a provider with no table here, a
// profile (which may name another provider) or a config that can't be
// read is false: those may go by the account.
func codexNoAccount() bool {
	defer filememo.Hold()()
	home, _ := homes()
	a := codex(home)
	if _, err := os.ReadFile(a.Path); err != nil {
		return false
	}
	if p, _ := edit.GetTOMLTop(a.Path, "profile"); p != "" {
		return false
	}
	id, _ := edit.GetTOMLTop(a.Path, "model_provider")
	if id == "" || id == "openai" {
		return false
	}
	t, err := edit.GetTOMLTable(a.Path, "model_providers."+id)
	if err != nil || t == nil {
		return false
	}
	return t["requires_openai_auth"] != "true"
}

// others are clients that reach the gateway without being agents magpie
// sets up: known only by their requests, to be drawn with a logo.
var others = []*Agent{
	{ID: "magpie", Name: "magpie", Icon: "magpie", UA: []string{"magpie"}},
	{ID: "curl", Name: "curl", Icon: "curl", UA: []string{"curl"}},
	// LobeHub reaches the gateway as a provider it was pointed at, with no
	// config magpie sets up. Its User-Agent names it, `lobehub/<version>`;
	// drawn with its logo on the Routing and Usage pages.
	{ID: "lobehub", Name: "LobeHub", Icon: "lobehub-color", UA: []string{"lobehub"}},
	// FlowDown (wiki.qaq.flow) and Bob (com.hezongyidev.Bob) set no
	// User-Agent of their own: FlowDown's sources have none, and Bob's
	// requests go out through the system's networking, which names the
	// app's executable first ("FlowDown/<build> CFNetwork/… Darwin/…").
	// Icons are the apps' own App Store icons (#shannnnnks on X).
	{ID: "flowdown", Name: "FlowDown", Icon: "flowdown-color", UA: []string{"flowdown"}},
	{ID: "bob", Name: "Bob", Icon: "bob-color", UA: []string{"bob/"}},
	// DimCode (dimcode.dev) says "DimCode/<version>", or "DimAgent/<version>"
	// to a provider set to send its identity (npm's dimagent 0.5.29,
	// resolveDimOAuthIdentityHeaders). It is arcships' own app, apart from
	// the Dim alpha magpie starts (dim.go); dimcode.dev's favicon is the
	// same mark as dim-color. Unknown, it read as the cube and "DimAgent"
	// on a Docker magpie's Routing page (Yayoi_no_yume on X)
	{ID: "dimcode", Name: "DimCode", Icon: "dim-color", UA: []string{"dimagent", "dimcode"}},
	// Kimi Code Desktop runs Kimi Code's engine on ~/.kimi-code, so it
	// reaches magpie through Kimi Code's config, under a client name of
	// its own ("kimi-code-desktop/…", jiabubu on Discord). Its icon is the
	// app's own, from KimiCode-1.2.1-win-x64.exe's build/icon.ico.
	{ID: "kimi-code-desktop", Name: "Kimi Code Desktop", Icon: "kimi-code-desktop", UA: []string{"kimi-code-desktop"}},
	// Kettu (kettu.sh) runs the user's own `codex app-server` with its name
	// as clientInfo, which Codex makes its originator and User-Agent
	// ("Kettu/0.169.0 (...)"), so its Codex turns were Kettu's and drawn
	// as the cube. The gateway counts those, with Codex's turn headers, as
	// Codex's now (codexForHost), as it does T3 Code's and Orca's; the name
	// is kept for the rest and for calls recorded before. Its icon is the
	// app's own build/icon.png, inside an SVG.
	{ID: "kettu", Name: "Kettu", Icon: "kettu-color", UA: []string{"kettu"}},
	// Raft (slock's raft-computer) runs Pi in each of its agents' folders;
	// Sessions lists those as Raft's (internal/sessions/raft.go), while
	// their requests say "pi (…)" and are Pi's
	{ID: "raft", Name: "Raft", Icon: "generic"},
	// The Amp usage plugin reports its calls under this client ID (#6158)
	{ID: "amp", Name: "Amp", Icon: "amp-color"},
	// CatPaw (Meituan's CatPaw IDE) runs its agent on its own models;
	// Sessions lists its conversations (internal/sessions/catpaw.go). Its
	// icon is the app's own, CatPawAI.icns of catpawai.dmg, cut to its tile
	// (KenyonCode on X)
	{ID: "catpaw", Name: "CatPaw", Icon: "catpaw"},
	// TeleAgent sessions can be present without a discoverable config account;
	// per-account agents use teleagent#uid while this names their shared source.
	{ID: "teleagent", Name: "TeleAgent", Icon: "teleagent-color"},
	// Proval (seoes/proval) is a code-review server the user points at a
	// model provider in its own web dashboard, kept in its database, so
	// there is no config magpie can write. Its model calls go out with the
	// User-Agent "Proval" and nothing after it (apps/api/src/agent/llm/
	// sender.ts, createLLMFetch), which is its id, matched whole as a name,
	// so it needs no UA prefix that a longer name could start with. Its
	// model list goes out as the OpenAI SDK's own ("OpenAI/JS 4.x"), which
	// only the key magpie-proval names. The icon is Proval's own mark,
	// packages/asset/mark.svg, its corners rounded as its dashboard draws it
	// (Norcleeh on Discord).
	{ID: "proval", Name: "Proval", Icon: "proval-color"},
	// Delta (delta.dev) is the Zed team's agent app: threads of agent
	// work over its own version control, run as a desktop app or in the
	// browser. Its model calls name it as their User-Agent's first word,
	// which reads "delta" and is its id, matched whole as a name, so no
	// UA prefix a longer name ("deltachat") could begin is needed.
	// Unknown, it was drawn as the cube under the name "Delta" (Chars
	// Whitney on Discord). The icon is delta.dev's own favicon.svg, one
	// tone, drawn as a mask in the text colour, as the site's dark-mode
	// style draws it white.
	{ID: "delta", Name: "Delta", Icon: "delta"},
	// Magpie Memory reading conversations into memories: its requests are
	// made as memdistill.Agent, by its token and never a User-Agent, and
	// drawn with the brain the Library's Memory tab has (the owner, 11-12)
	{ID: "memory", Name: "Memory", Icon: "memory"},
	// Hindsight (vectorize-io/hindsight) is an OpenAI-compatible memory
	// backend called by its own app and agent. It isn't an agent magpie
	// configures, but its requests are a first-class Usage and Routing client
	// drawn with Hindsight's own mark (#6177)
	{ID: "hindsight", Name: "Hindsight", Icon: "hindsight", Aliases: []string{"hindsight-agent"}, UA: []string{"hindsight"}},
}

// Clients is everyone whose requests the gateway knows by name: every
// agent, detected or not, and the others. It is what the Usage and
// Routing views draw a request's client with.
//
// It leaves WSL's distros unasked: their agents are never clients, and a
// wsl.exe that hangs held the Sessions and Usage pages' first open (Looks)
// and the gateway's naming of a request's agent for its timeouts, ~10s
// to 20s (shangyuan0818 on X).
func Clients() []*Agent { return ClientsIn(local()) }

// ClientsIn is Clients among all, a list of All() the caller has built
// already.
func ClientsIn(all []*Agent) []*Agent {
	var out []*Agent
	for _, a := range all {
		// a WSL agent's requests are its Windows twin's by their UA
		if a.WSL == "" && !a.Nested {
			out = append(out, a)
		}
	}
	return append(out, others...)
}

// All returns every agent magpie knows about, detected or not: its own,
// then those plugins add.
func All() []*Agent {
	home, cfg := homes()
	own := builtins(home, cfg)
	return append(own, pluggedAgents(home, own, nil)...)
}

// AllKnown is All() with the agents in WSL's distros as they were last
// listed: it starts a listing but never waits on wsl.exe, for a page's
// path (whether the Sessions page reads this machine's sessions), where a
// hung wsl.exe held the first open for its timeouts (shangyuan0818 on X).
func AllKnown() []*Agent {
	home, cfg := homes()
	own := onMachine(home, cfg)
	if wslLooks() {
		own = append(own, wslAgentsOf(wslDistrosWithin(0))...)
	}
	return append(own, pluggedAgents(home, own, nil)...)
}

func homes() (home, cfg string) {
	home, _ = os.UserHomeDir()
	cfg = appdir.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	return home, cfg
}

// builtins are the agents magpie has wiring of its own for.
func builtins(home, cfg string) []*Agent {
	return append(onMachine(home, cfg), wslAgents()...)
}

// local is All() without the agents in WSL distros, which wsl.exe is asked
// for: what start-up moves look in, on every command, `magpie version`
// too, and the moves came before WSL agents. A wsl.exe that hangs held each
// command 20s, its two listings' timeouts.
func local() []*Agent {
	home, cfg := homes()
	own := onMachine(home, cfg)
	return append(own, pluggedAgents(home, own, nil)...)
}

// Starter is the agent on this machine typed as q, by its id or an alias
// (no prefix: every argument after it is the agent's), that magpie starts
// from the command line (Agent.Start); nil for none.
func Starter(q string) *Agent {
	for _, a := range local() {
		if a.Start == nil {
			continue
		}
		if strings.EqualFold(a.ID, q) || slices.Contains(a.Aliases, strings.ToLower(q)) {
			return a
		}
	}
	return nil
}

// onMachine are builtins but those in WSL, and but those a plugin serves
// now (agentMovers).
func onMachine(home, cfg string) []*Agent { return dropMoved(onMachineAll(home, cfg)) }

// onMachineAll is onMachine with every built-in.
func onMachineAll(home, cfg string) []*Agent {
	return append([]*Agent{
		claude(home),
		ccHaha(home),
		claudeDesktop(home),
		claudeScience(),
		codex(home),
		gemini(home),
		agy(home),
		dim(home),
		antigravity(home),
		opencode(home, cfg),
		openChamber(home, cfg),
		mimocode(home, cfg),
		deveco(home, cfg),
		pi(home),
		stepcode(home),
		mothx(home),
		penguin(home),
		aside(home),
		omo(home),
		primeAgent(home),
		mu(home),
		feynman(home),
		goose(home, cfg),
		cursor(home),
		cursorLocal(),
		zed(home, cfg),
		vscode(home, cfg),
		vscodeInsidersAgent(home, cfg),
		vscodium(home, cfg),
		zooCode(home, cfg),
		copilotJetBrains(home),
		air(home, cfg),
		airIDE(home, cfg),
		copilot(home, cfg),
		copilotApp(home),
		crush(home, cfg),
		dsh(home),
		dshDesktop(home),
		dsbot(home),
		reasonix(home),
		commandCode(home),
		fx(home),
		omp(home),
		devin(home, cfg),
		hermes(home),
		morph(home),
		kimi(home),
		qwen(home),
		muse(cfg),
		oi(cfg),
		empryo(home),
		nanobot(home),
		miniq(home),
		paimon(home),
		ante(home),
		astrbot(home),
		qwenpaw(home),
		openClaw(home),
		jcode(home),
		vibe(home),
		bub(home),
		miniMax(home),
		droid(home),
		cline(home),
		qoder(home),
		qoderCN(home),
		grok(home),
		kigi(home),
		grokApp(home),
		zcode(home),
		workbuddy(home),
		workbuddyAI(home),
		codebuddy(home),
		pencil(home),
		infinitary(home, cfg),
		claudeOffice(home),
		paseo(home),
		openPencil(home, cfg),
		openBot(home, cfg),
		craftAgents(home),
		obsidian(home, cfg),
		tuanjieCowork(home),
		newMax(home),
		popAgent(home),
		piDesktop(home),
		piRoam(home),
		liveAgent(home),
		raycast(home),
		tinycast(home),
		wox(home),
		juggler(home, cfg),
		nextai(home, cfg),
		deeptutor(home, cfg),
		kiroCrew(home),
		t3code(home),
		orca(home, cfg),
		openMausBot(home),
		avibe(home),
		kun(home),
		nowledgeMem(home),
		hanako(home),
		atomcode(home),
		ocr(home),
		snow(home),
		alma(),
		shelley(home),
		cindy(),
		aionui(),
		cherryStudio(home),
		lody(home),
	}, append(append(append(append(append(ompProfiles(home), miniMaxProfiles(home)...), qwenpawAgents(home)...), hermesProfileAgents(home)...), claudeDirAgents(home)...), teleAgentAgentsAt(home, cfg)...)...)
}

// ---- accessors -------------------------------------------------------------

func jsonGet(path, key string) func() string {
	return func() string { v, _ := edit.GetJSON(path, key); return v }
}

func jsonSet(path, key string) func(string) error {
	return func(v string) error {
		if v == "" {
			return edit.DelJSON(path, key)
		}
		return edit.SetJSON(path, edit.KV{Path: key, Value: v})
	}
}

// usesMagpie reports whether any of the values is a magpie/… reference.
func usesMagpie(vals ...string) bool {
	for _, v := range vals {
		if strings.HasPrefix(v, magpieID+"/") {
			return true
		}
	}
	return false
}

// prefixed is an agent's Spelled whose values of magpie's are all
// magpie/<ref>, as its provider/model names them.
func prefixed(v string) bool { return strings.HasPrefix(v, magpieID+"/") }

// openCodeSpelled is the Spelled of an OpenCode config at path: magpie's
// provider, or one of the file's own that sends to magpie's gateway (v1),
// as openCodeRef names a model there.
func openCodeSpelled(path string, v1 func() string) func(string) bool {
	return func(v string) bool {
		if prefixed(v) {
			return true
		}
		v, _ = openCodeCut(v)
		p, ref, ok := strings.Cut(v, "/")
		if !ok || p == "" {
			return false
		}
		if !strings.Contains(p, ".") {
			return sameGateway(openCodeBaseURL(path, p), v1())
		}
		return ownGatewayProvider(path, ref, v1()) == p
	}
}

// openCodeBaseURL is the base URL of the provider named p in an OpenCode
// config at path. OpenCode 2 keeps a provider under providers, its base
// URL in settings, and reads one there before the same name under
// provider, OpenCode 1's spelling (packages/core/src/config/normalize.ts,
// mergeMaps, at v2.1.4); OpenChamber's provider form saves one there and
// takes it out of provider (#3915).
func openCodeBaseURL(path, p string) string {
	if edit.HasJSON(path, "providers."+p) {
		base, _ := edit.GetJSON(path, "providers."+p+".settings.baseURL")
		return base
	}
	base, _ := edit.GetJSON(path, "provider."+p+".options.baseURL")
	return base
}

// pair joins a provider field and a model field into one "provider/model"
// value, which is how OpenCode already spells it and how people think of it.
func pairGet(get func(string) (string, bool), pKey, mKey string) func() string {
	return func() string {
		p, _ := get(pKey)
		m, _ := get(mKey)
		switch {
		case m == "":
			return ""
		case p == "":
			return m
		}
		return p + "/" + m
	}
}

// magpieEffort is the reasoning_effort of the models.<type> object obj in
// Crush's data file when magpie set it: the object names magpie's provider
// and has no field but provider, model and reasoning_effort, which is all
// magpie ever writes there. An object Crush's picker saved is not magpie's.
func magpieEffort(data, obj, magpieID string) (string, bool) {
	raw, ok := edit.GetJSON(data, obj)
	if !ok {
		return "", false
	}
	var cur map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &cur) != nil {
		return "", false
	}
	var prov, effort string
	for k, v := range cur {
		switch k {
		case "provider":
			json.Unmarshal(v, &prov)
		case "model":
		case "reasoning_effort":
			json.Unmarshal(v, &effort)
		default:
			return "", false
		}
	}
	if prov != magpieID || effort == "" {
		return "", false
	}
	return effort, true
}

func pairSet(set func(...edit.KV) error, pKey, mKey string) func(string) error {
	return func(v string) error {
		p, m, ok := strings.Cut(v, "/")
		if !ok || p == "" || m == "" {
			return fmt.Errorf("expected provider/model, got %q", v)
		}
		return set(edit.KV{Path: pKey, Value: p}, edit.KV{Path: mKey, Value: m})
	}
}

func hostOf(u string) string { return provider.HostOf(u) }

// ---- option builders -------------------------------------------------------

func options(models []catalog.Model, prefix string) []Option {
	out := make([]Option, 0, len(models))
	for _, m := range models {
		out = append(out, Option{Value: prefix + m.ID, Note: m.Name, Icon: modelIcon(m.Provider, m.ID)})
	}
	return out
}

func static(vals ...string) []Option {
	out := make([]Option, len(vals))
	for i, v := range vals {
		out[i] = Option{Value: v}
	}
	return out
}

// ownOptions lists provider/model pairs an agent reaches on its own: the
// providers in its auth file, plus whatever the current value already uses.
func ownOptions(authFile string, cur string, extra ...string) []Option {
	return ownOptionsFrom(nil, authFile, cur, extra...)
}

// ownOptionsFrom is ownOptions for an agent with a model registry of its
// own (Pi, omp: nativemodels.go): a provider's models are the registry's
// when it has them, else models.dev's, and for openai-codex, which
// models.dev doesn't list, Codex CLI's (#709).
func ownOptionsFrom(native func(p string) []catalog.Model, authFile string, cur string, extra ...string) []Option {
	set := map[string]bool{}
	for _, p := range extra {
		set[p] = true
	}
	if p, _, ok := strings.Cut(cur, "/"); ok && p != magpieID {
		set[p] = true
	}
	if b, err := readOwnAuth(authFile); err == nil {
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) == nil {
			for k := range m {
				set[k] = true
			}
		}
	}
	providers := make([]string, 0, len(set))
	for p := range set {
		providers = append(providers, p)
	}
	sort.Strings(providers)
	var out []Option
	for _, p := range providers {
		if native == nil {
			out = append(out, ownBuilt.shared(p, func() []Option { return ownProvider(nil, p) })...)
		} else {
			out = append(out, ownProvider(native, p)...)
		}
	}
	return out
}

// ownBuilt is ownProvider's options built last per provider, for agents
// without a registry of their own: Goose's model field asked them each
// poll, for the picker and again for Drift, each provider's models made
// into options anew, 20 MB of forty polls with real accounts.
var ownBuilt stampedLists[Option]

// ownProvider is the options of one provider an agent reaches on its own.
func ownProvider(native func(p string) []catalog.Model, p string) []Option {
	name := catalog.ProviderName(p)
	if name == "" {
		name = nativeProviderNames[p]
	}
	if name == "" {
		name = p
	}
	var ms []catalog.Model
	if native != nil {
		ms = native(p)
	}
	if len(ms) == 0 {
		ms = catalog.Provider(p)
	}
	if len(ms) == 0 {
		ms = codexServed(p)
	}
	opts := group(name, options(ms, p+"/"))
	ic := providerIcon(p)
	for i := range opts {
		opts[i].GroupIcon = ic
		// asked of the vendor on the agent's own sign-in or key: picked on
		// a connected agent it takes the agent off magpie, which the
		// picker says and asks first (maxleebeta: Pi's own OpenCode Go
		// model turned 「接入」 off, with nothing said)
		opts[i].Direct = name
	}
	return opts
}

// ---- agents ----------------------------------------------------------------

// magpieProviderJSON is the provider block agents with JSON configs get.
func magpieProviderJSON(shape string) any {
	return magpieProviderJSONFor(shape, shape)
}

// magpieProviderJSONFor is magpieProviderJSON for an agent whose catalog is
// narrowed under a different id than its config shape (mimocode shares
// OpenCode's shape but is seen as itself by magpie visible).
func magpieProviderJSONFor(shape, catalog string) any {
	return magpieProviderJSONAt(shape, catalog, gateway.URL())
}

// magpieProviderJSONAt is magpieProviderJSONFor for an agent that reaches
// openCodeLimit is a model's limit as OpenCode is told it. OpenCode's
// limit has three sizes (packages/schema/src/config/provider.ts, and
// OpenCode 1's models.dev schema): context, the window prompt and
// reply share; input, the most a prompt may hold, which it compacts by
// (core's session/compaction.ts inputWindow, the least of the two;
// OpenCode 1's isOverflow takes it over context less output); and
// output. m.Context is the prompt's, models.dev's input limit where it
// gives one, so a model with both is told both as models.dev gives them:
// gpt-6.2-sol's {context:1050000, input:922000, output:128000}, where
// OpenCode was told the input limit as its context and no input
// (Nepsama1337 on X). A window with no larger context beside it in
// models.dev (one the user typed, one a vendor's list gives) is the
// context alone, as before.
func openCodeLimit(m catalog.Model) map[string]any {
	if whole := catalog.WholeOf(m.ID, m.Context); whole > m.Context {
		return map[string]any{"context": whole, "input": m.Context, "output": maxTokens(m)}
	}
	return map[string]any{"context": m.Context, "output": maxTokens(m)}
}

// openCodeKinds are the input kinds OpenCode's config takes for a model
// (its modalities enum, models.dev's words).
var openCodeKinds = []string{"text", "image", "audio", "video", "pdf"}

// openCodeInputs is a model's input as OpenCode is told it: text, image
// when it sees, and the audio, video and pdf its source listed (Gemini's,
// Parlevent_ on X: OpenCode was told text and image alone), in OpenCode's
// order. nil, nothing said, for a model that takes text alone, as before.
func openCodeInputs(m catalog.Model) []string {
	var in []string
	for _, k := range openCodeKinds {
		switch {
		case k == "text":
		case k == "image" && m.Images:
		case k != "image" && slices.Contains(m.InputModalities, k):
		default:
			continue
		}
		in = append(in, k)
	}
	if len(in) == 1 {
		return nil
	}
	return in
}

// the gateway at gw: one in a WSL distro under NAT (see wsl.go).
func magpieProviderJSONAt(shape, catalog, gw string) any {
	return magpieProviderJSONOn(shape, catalog, gw, "")
}

// magpieProviderJSONOn is magpieProviderJSONAt with OpenCode's provider on
// the protocol api, "" for Chat Completions (opencode_protocol.go).
func magpieProviderJSONOn(shape, catalog, gw, api string) any {
	models := magpieModels(catalog) // the catalog is the agent's
	switch shape {
	case "opencode":
		// models in the order magpieModels has them (#4575): OpenCode lists
		// the models in the file's key order, and a map's keys marshal
		// sorted — the variants under each kept theirs since #713
		ms := orderedJSON{}
		for _, m := range models {
			e := map[string]any{"name": m.Name}
			// modalities alone says a model takes images: OpenCode 1 takes
			// its image input from them, and its attachment flag, which
			// nothing of OpenCode 1.18 reads, is a legacy field OpenCode 2
			// drops with a WARN per model on every load (#2209)
			if in := openCodeInputs(m); in != nil {
				e["modalities"] = map[string]any{"input": in, "output": []string{"text"}}
			}
			// without it OpenCode doesn't know when to compact, and a
			// group's context (magpie group set … context=) never reaches
			// it; keep a known output even with no known window. OpenCode 1
			// requires both sizes, with 0 its own unknown-window default.
			if m.Context > 0 || m.Output > 0 {
				e["limit"] = openCodeLimit(m)
			}
			if openCodeReasons(m) {
				e["reasoning"] = true
			}
			e["variants"] = openCodeModelVariants(m, api)
			// each model on its own API: one not on the provider's names
			// its package, models.dev's per-model provider.npm, which
			// OpenCode 2 reads as the model's package (migrate.ts)
			if own := openCodeAPIOf(m, api); api == openCodeEach && own != "" {
				e["provider"] = map[string]any{"npm": openCodePackages[own]}
			}
			// OpenCode counts a session's cost by it, in USD per million
			// tokens (models.dev's cost; OpenCode 2.0.25 reads input,
			// output, cache_read, cache_write), and counted 0 without it
			if p := m.Price; p != nil {
				e["cost"] = map[string]any{"input": p.Input, "output": p.Output, "cache_read": p.CacheRead, "cache_write": p.CacheWrite}
			}
			ms = append(ms, jsonPair{m.ID, e})
		}
		// setCacheKey: without it OpenCode sends no prompt_cache_key, and an
		// upstream that caches by it misses every turn (#5468): OpenCode
		// 2.1.4 and later read it as compatibility.supportsPromptCacheKey
		// (v1/config/migrate.ts) and send the session's prompt_cache_key,
		// OpenCode 1 its camelCase promptCacheKey (the gateway's
		// cacheKeyCamel), and 2.0.25 leaves it be. A setCacheKey of the
		// user's own stays (openCodeKept)
		return map[string]any{"npm": openCodePackages[api], "name": "magpie",
			"options": map[string]any{"baseURL": gw + "/v1", "apiKey": openCodeKeyAt(catalog, gw), "setCacheKey": true}, "models": ms}
	case "crush":
		var ms []map[string]any
		for _, m := range models {
			window := m.Context
			if window == 0 {
				window = unknownWindow(200000)
			}
			// without it Crush caps every reply at 16384 tokens, a model
			// that can write more of them never asked for it; an output
			// above the window is cut to it, as it is for every other
			// agent magpie hands a limit to
			tokens := maxTokens(m)
			if tokens == 0 {
				tokens = 16384
			}
			// supports_attachments is catwalk's word for image input
			// (Crush 0.99 reads it as capabilities.vision); without it
			// Crush's view tool, file picker and prompt drop every image
			// for a model that takes them (Novello42 on X, #6515)
			cm := map[string]any{"id": m.ID, "name": m.Name, "context_window": window, "default_max_tokens": tokens,
				"can_reason": len(m.Efforts) > 0, "supports_attachments": m.Images}
			// Crush counts a session's cost by it (catwalk's cost_per_1m_*,
			// Crush 0.39.3): in_cached is a cache write, out_cached a read
			if p := m.Price; p != nil {
				cm["cost_per_1m_in"], cm["cost_per_1m_out"] = p.Input, p.Output
				cm["cost_per_1m_in_cached"], cm["cost_per_1m_out_cached"] = p.CacheWrite, p.CacheRead
			}
			ms = append(ms, cm)
		}
		if ms == nil {
			ms = []map[string]any{}
		}
		// a type the user set in place of openai stays (protocolKept)
		return map[string]any{"type": "openai", "name": "magpie", "base_url": gw + "/v1", "api_key": keyAt(gw), "models": ms}
	case "pi":
		return piProviderOn(catalog, models, gw, "")
	}
	return nil
}

// piBlockKept is theirsKept for magpie's provider in a Pi models.json at
// path, where a sendSessionAffinityHeaders the file already has, the
// user's own or pi-cache-optimizer's (#1103), stays as it is, as does a
// model's maxTokens the user typed there (piOutputsKept), and an api they
// set for the provider or a model (piAPIsKept). path is the file's own,
// never its text in memory (place.once): the two keep records by it.
func piBlockKept(path string, value func() any) func() any {
	return theirsKept(path, "providers."+magpieID, func() any {
		v := value()
		piOutputsKept(path, v)
		piAPIsKept(place{}, path, v)
		if !edit.HasJSON(path, "providers."+magpieID+".compat.sendSessionAffinityHeaders") {
			return v
		}
		if m, ok := v.(map[string]any); ok {
			if c, ok := m["compat"].(map[string]any); ok {
				delete(c, "sendSessionAffinityHeaders")
				if len(c) == 0 {
					delete(m, "compat")
				}
			}
		}
		return v
	}, "models")
}

// openCodeKept is theirsKept for magpie's provider in an OpenCode config at
// path: magpie's models are its own, written whole, but a variant the user
// put on one of them stays (#2379), where it is or after magpie's, and one
// they wrote over under a name of magpie's stays theirs. A variant as magpie
// writes it under its name is magpie's: one the model has no longer, a
// level gone or a fast mode lost, goes.
//
// A setCacheKey the file has already is the user's, false too (#5468), and
// so is a model's limit.output they typed there (openCodeOutputsKept).
func openCodeKept(path string, value func() any) func() any {
	return theirsKept(path, "provider."+magpieID, func() any {
		v := value()
		if block, ok := v.(map[string]any); ok {
			if ms, ok := block["models"].(orderedJSON); ok {
				openCodeOutputsKept(path, ms)
			}
		}
		if edit.HasJSON(path, "provider."+magpieID+".options.setCacheKey") {
			v = withoutOption(v, "options", "setCacheKey")
		}
		raw, ok := edit.GetJSON(path, "provider."+magpieID+".models")
		if !ok {
			return v
		}
		var have map[string]json.RawMessage
		block, _ := v.(map[string]any)
		ms, _ := block["models"].(orderedJSON)
		if json.Unmarshal([]byte(raw), &have) != nil || ms == nil {
			return v
		}
		for id, h := range have {
			i := slices.IndexFunc(ms, func(p jsonPair) bool { return p.k == id })
			if i < 0 {
				continue
			}
			e, _ := ms[i].v.(map[string]any)
			ours, ok := e["variants"].(orderedJSON)
			var was struct {
				Variants json.RawMessage `json:"variants"`
			}
			if !ok || json.Unmarshal(h, &was) != nil || len(was.Variants) == 0 {
				continue
			}
			for _, p := range objectPairs(was.Variants) {
				if sameJSON(string(p.v.(json.RawMessage)), openCodeVariant(p.k)) || openCodeMessagesOwnRaw(p.k, p.v.(json.RawMessage)) {
					continue
				}
				if i := slices.IndexFunc(ours, func(o jsonPair) bool { return o.k == p.k }); i >= 0 {
					ours[i].v = p.v
				} else {
					ours = append(ours, p)
				}
			}
			e["variants"] = ours
		}
		return v
	}, "models")
}

// withoutOption is magpie's provider block v without key in its object
// under in, for a value the user set there themselves: a copy, so a block
// another writer holds is left as it was; in goes when nothing else is in it.
func withoutOption(v any, in, key string) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	o, ok := m[in].(map[string]any)
	if !ok {
		return v
	}
	out := maps.Clone(m)
	o = maps.Clone(o)
	delete(o, key)
	if len(o) == 0 {
		delete(out, in)
	} else {
		out[in] = o
	}
	return out
}

// objectPairs are a JSON object's keys and values in the order it lists
// them; none when it is not an object.
func objectPairs(raw []byte) orderedJSON {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out orderedJSON
	for d.More() {
		t, err := d.Token()
		k, ok := t.(string)
		var v json.RawMessage
		if err != nil || !ok || d.Decode(&v) != nil {
			return nil
		}
		out = append(out, jsonPair{k, v})
	}
	return out
}

// piAsked is m as agentID's models.json can ask it: without the Gemini API
// where nothing that reads the file can be trusted to stream
// google-generative-ai, so such a model stays on the provider's Chat,
// which the gateway translates.
//
//   - StepCode registers no google-generative-ai stream, only Pi's
//     anthropic-messages, openai-completions and openai-responses
//     (packages/providers/src/compat.ts BUILTIN_APIS, Step-Code at
//     90a57820), though its docs list it (#3282).
//   - Pi's own agent folder is read by every app that runs Pi's SDK on it,
//     not by Pi alone. Raft (slock's raft-daemon, the Pi runtime of its
//     agents) opens ~/.pi/agent/models.json (or PI_CODING_AGENT_DIR's) and
//     hands every request its own fetch (installProviderHttpClient), which
//     pi-ai's Google adapter refuses before sending: "Custom fetch is not
//     supported by the Google Generative AI adapter" (pi-ai 0.83.0 and
//     1.4.0, api/google-generative-ai.js; yunfei9958 on X). Per-request
//     fetch is a feature of Pi's SDK, so any other host of it can do the
//     same. OmO's and Prime Agent's folders are their own, and keep it.
//   - mu (mu.go) is Pi 1.4.0 itself, and its desktop app runs that Pi on
//     the same folder through a host of its own (desktop/scripts/kyrn,
//     qybaihe/mu b71cd18) that magpie hasn't tried with Gemini's API, so
//     it goes the way Pi's folder does.
//   - Feynman (feynman.go) runs its bundled Pi 1.7.0 on its own folder,
//     with extensions of its own (Pi packages it installs) that magpie
//     hasn't tried with Gemini's API, so it goes the way Pi's folder does.
//   - Pi Roam (piroam.go) asks through a pi-ai and a harness of its own,
//     which magpie hasn't tried with Gemini's API either.
//
// Google's Interactions API (catalog.Model.Interactions) is Pi's own
// folder's alone, and its callers hand it a model with Interactions only
// where that folder's every reader streams it (place.piInteractions).
// Every other folder's model stays on what it had: OmO, Prime Agent, mu,
// Feynman, StepCode and Aside run a Pi of their own that magpie hasn't
// tried there.
func piAsked(agentID string, m catalog.Model) catalog.Model {
	if agentID == "stepcode" || agentID == "pi" || agentID == piRoamID || agentID == "mu" || agentID == "feynman" {
		m.APIs = slices.DeleteFunc(slices.Clone(m.APIs), func(a string) bool { return a == string(provider.Gemini) })
	}
	if agentID != "pi" {
		m.Interactions = false
	}
	return m
}

// piInteractionsSince is the first Pi whose pi-ai has google-interactions
// (pi-ai 1.9.0's api/google-interactions.js; Pi 1.8.0 has no such api).
const piInteractionsSince = "1.9.0"

// piVersion is the version of the pi on PATH, "" when not known; a var so
// tests can set it.
var piVersion = func() string { return (&Agent{ID: "pi", Bin: "pi"}).InstalledVersion() }

// piInteractions says magpie's models in agent id's Pi models.json at p
// can be on google-interactions: Pi's own folder on this machine, the pi
// on PATH of 1.9.0 or later (an unknown version isn't), and no Raft here.
// Raft's daemon reads the same folder with its own pi-ai, 0.83.0 in
// @botiverse/raft-daemon 1.0.17, which has no google-interactions and
// throws "No API provider registered" on such a model, where on Chat it
// worked; a folder whose Raft can't be looked for counts as Raft's. A
// WSL distro's Pi isn't tried, so it stays on Chat.
func (p place) piInteractions(id string) bool {
	if id != "pi" || p.spell != nil || p.gen || p.cold {
		return false
	}
	if _, err := os.Stat(sessions.SlockDir()); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	v := piVersion()
	return v != "" && !Newer(piInteractionsSince, v)
}

// withoutInteractions is models with none on Google's Interactions API.
func withoutInteractions(models []catalog.Model) []catalog.Model {
	if !slices.ContainsFunc(models, func(m catalog.Model) bool { return m.Interactions }) {
		return models
	}
	out := slices.Clone(models)
	for i := range out {
		out[i].Interactions = false
	}
	return out
}

// piInteractionsKeyed has Pi send the gateway key as an Authorization
// header (the provider's authHeader) when block, magpie's provider in a Pi
// models.json, has a model on google-interactions. pi-ai's
// google-interactions sends only the headers it is handed and throws "No
// credentials for provider" without an Authorization among them: unlike
// Pi's other APIs it doesn't send the provider's apiKey itself. A model's
// own headers aren't among them from pi-ai 1.10.0, the provider's
// authHeader is from 1.9.0 (and is known to Raft's 0.83.0); Pi's Chat
// models then send the same Authorization they send anyway.
func piInteractionsKeyed(block map[string]any) {
	ms, _ := block["models"].([]map[string]any)
	if slices.ContainsFunc(ms, func(e map[string]any) bool { return e["api"] == piInteractionsAPI }) {
		block["authHeader"] = true
	}
}

// piAuthHeaderOff says the user turned magpie's provider's authHeader off
// in the Pi models.json at path. That value is theirs and stays, and
// without it google-interactions has no key, so no model goes there.
func piAuthHeaderOff(path string) bool {
	v, ok := edit.GetJSON(path, "providers."+magpieID+".authHeader")
	return ok && strings.TrimSpace(v) == "false"
}

// piInteractionsAPI is pi-ai's name for Google's Interactions API, which
// it sends to `${baseUrl}/interactions:createPerUserQuota`, the gateway's
// /v1beta/interactions:createPerUserQuota.
const piInteractionsAPI = "google-interactions"

// piModelJSON is one of magpie's models as an entry of Pi's models.json.
// native selects the model's preferred gateway API (its own api and
// baseUrl); without it the model is left on the provider's
// openai-completions (Pencil, pencil.go).
func piModelJSON(m catalog.Model, gw string, native bool) map[string]any {
	return piModelOn(m, gw, native, "")
}

// piResponsesCompat is the compat of a model Pi asks on OpenAI's Responses
// API. supportsStrictMode has pi-ai say strict: false on an ordinary tool:
// strict left out is taken as a strict-mode schema, every property
// required, optional ones filled (#3055). A model served on Responses
// itself (GPT on a ChatGPT sign-in, OpenAI's API or Copilot's) is told
// supportsOpenAIGrammarTools too, as pi-ai's own catalog tells every such
// model: a tool with a grammar (Pi's codemode) then goes as the custom
// lark tool Codex's own exec is, its input the code as written. Without
// it codemode went as a function taking {"code": string}, raw JavaScript
// escaped into a JSON string under a description that says "not JSON",
// and GPT on Codex wrote millions of characters of blank space into it
// until Pi gave up (我只会玩单机 on Discord). A model on Responses only as
// the user picked it for the provider (Claude, GLM) isn't: its custom
// tool would be translated back into the same function anyway.
func piResponsesCompat(m catalog.Model) map[string]any {
	c := map[string]any{"supportsStrictMode": true}
	if slices.Contains(m.APIs, string(provider.Responses)) {
		c["supportsOpenAIGrammarTools"] = true
	}
	return c
}

// piModelOn is piModelJSON for a provider block whose api the user picked
// in Pi's row (piProtocolField): on is that api, every model asked on it,
// "" for each on its own as piModelJSON has it. A model on the provider's
// api names none of its own; on anthropic-messages each names the gateway's
// root, as Anthropic's SDK adds the /v1 the provider's baseUrl has.
func piModelOn(m catalog.Model, gw string, native bool, on string) map[string]any {
	// reasoning lets Pi offer its thinking levels for the model: as
	// /v1/models says it (provider.Entry.Thinks), so one that thinks with
	// no levels magpie knows (Trae CN's kimi-k3-max, #2380) is offered
	// Pi's own off to high, which the gateway fits to the model, where
	// it had off alone
	e := map[string]any{"id": m.ID, "name": m.Name, "reasoning": m.Reasoning || len(m.Efforts) > 0}
	// each model is asked on the API its provider speaks natively,
	// so the gateway relays what Pi sent as it is instead of
	// translating Chat. One served on OpenAI's Responses API alone,
	// or best there (a ChatGPT sign-in, GPT on OpenAI's API or
	// Copilot's), goes to baseUrl/responses; one on Anthropic's
	// Messages API alone to the gateway's /v1/messages (Anthropic's
	// SDK adds the /v1). A Claude that thinks only adaptively is
	// told so: Pi would otherwise ask it for a thinking budget,
	// which it turns away. So are GLM-5.2/5.3 and Gemini 3 and
	// later, whose xhigh and max pi-ai's budget clamps to high
	// (gateway.AsksAdaptively, as dsh's; #6778).
	switch {
	case on == "openai-completions":
	case on == "openai-responses":
		e["compat"] = piResponsesCompat(m)
	case on == "anthropic-messages":
		e["api"], e["baseUrl"] = on, gw
		if gateway.AsksAdaptively(m.ID) {
			e["compat"] = map[string]any{"forceAdaptiveThinking": true}
		}
	case !native:
	case m.Interactions:
		// a model the gateway asks on Copilot's own Interactions API
		// (wv4kvKSQAWfm4Nq on X): Pi's request is relayed there as Pi
		// sent it, its thought signatures among it, where on Chat it
		// was translated twice; set for Pi's own folder alone (piAsked)
		e["api"], e["baseUrl"] = piInteractionsAPI, gw+"/v1beta"
	case slices.Contains(m.APIs, string(provider.Gemini)):
		// first, as a Gemini model a relay also serves on Messages is
		// listed there too (provider.AgentGemini); Pi's own folder has
		// it taken out (piAsked)
		e["api"], e["baseUrl"] = "google-generative-ai", gw+"/v1beta"
	case slices.Contains(m.APIs, string(provider.Responses)):
		// strict left out of a tool of a turn asked there is taken as a
		// strict-mode schema, every property required, optional ones
		// filled (#3055): pi-ai says strict: false on an ordinary tool
		// only when the model's compat says so
		e["api"] = "openai-responses"
		e["compat"] = piResponsesCompat(m)
	case slices.Contains(m.APIs, string(provider.Anthropic)):
		e["api"], e["baseUrl"] = "anthropic-messages", gw
		if gateway.AsksAdaptively(m.ID) {
			e["compat"] = map[string]any{"forceAdaptiveThinking": true}
		}
	}
	if m.Images {
		e["input"] = []string{"text", "image"}
	}
	// the api it is asked on, its own or the provider's
	api := e["api"]
	if api == nil && on != "" {
		api = on
	}
	if levels := piThinkingLevels(m.Efforts, api == "anthropic-messages" && gateway.ThinksOnlyWhenAsked(m.ID)); levels != nil {
		// on google-generative-ai Pi resolves a level through the map to
		// one of Gemini's four (pi-ai's resolveGoogleThinkingLevel) and
		// throws before sending on any other name, so a level the model
		// calls something else (xhigh, max) is hidden there (#3282); on
		// google-interactions, a Pi of 1.9.0 on, the same resolver takes
		// xhigh too
		if named := map[any][]string{"google-generative-ai": {"minimal", "low", "medium", "high"}, piInteractionsAPI: {"minimal", "low", "medium", "high", "xhigh"}}[e["api"]]; named != nil {
			for l, v := range levels {
				if s, ok := v.(string); ok && l != "off" && !slices.Contains(named, strings.ToLower(s)) {
					levels[l] = nil
				}
			}
		}
		e["thinkingLevelMap"] = levels
	}
	// without it Pi takes every model for a 128K one, and compacts
	// a 272K or 922K one long before it has to
	if m.Context > 0 {
		e["contextWindow"] = m.Context
	}
	// without it Pi caps every reply at 16384 tokens, a model
	// that can write 128K included
	if m.Output > 0 {
		e["maxTokens"] = maxTokens(m)
	}
	// Pi shows a call's cost by it, and weighs warming a model's cache by
	// it and promptCache (#781): without either it warms nothing
	if m.Price != nil {
		e["cost"] = map[string]any{"input": m.Price.Input, "output": m.Price.Output, "cacheRead": m.Price.CacheRead, "cacheWrite": m.Price.CacheWrite}
	}
	// a client that isn't Pi (OpenPencil, PI-Desktop) warms nothing
	if native {
		on, _ := api.(string)
		if c := piPromptCache(m.ID, on); c != nil {
			e["promptCache"] = c
		}
	}
	return e
}

// openCodeVariants are the reasoning levels OpenCode offers for a model of
// magpie's, each asking the gateway for that effort as reasoning_effort
// (@ai-sdk/openai-compatible's reasoningEffort). OpenCode 1.x offers none
// for a model the config doesn't mark as reasoning, and adds these. OpenCode
// 2 makes low, medium and high for every model of an openai-compatible
// provider whose config names no variants (packages/core/src/variant.ts,
// config/plugin/provider.ts), so a model whose levels are none/high/max, or
// go past high to xhigh and max, or that has none, was offered levels it
// doesn't have and not the ones it has. A model without levels gets an
// empty set, which OpenCode 2 takes as none rather than guessing. They are
// written weakest first: OpenCode and OpenChamber list a model's variants in
// the object's key order, and a map had them alphabetical — default, high,
// low, max, medium, ultra, xhigh (#713).
//
// A model Codex's /fast is asked of (catalog.Model.CodexFast) has each level
// again fast after them, low-fast to xhigh-fast, or fast alone when it has
// none (#2379): OpenCode has no /fast, and a variant is one pick, level and
// tier together.
func openCodeVariants(efforts []string, fast bool) orderedJSON {
	out := orderedJSON{}
	for _, e := range gateway.ByStrength(efforts) {
		if !slices.ContainsFunc(out, func(p jsonPair) bool { return p.k == e }) {
			out = append(out, jsonPair{e, openCodeVariant(e)})
		}
	}
	if !fast {
		return out
	}
	if len(out) == 0 {
		return orderedJSON{{openCodeFast, openCodeVariant(openCodeFast)}}
	}
	for _, p := range slices.Clone(out) {
		k := p.k + "-" + openCodeFast
		out = append(out, jsonPair{k, openCodeVariant(k)})
	}
	return out
}

// openCodeFast is the name of a fast variant, alone or after a level's.
const openCodeFast = "fast"

// openCodeVariant is the variant magpie writes under name: a level asked as
// reasoning_effort (@ai-sdk/openai-compatible's reasoningEffort, which
// OpenCode 2 reads too), and a fast one asks for priority processing too,
// in the words Codex's /fast sends it: service_tier "priority". Each
// OpenCode puts that on the request its own way: OpenCode 1 hands a variant's
// options to @ai-sdk/openai-compatible under the provider's name, which
// sends the ones it doesn't know, service_tier among them, as they are;
// OpenCode 2 sends what extraBody holds (packages/core/src/v1/config/
// provider-options.ts) and drops a key it doesn't know. Checked with
// OpenCode 2.0.25 against a fake server: service_tier alone, or
// serviceTier, never reached it; with extraBody it went as
// "service_tier":"priority" beside reasoning_effort. OpenCode 1 sends
// extraBody on as a field of its own, which the gateway drops when it asks
// the ChatGPT backend on Responses.
func openCodeVariant(name string) map[string]any {
	level, fast := strings.CutSuffix(name, "-"+openCodeFast)
	if name == openCodeFast {
		level, fast = "", true
	}
	v := map[string]any{}
	if level != "" {
		v["reasoningEffort"] = level
	}
	if fast {
		v["service_tier"] = "priority"
		v["extraBody"] = map[string]any{"service_tier": "priority"}
	}
	return v
}

// openCodeReasons is whether a model of magpie's is marked reasoning in
// opencode.json, which OpenCode 1 shows as 支持推理 in its model tooltip
// and takes for a model that thinks (#725: OpenCode Zen's
// mimo-v2.6-flash-free, which thinks with no levels to pick, said 不支持推理
// through magpie where it says it reasons under OpenCode's own Zen). OpenCode
// 1 also adds low, medium and high of its own to the variants of a reasoning
// model (ProviderTransform.variants; checked with 1.18.34), so one with levels
// is marked only when it has those three, else it would be offered levels it
// doesn't have; one with none gets them as it does under OpenCode's own
// provider, and the gateway asks a model with a thinking switch alone no more
// than high (fitFor). OpenCode 2 doesn't read the flag.
func openCodeReasons(m catalog.Model) bool {
	if len(m.Efforts) == 0 {
		return m.Reasoning
	}
	for _, e := range []string{"low", "medium", "high"} {
		if !slices.Contains(m.Efforts, e) {
			return false
		}
	}
	return true
}

// orderedJSON is a JSON object that keeps its keys in the order given,
// where a map's would come out sorted.
type orderedJSON []jsonPair

type jsonPair struct {
	k string
	v any
}

func (o orderedJSON) MarshalJSON() ([]byte, error) {
	b := []byte{'{'}
	for i, p := range o {
		if i > 0 {
			b = append(b, ',')
		}
		k, err := json.Marshal(p.k)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(p.v)
		if err != nil {
			return nil, err
		}
		b = append(append(append(b, k...), ':'), v...)
	}
	return append(b, '}'), nil
}

// modelEffort is the model's own name for level, one of pi-ai's (none for
// its off): level itself when efforts name it, else the one of efforts
// that names it in a vendor's words (catalog.EffortAliases: Trae's light
// and extra_high, as Our Free Model's plugin lists them), "" when it takes
// none such. dsh and Pi offered only the levels named in pi-ai's words, so
// such a model's light, high and extra_high showed in dsh as high alone
// (nianshou5 on Discord). The name returned is what the agent sends, so
// the vendor gets the level in the words it listed.
func modelEffort(efforts []string, level string) string {
	if slices.Contains(efforts, level) {
		return level
	}
	for _, e := range efforts {
		if catalog.EffortLevel(e) == level {
			return e
		}
	}
	return ""
}

// piThinkingLevels is the thinkingLevelMap for a model's efforts: every one
// of Pi's levels (piLevels, pi-ai's EXTENDED_THINKING_LEVELS), the model's
// own mapped to its name for it (modelEffort) and the others null. Pi
// builds /thinking from the map (getSupportedThinkingLevels): a level set
// to null is hidden and skipped, while one left out is offered (all but
// xhigh and max), so a map
// naming only max had Pi offer minimal and medium too, which the vendor
// turned away (#243). Pi's off is the model's none when it takes one. A
// model without none has off hidden — Pi's off asks a Responses model for
// effort none and leaves a Chat model on the vendor's default thinking —
// except a Claude on Anthropic's Messages API (claudeOff), where Pi's off
// sends thinking disabled, which Claude takes whatever its levels; there
// off is left out, for Pi to offer as before. Another vendor's model there
// keeps off hidden: without none it always thinks, and ZCode's
// GLM-5.3-Flash turned Pi's off away ("该模型始终支持思考，不可关闭", #699),
// as a level left out is one Pi offers. A model whose levels magpie doesn't
// know gets no map: Pi's own defaults, as before.
func piThinkingLevels(efforts []string, claudeOff bool) map[string]any {
	if len(efforts) == 0 {
		return nil
	}
	levels := map[string]any{}
	for _, l := range piLevels {
		w := l
		if l == "off" {
			w = "none"
		}
		if e := modelEffort(efforts, w); e != "" {
			levels[l] = e
		} else {
			levels[l] = nil
		}
	}
	if levels["off"] == nil && claudeOff {
		delete(levels, "off")
	}
	return levels
}

// openCodeLike is OpenCode and the forks that keep its config shape
// (mimocode): a provider block with npm/@ai-sdk/openai-compatible, model and
// small_model fields, and its own auth file beside its config.
// at is where it lives: this machine, or a WSL distro (see wsl.go), whose
// gateway address its provider names.
func openCodeLike(at place, id, name, icon, bin, dir, auth string, ua []string, aliases ...string) *Agent {
	// the first of its files there is, as the agent looks for them; with
	// none, a new <id>.json
	path := filepath.Join(dir, id+".json")
	for _, name := range []string{id + ".jsonc", id + ".json", "config.json"} {
		if at.exists(filepath.Join(dir, name)) {
			path = filepath.Join(dir, name)
			break
		}
	}
	return openCodeOn(at, path, id, name, icon, bin, dir, auth, ua, aliases...)
}

// openCodeOn is openCodeLike on an already resolved config path. id is the
// agent's catalog and gateway-key id; a caller with several config folders
// can give the returned Agent an id of its own without splitting those lists.
func openCodeOn(at place, path, id, name, icon, bin, dir, auth string, ua []string, aliases ...string) *Agent {
	block := openCodeBlockAt(at, id)
	// the file as the agent reads it: in OpenCode 2's words for an
	// OpenCode 2, asked each time, as an update may have come since
	file := func() ocFile { return openCodeFileAt(at, path, id, block) }
	opts := func(key string) func(map[string]string) []Option {
		return func(cur map[string]string) []Option {
			return withVia(ownOptions(auth, cur[key]), id, magpieID+"/")
		}
	}
	get := func(k string) string { v, _ := edit.GetJSON(path, k); return v }
	// whether a model the file names, or one OpenChamber sends to the
	// OpenCode it runs on this config, is one of magpie's: magpie's
	// provider has to stay
	onMagpie := func() bool {
		return usesMagpie(get("model"), file().small()) || id == "opencode" && at.spell == nil && openChamberOnMagpie()
	}
	// this machine's OpenCode config is OpenChamber's too, and whose models
	// magpie's provider there lists follows which of the two is on magpie
	// (openCodeListOf): a change of model is written again with them
	relist := func() error {
		if id == "opencode" && at.spell == nil {
			return file().sync(false)
		}
		return nil
	}
	set := func(key string) func(string) error {
		put := func(v string) error {
			if key == "small_model" {
				return file().setSmall(v)
			}
			if v == "" {
				return edit.DelJSON(path, key)
			}
			return edit.SetJSON(path, edit.KV{Path: key, Value: v})
		}
		return func(v string) error {
			if v == "" {
				if err := put(""); err != nil {
					return err
				}
				if onMagpie() {
					return relist()
				}
				if err := edit.DelJSON(path, "provider."+magpieID, openCodeNativeKey); err != nil {
					return err
				}
				return openCodePluginGone(path)
			}
			v, err := openCodeRefAt(at, path, id, v)
			if err != nil {
				return err
			}
			if err := put(v); err != nil {
				return err
			}
			return relist()
		}
	}
	// the model's default variant (opencode_effort.go), OpenCode's own
	// alone: MiMo Code's and DevEco Code's reading of one isn't known
	effort := ocEffort{path: path, file: file, offered: func(m string) []string {
		return openCodeOffered(at, id, path, m, false)
	}}
	fields := []Field{
		{Key: "model", Label: "model", Get: effort.model, Set: set("model"), Options: opts("model")},
		{Key: "small", Label: "small", Get: func() string { return file().small() }, Set: set("small_model"), Options: opts("small")},
	}
	if id == "opencode" {
		model := set("model")
		fields[0].Set = func(v string) error { return effort.moved(v, model) }
		fields = append(fields, Field{
			Key: "effort", Label: "effort", Get: effort.get, Set: effort.set,
			// the variants OpenCode has for one of magpie's models, its
			// levels: none for any other, whose variants are OpenCode's
			Options: func(cur map[string]string) []Option {
				return static(openCodeOffered(at, id, path, cur["model"], true)...)
			},
		})
		// the API magpie's models are asked on (opencode_protocol.go),
		// the file rewritten where magpie's provider is in it
		fields = append(fields, openCodeProtocolField(at, func() error { return file().sync(false) }))
	}
	var readDirs []string
	if id == "opencode" {
		readDirs = []string{"browser"}
	}
	return &Agent{
		ID: id, Name: name, Icon: icon, Aliases: aliases, Spelled: openCodeSpelled(path, at.v1),
		UA:  ua,
		Bin: bin, Dir: dir, Path: path,
		readDirs: readDirs,
		Check: func() string {
			if !usesMagpie(get("model"), file().small()) {
				return ""
			}
			return openCodeWiringOff(name, path, at.v1(), openCodeKeyAt(id, at.gw()))
		},
		ListOnly: true,
		Sync: func() error {
			// a model of magpie's chosen, but its provider gone from the
			// file: put it back, or the agent has nothing to send it to
			return file().sync(onMagpie())
		},
		Fields: fields,
	}
}

// openCodeKeyAt is the key an OpenCode-shaped agent (id) sends the gateway
// at gw: the gateway's own, which OpenCode and MiMo Code are told apart by
// their User-Agents with, or for DevEco Code, parts of whose code still
// send OpenCode's User-Agent, one that names it. TeleAgent has no verified
// User-Agent here, so its key names it too.
func openCodeKeyAt(id, gw string) string {
	if id == "deveco" || id == teleAgentID {
		return agentKeyAt(id, gw)
	}
	return keyAt(gw)
}

// openCodeRef is the value that makes the OpenCode config at path (agent
// id's, whose catalog magpie's provider there lists) send model v. One of
// magpie's goes to a provider of the file's own that already sends it to
// magpie, named there rather than in a second list of the same models, else
// to magpie's provider, put in the file; any other is v as it is.
func openCodeRef(path, id, v string) (string, error) {
	return openCodeRefAt(here(""), path, id, v)
}

// openCodeRefAt is openCodeRef for the agent at a place, which reaches the
// gateway at its own address.
func openCodeRefAt(at place, path, id, v string) (string, error) {
	// OpenCode 2's default variant after the model (opencode_effort.go)
	// stays with it
	v, variant := openCodeCut(v)
	ref, ok := strings.CutPrefix(v, magpieID+"/")
	if !ok || !isMagpie(ref) {
		return openCodeJoin(v, variant), nil
	}
	if own := ownGatewayProvider(path, ref, at.v1()); own != "" {
		return openCodeJoin(own+"/"+ref, variant), nil
	}
	v = openCodeJoin(v, variant)
	return v, openCodeFileAt(at, path, id, openCodeBlockAt(at, id)).sync(true)
}

// ownGatewayProvider is the provider in an OpenCode config, other than
// magpie's own, whose baseURL is magpie's gateway (v1, as the agent reaches
// it) and that lists the model ref, as a layout of one provider per family
// of magpie's models has; "" when there is none. A provider under
// providers is read as OpenCode 2 reads it, before the same name under
// provider (openCodeBaseURL).
func ownGatewayProvider(path, ref, v1 string) string {
	type own struct {
		base   string
		models map[string]json.RawMessage
	}
	ps := map[string]own{}
	if raw, ok := edit.GetJSON(path, "provider"); ok {
		var v1s map[string]struct {
			Options struct {
				BaseURL string `json:"baseURL"`
			} `json:"options"`
			Models map[string]json.RawMessage `json:"models"`
		}
		if json.Unmarshal([]byte(raw), &v1s) == nil {
			for name, p := range v1s {
				ps[name] = own{p.Options.BaseURL, p.Models}
			}
		}
	}
	if raw, ok := edit.GetJSON(path, "providers"); ok {
		var v2s map[string]struct {
			Settings struct {
				BaseURL string `json:"baseURL"`
			} `json:"settings"`
			Models map[string]json.RawMessage `json:"models"`
		}
		if json.Unmarshal([]byte(raw), &v2s) == nil {
			for name, p := range v2s {
				ps[name] = own{p.Settings.BaseURL, p.Models}
			}
		}
	}
	names := make([]string, 0, len(ps))
	for name := range ps {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := ps[name]
		if _, has := p.models[ref]; name != magpieID && has && sameGateway(p.base, v1) {
			return name
		}
	}
	return ""
}

// sameGateway reports whether a base URL is magpie's gateway's (v1), its
// host spelled 127.0.0.1 or localhost.
func sameGateway(base, v1 string) bool {
	norm := func(u string) string {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		return strings.Replace(u, "://localhost:", "://127.0.0.1:", 1)
	}
	return base != "" && norm(base) == norm(v1)
}

func opencode(home, cfg string) *Agent {
	a := openCodeLike(here(home), "opencode", "OpenCode", "opencode", "opencode",
		openCodeDir(cfg), filepath.Join(home, ".local", "share", "opencode", "auth.json"),
		[]string{"opencode"}, "oc")
	// one of its desktop apps, which runs its own opencode on this config,
	// before it has made the folder (opencode_desktop.go)
	a.sign = func() bool { return (&Agent{ID: "opencode"}).HasApp() }
	return a
}

// opencodeIn is OpenCode in a WSL distro (see wsl.go): its config in
// ~/.config/opencode, as XDG_CONFIG_HOME and OPENCODE_CONFIG_DIR, the
// distro's variables, aren't read; OpenChamber, a Windows app, isn't there.
func opencodeIn(at place) *Agent {
	return openCodeLike(at, "opencode", "OpenCode", "opencode", "opencode",
		at.join(".config", "opencode"), at.join(".local", "share", "opencode", "auth.json"),
		[]string{"opencode"}, "oc")
}

// mimocodeIn is MiMo Code in a WSL distro: ~/.config/mimocode, as
// MIMOCODE_HOME isn't read there.
func mimocodeIn(at place) *Agent {
	return openCodeLike(at, "mimocode", "MiMo Code", "mimocode", "mimo",
		at.join(".config", "mimocode"), at.join(".local", "share", "mimocode", "auth.json"),
		[]string{"mimocode"}, "mimo")
}

// openCodeDir is the folder OpenCode reads its user config from:
// $OPENCODE_CONFIG_DIR when set, else $XDG_CONFIG_HOME/opencode (cfg).
// OpenCode 2, the one OpenChamber bundles (#321), reads that folder in place
// of the other; OpenCode 1 reads both, the variable's last, so what magpie
// writes there wins in either.
func openCodeDir(cfg string) string {
	if d := strings.TrimSpace(appdir.Getenv("OPENCODE_CONFIG_DIR")); d != "" {
		if abs, err := filepath.Abs(d); err == nil {
			return abs
		}
	}
	return filepath.Join(cfg, "opencode")
}

// mimocode is MiMo Code, the CLI, and the engine inside Xiaomi MiMo, the
// desktop app (#249): both read the same config, which MIMOCODE_HOME moves
// to its own config folder.
func mimocode(home, cfg string) *Agent {
	dir := filepath.Join(cfg, "mimocode")
	if h := appdir.Getenv("MIMOCODE_HOME"); filepath.IsAbs(h) {
		dir = filepath.Join(h, "config")
	}
	return openCodeLike(here(home), "mimocode", "MiMo Code", "mimocode", "mimo",
		dir, filepath.Join(home, ".local", "share", "mimocode", "auth.json"),
		[]string{"mimocode"}, "mimo")
}

// deveco is DevEco Code, Huawei's fork of OpenCode for HarmonyOS apps
// (openharmony-sig/deveco-code, #1885). It keeps OpenCode's config shape
// in its own folder, $XDG_CONFIG_HOME/deveco, merging config.json,
// deveco.json and deveco.jsonc there (packages/opencode/src/config,
// loadGlobal); DEVECO_CONFIG_DIR adds a folder read after it, as
// OPENCODE_CONFIG_DIR does OpenCode's, so what magpie writes there wins.
// Its auth is xdg-basedir's data folder's, ~/.local/share/deveco. 0.2.3's
// requests to a provider of the config's say "deveco/0.2.3 ai-sdk/…", but
// much of the OpenCode code it keeps still sends OpenCode's own User-Agent
// (opencode/<version>), so its key names it as well (openCodeKeyAt).
func deveco(home, cfg string) *Agent {
	return openCodeLike(here(home), "deveco", "DevEco Code", "deveco-color", "deveco",
		devecoDir(cfg), filepath.Join(home, ".local", "share", "deveco", "auth.json"), []string{"deveco"})
}

// devecoDir is the folder DevEco Code reads its user config from:
// $DEVECO_CONFIG_DIR when set to an absolute folder, else
// $XDG_CONFIG_HOME/deveco (cfg).
func devecoDir(cfg string) string {
	if d := strings.TrimSpace(appdir.Getenv("DEVECO_CONFIG_DIR")); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(cfg, "deveco")
}

func pi(home string) *Agent { return piIn(here(home)) }

// piIn is Pi as it lives at a place: this machine's home, or a WSL
// distro's (see wsl.go), its models.json naming the gateway as it reaches
// it from there.
func piIn(at place) *Agent {
	a := piLike(at, "pi", "Pi", piDir(at))
	a.UA = []string{"pi-"}
	// Cindy's Pi reads Pi's instructions here, the first of these there is
	// (readPiGlobalContext in Cindy's maker-core), and the Library writes
	// AGENTS.md for Cindy with no Pi here: a folder holding only them is
	// Cindy's, while Pi's own run leaves settings.json, auth.json or
	// sessions beside them (T_t__biu on X, #7872)
	a.readHere = []string{"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"}
	return a
}

// piDir is Pi's agent folder at a place: PI_CODING_AGENT_DIR's when set,
// "~" in it standing for home, else ~/.pi/agent (config.js, getAgentDir).
// A relative one is Pi's working directory's, which magpie can't know, so
// it is not taken; nor this machine's variable for a WSL distro's Pi.
func piDir(at place) string {
	if at.spell == nil {
		if d := homeDir(at.home, appdir.Getenv("PI_CODING_AGENT_DIR")); d != "" {
			return d
		}
	}
	return at.join(".pi", "agent")
}

// PiDir is Pi's agent folder on this machine under home, as piDir finds
// it: PI_CODING_AGENT_DIR's when set, else ~/.pi/agent.
func PiDir(home string) string { return piDir(here(home)) }

// homeDir is the folder an agent's variable names, "~" and "~/…" expanded
// to home as Pi does; "" when it is empty or relative.
func homeDir(home, d string) string {
	if d == "~" || strings.HasPrefix(d, "~/") || (runtime.GOOS == "windows" && strings.HasPrefix(d, `~\`)) {
		d = filepath.Join(home, d[1:])
	}
	if !filepath.IsAbs(d) {
		return ""
	}
	return filepath.Clean(d)
}

// beforeMagpie is a copy of an agent's own files taken before magpie first
// writes them (file.before-magpie beside each), which Disconnect puts back
// byte for byte when what it left says the same as the copy: the same
// JSON, in the user's own order, spacing and comments-free layout. Where
// they differ (the user changed something while connected), what
// Disconnect left stands. A file that wasn't there (named in the stash
// under absent) goes again when nothing but empty objects is left in it.
//
// In a change being made (place.once) files are the texts it edits, and the
// copies beside the files themselves go once it is written.
type beforeMagpie struct {
	at     place
	absent string
	files  []string
}

// copied is where the copy of f is.
func (b beforeMagpie) copied(f string) string { return b.at.real(f) + ".before-magpie" }

// take copies each file aside, or notes it absent; a file that can't be
// read is neither, and isn't put back.
func (b beforeMagpie) take() {
	var gone []string
	for _, f := range b.files {
		raw, err := os.ReadFile(b.at.real(f))
		switch {
		case err == nil:
			if edit.WriteAtomic(b.copied(f), raw) != nil {
				os.Remove(b.copied(f))
			}
		case errors.Is(err, fs.ErrNotExist):
			os.Remove(b.copied(f))
			gone = append(gone, filepath.Base(f))
		default:
			os.Remove(b.copied(f))
		}
	}
	b.at.stash(map[string]string{b.absent: strings.Join(gone, "\n")})
}

// restore puts back what take kept, where Disconnect left the same.
func (b beforeMagpie) restore() error {
	gone := strings.Split(b.at.unstash(b.absent), "\n")
	for _, f := range b.files {
		drop := func() error { os.Remove(b.copied(f)); return nil }
		cur, err := edit.Read(f) // without a BOM, the user's own (#1534)
		if err != nil || cur == nil {
			b.at.then(drop)
			continue
		}
		var now any
		if json.Unmarshal(cur, &now) != nil {
			continue
		}
		if was, err := os.ReadFile(b.copied(f)); err == nil {
			var then any
			if json.Unmarshal(edit.TrimBOM(was), &then) == nil && reflect.DeepEqual(now, then) && !bytes.Equal(cur, edit.TrimBOM(was)) {
				if err := edit.WriteAtomic(f, was); err != nil {
					return err
				}
			}
			b.at.then(drop)
			continue
		}
		// a link the user made to where the file wasn't yet is theirs, and
		// stays, on a file that says nothing
		if slices.Contains(gone, filepath.Base(f)) && emptyJSON(now) && !edit.IsLink(b.at.real(f)) && !edit.IsHardLink(b.at.real(f)) {
			if err := edit.Remove(f); err != nil {
				return err
			}
		}
	}
	return nil
}

// emptyJSON says v is an object holding nothing but empty objects.
func emptyJSON(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for _, x := range m {
		if !emptyJSON(x) {
			return false
		}
	}
	return true
}

// piLike is Pi, or a fork of it that keeps Pi's settings.json and
// models.json in an agent folder of its own (OmO, omo.go): id is its id,
// icon and command, dir its agent folder.
func piLike(at place, id, name, dir string) *Agent {
	return piLikeKeyed(at, id, name, dir, at.gwKey)
}

// piLikeKeyed is piLike whose provider "magpie" carries key's key: one
// that names the agent (agentKeyAt) for an agent whose requests carry
// nothing else of it (Prime Agent, primeagent.go).
//
// A field sets each of the two files in one write, magpie's provider before
// a model on it. Disconnect goes through whole, one write of each as well:
// the default off magpie, then the provider it names.
func piLikeKeyed(at place, id, name, dir string, key func() string) *Agent {
	path, modelsPath := filepath.Join(dir, "settings.json"), filepath.Join(dir, "models.json")
	a := piLikeOn(at, id, name, dir, path, modelsPath, key)
	a.whole = func(do func(in *Agent) error) error {
		return at.once(func(at place, files []string) error {
			in := piLikeOn(at, id, name, dir, files[0], files[1], key)
			in.ID = a.ID // a distro's
			return do(in)
		}, path, modelsPath)
	}
	return a
}

// piLikeOn is piLikeKeyed's agent with its settings.json at path and its
// models.json at modelsPath: the files, or their text in memory while a
// change to them is made (place.once).
func piLikeOn(at place, id, name, dir, path, modelsPath string, key func() string) *Agent {
	auth := filepath.Join(dir, "auth.json")
	get := func(k string) (string, bool) { return edit.GetJSON(path, k) }
	set := func(kvs ...edit.KV) error { return edit.SetJSON(path, kvs...) }
	pair := pairSet(set, "defaultProvider", "defaultModel")
	// the model a new session starts on, as the model field shows it
	startup := func() string { return piStartup(path, pairGet(get, "defaultProvider", "defaultModel")()) }
	// whether a model may go on google-interactions here (piInteractions),
	// and the user hasn't turned the key's header off (piAuthHeaderOff)
	ix := func() bool { return at.piInteractions(id) && !piAuthHeaderOff(modelsPath) }
	block := piBlockKept(modelsPath, func() any {
		models := magpieModels(id)
		if !ix() {
			models = withoutInteractions(models)
		}
		on := ""
		if id == "pi" {
			// the protocol picked in its row (pi_protocol.go)
			on = piProtocol(at)
		}
		b := piProviderOn(id, models, at.gw(), on)
		b["apiKey"] = key()
		piInteractionsKeyed(b)
		return b
	})
	// Pi's own: magpie's decision and image models, for codemode
	// (pi_extension.go); a fork's extensions may not be Pi's
	extension := func() error { return nil }
	if id == "pi" {
		// a file of its own, that goes by what models.json says once written
		extension = func() error {
			return at.then(func() error { return piExtensionSynced(dir, at.real(modelsPath), at.v1(), key()) })
		}
	}
	// the pi-magpie extension serves provider "magpie" live, so Pi's
	// models.json block is not written and magpie's own stale one goes
	// (pimagpie.go)
	viaExt := func() bool { return id == "pi" && piMagpieInstalled(path) }
	writeMagpie := func() error {
		if viaExt() {
			if err := dropPiBlock(modelsPath, func() string {
				return wiringOff(name, modelsPath, func(k string) (string, bool) { return edit.GetJSON(modelsPath, "providers."+magpieID+"."+k) },
					"baseUrl", at.v1(), "apiKey", key())
			}); err != nil {
				return err
			}
			return extension()
		}
		if err := edit.SetJSON(modelsPath, edit.KV{Path: "providers." + magpieID, Value: block()}); err != nil {
			return err
		}
		return extension()
	}
	// the user's two files as they were before magpie's first write, put
	// back byte for byte by Disconnect where it leaves them saying the same
	before := beforeMagpie{at, at.key(id + ".before.absent"), []string{path, modelsPath}}
	// the entries of enabledModels a sync took out (scope_gone.go)
	gone := at.key(id + ".scope.gone")
	var telemetry *Telemetry
	if id == "pi" {
		telemetry = piTelemetry(at, path)
	}
	// pi-subagents' model, Pi's only (pi_subagents.go): one of magpie's
	// brings providers.magpie into models.json as the main model does
	options := func(cur string) []Option {
		return withVia(ownOptionsFrom(piRegistry(id), auth, cur), id, magpieID+"/")
	}
	a := &Agent{
		Telemetry: telemetry,
		ID:        id, Name: name, Icon: id, Bin: id, Dir: dir, Path: path, Spelled: prefixed,
		Restore: before.restore,
		// providers.magpie outlives the model fields that brought it in, for
		// sessions started with --model magpie/... (#8392): while it is
		// there the agent stays connected, its catalog kept current by Sync,
		// and Disconnect takes it out
		Joined: func() bool {
			has := edit.HasJSON(modelsPath, "providers."+magpieID)
			return has
		},
		Unwire: func() error {
			if !edit.HasJSON(modelsPath, "providers."+magpieID) {
				return extension()
			}
			main := pairGet(get, "defaultProvider", "defaultModel")()
			sub, _ := get(piSubagentKey)
			log.Printf("%s: taking providers.%s out of %s (model %s, subagents %s)", name, magpieID, at.real(modelsPath), orDefault(main), orDefault(sub))
			if err := edit.DelJSON(modelsPath, "providers."+magpieID); err != nil {
				return err
			}
			return extension()
		},
		Check: func() string {
			if p, _ := get("defaultProvider"); p != magpieID {
				return ""
			}
			if viaExt() {
				return ""
			}
			return wiringOff(name, modelsPath, func(k string) (string, bool) { return edit.GetJSON(modelsPath, "providers."+magpieID+"."+k) },
				"baseUrl", at.v1(), "apiKey", key())
		},
		ListOnly: true,
		Sync: func() error {
			if viaExt() {
				if err := writeMagpie(); err != nil { // drops the stale block
					return err
				}
			} else if err := syncJSON(modelsPath, "providers."+magpieID, block); err != nil {
				return err
			}
			if err := extension(); err != nil {
				return err
			}
			// an entry on a model magpie no longer gives Pi names nothing
			// (#2055, scope_gone.go)
			return piScopeSynced(path, modelsPath, gone)
		},
		// a provider renamed takes its magpie/<id>/ entries in enabledModels
		// with it: an entry left on the old id names nothing, and Pi would
		// leave that model out of Ctrl+P (#1919, #1828)
		RenameRefs: func(from, to string) (bool, error) {
			scopeGoneRename(gone, from, to)
			next, ok := renameRefList(piScope(path), from, to)
			if !ok {
				return false, nil
			}
			return true, edit.SetJSON(path, edit.KV{Path: "enabledModels", Value: next})
		},
		Fields: []Field{
			{
				Key: "model", Label: "model",
				// what a new session starts on, which enabledModels decides
				Get: startup,
				Set: func(v string) error {
					if v == "" {
						if err := edit.DelJSON(path, "defaultProvider", "defaultModel"); err != nil {
							return err
						}
						// providers.magpie stays, for sessions started
						// with --model magpie/... (#8392); Disconnect
						// takes it out (Unwire)
						if err := extension(); err != nil {
							return err
						}
						at.forget(gone)
						return piScopeWithout(path)
					}
					if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
						if !edit.HasJSON(modelsPath, "providers."+magpieID) {
							if p, _ := get("defaultProvider"); p != magpieID {
								before.take()
							}
						}
						if err := writeMagpie(); err != nil {
							return err
						}
					}
					if err := pair(v); err != nil {
						return err
					}
					// a model outside the user's Ctrl+P list would never start
					return piScopeWith(path, v)
				},
				Options: func(cur map[string]string) []Option { return options(cur["model"]) },
			},
			{
				// Pi's startup thinking level, the same list its /thinking offers;
				// Pi clamps it to what the model supports. Only this field is
				// written, and only when it changed: rebuilding providers.magpie
				// here replaced model fields a person had edited, such as a
				// contextWindow. Picking the model, and the catalog sync, still
				// refresh the provider.
				//
				// For a model of magpie's, the levels are those Pi offers for
				// it, from the entry magpie writes, and a level it doesn't
				// offer is shown as the one Pi runs it at: magpie showed max
				// for a group Pi offered off alone for, so ran without
				// reasoning (#597).
				Key: "effort", Label: "thinking",
				Get: func() string {
					v, _ := get("defaultThinkingLevel")
					if offered := piOfferedIx(id, startup(), ix()); v != "" && offered != nil {
						return piClamp(v, offered)
					}
					return v
				},
				Set: func(v string) error {
					cur, _ := get("defaultThinkingLevel")
					if v == cur {
						return nil
					}
					if v == "" {
						return edit.DelJSON(path, "defaultThinkingLevel")
					}
					return set(edit.KV{Path: "defaultThinkingLevel", Value: v})
				},
				Options: func(cur map[string]string) []Option {
					if offered := piOfferedIx(id, cur["model"], ix()); offered != nil {
						return static(offered...)
					}
					return static(piLevels...)
				},
			},
		},
	}
	if id == "pi" {
		// the model pi-subagents runs subagents on (pi_subagents.go): one of
		// magpie's needs providers.magpie, as the main model's does; changing
		// fields keeps the catalog for explicit launches, and Unwire removes
		// it on Disconnect
		writeSub := func() error {
			if !edit.HasJSON(modelsPath, "providers."+magpieID) && !viaExt() {
				if p, _ := get("defaultProvider"); p != magpieID {
					before.take()
				}
			}
			return writeMagpie()
		}
		a.Fields = append(a.Fields, piSubagentField(at, id, dir, path, writeSub, options))
		// a subagent model Pi is no longer given makes pi-subagents refuse
		// every run: the sync takes it off, and puts it back once Pi has
		// it again (piSubagentSynced)
		subGone := at.key(id + ".subagent.gone")
		catalogSync, rename := a.Sync, a.RenameRefs
		a.Sync = func() error {
			if err := catalogSync(); err != nil {
				return err
			}
			offered := magpieOffered(modelsPath)
			if viaExt() {
				// pi-magpie's live list, as the gateway gives it Pi
				ms := sharedModels(id)
				offered = offeredSet(len(ms), func(i int) string { return ms[i].ID })
			}
			return piSubagentSynced(a, offered, options, subGone)
		}
		a.RenameRefs = func(from, to string) (bool, error) {
			piSubagentGoneRename(subGone, from, to)
			return rename(from, to)
		}
		// and before the field itself moves with a provider or group
		// renamed, so its Set reads the sync's record by the new id
		a.renameKept = func(renamed func(ref string) (string, bool)) {
			piSubagentGoneRenamed(subGone, renamed)
		}
		// and the level it runs them at, whatever model they are on
		a.Fields = append(a.Fields, piSubagentEffortField(at, id, dir, path))
		// the protocol it asks magpie's models on (pi_protocol.go)
		a.Fields = append(a.Fields, piProtocolField(at, modelsPath, writeMagpie, viaExt))
		// prompt cache and session-affinity provider settings (pi_compat.go)
		a.Fields = append(a.Fields, piCompatFields(at, modelsPath, viaExt)...)
	}
	return a
}

func goose(home, cfg string) *Agent { return gooseIn(here(home), cfg) }

// gooseIn is Goose at a place whose config folder is cfg: this machine's,
// or a WSL distro's ~/.config (see wsl.go), where Goose keeps Linux's
// layout and its custom provider names the gateway as the distro reaches
// it, with the key it takes from there.
func gooseIn(at place, cfg string) *Agent {
	path := filepath.Join(at.open(filepath.Join(cfg, "goose")), "config.yaml")
	if runtime.GOOS == "windows" && at.spell == nil {
		if app := appdir.Getenv("APPDATA"); app != "" {
			path = filepath.Join(app, "Block", "goose", "config", "config.yaml")
		}
	}
	get := func(k string) (string, bool) { return edit.GetYAMLTop(path, k) }
	set := func(kvs ...edit.KV) error { return edit.SetYAMLTop(path, kvs...) }
	provider := gooseProviderPath(path)
	// the provider keys goose takes from its environment: this machine's
	// for this machine's goose, none of a distro's
	keyEnv := os.Getenv
	if at.spell != nil {
		keyEnv = func(string) string { return "" }
	}
	return &Agent{
		Telemetry: gooseTelemetry(at, path),
		ID:        "goose", Name: "Goose", Icon: "goose", Bin: "goose", Dir: filepath.Dir(path), Path: path, Spelled: prefixed, NoNames: true,
		keyed: []string{gooseProviderPath(path)},
		UA:    []string{"goose"},
		Check: func() string {
			if p, _ := gooseActive(path); p != gooseProviderID {
				return ""
			}
			return wiringOff("Goose", provider, func(k string) (string, bool) { return edit.GetJSON(provider, k) },
				"base_url", at.v1(), "headers.Authorization", "Bearer "+gooseKey(at))
		},
		ListOnly: true,
		Sync:     func() error { return syncGooseProvider(provider, at) },
		// goose loads custom_providers when it starts
		Notice: func() string {
			if p, _ := gooseActive(path); p == gooseProviderID && Running(`Goose\.app/`, `(^|/)goose( |$)`) {
				return noticeGoose.String()
			}
			return ""
		},
		// a goose on PATH may be pressly's database migration tool, a Go
		// program; Block's goose is Rust, so a Go goose is not the agent,
		// and Block's may be further down PATH
		detect: func() bool {
			if agentDir(filepath.Dir(path)) {
				return true
			}
			bin, _ := proc.Look("goose")
			return binPast(bin, "goose", goProgram) != ""
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			// the layout goose keeps it in, old or new (see goose.go)
			Get: func() string { return gooseModel(path) },
			Set: func(v string) error {
				if v == "" {
					if err := clearGooseModel(path); err != nil {
						return err
					}
					return removeGooseProvider(provider)
				}
				// a model of magpie's: magpie as a custom provider of
				// Goose's, each model with its window and whether Goose
				// can send it a thinking level (see goose.go)
				if ref, ok := strings.CutPrefix(v, gooseProviderID+"/"); ok && isMagpie(ref) {
					if err := writeGooseProvider(provider, at); err != nil {
						return err
					}
				}
				return setGooseModel(path, v)
			},
			Options: func(cur map[string]string) []Option {
				// only the native providers this goose is set up with (#987:
				// every one of four was listed, OpenRouter's hundreds of
				// models on a goose that had only magpie)
				return withVia(ownOptions("", cur["model"], gooseConfigured(path, keyEnv)...), "goose", gooseProviderID+"/")
			},
		}, {
			// GOOSE_THINKING_EFFORT, the effort goose asks of a model that
			// thinks, for every provider
			Key: "effort", Label: "effort",
			Get: func() string { v, _ := get("GOOSE_THINKING_EFFORT"); return v },
			Set: func(v string) error {
				if v == "" {
					return edit.DelYAMLTop(path, "GOOSE_THINKING_EFFORT")
				}
				return set(edit.KV{Path: "GOOSE_THINKING_EFFORT", Value: v})
			},
			Options: func(map[string]string) []Option {
				return static("off", "low", "medium", "high", "max")
			},
		}},
	}
}

func cursor(home string) *Agent {
	path := filepath.Join(home, ".cursor", "cli-config.json")
	return &Agent{
		// Cursor CLI, not Cursor: the row is cursor-agent, and the Cursor
		// editor is not on it (@G_Z_Y on X looked for Cursor CLI on the
		// Agents page and took "Cursor" for the editor)
		ID: "cursor", Name: "Cursor CLI", Icon: "cursor", Aliases: []string{"cursor-agent"},
		UA:  []string{"cursor"},
		Bin: "cursor-agent", Dir: filepath.Dir(path), Path: path,
		// the editor reads ~/.cursor's mcp.json, skills and hooks, and its
		// chats are listed with the CLI's
		shared: "Cursor",
		// the Cursor editor makes ~/.cursor (argv.json, extensions, mcp.json,
		// projects) with no cursor-agent anywhere, so the folder says nothing
		// of the CLI: cli-config.json or the cursor-agent command does
		// (@G_Z_Y on X saw a Cursor row that wasn't the CLI)
		dirShared: true,
		synced:    cursorSynced,
		// switched to Grok Build 2.x, cursor-agent runs Grok Build's agent
		// host and cli-config.json is what was left from before: the
		// install is the Grok Build row's (cursorgrok.go)
		binNot:  provider.CursorRunsGrok,
		pathOwn: func() bool { return !cursorOnGrok(home) },
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: jsonGet(path, "model.modelId"),
			Set: func(v string) error {
				if v == "" {
					return edit.DelJSON(path, "model", "hasChangedDefaultModel")
				}
				return edit.SetJSON(path,
					edit.KV{Path: "model.modelId", Value: v},
					edit.KV{Path: "model.displayModelId", Value: v},
					edit.KV{Path: "model.displayName", Value: v},
					edit.KV{Path: "hasChangedDefaultModel", Value: true},
				)
			},
			Options: func(map[string]string) []Option {
				return []Option{{Value: "auto", Note: "let Cursor pick", Icon: "cursor"}}
			},
		}},
	}
}

func copilot(home, cfg string) *Agent {
	dir := filepath.Join(home, ".copilot")
	// COPILOT_HOME moves the whole folder, settings.json and providers.json
	// with it (Copilot's `copilot help environment`)
	if d := appdir.Getenv("COPILOT_HOME"); d != "" {
		dir = d
	}
	path := filepath.Join(dir, "settings.json")
	// Copilot CLI's own multi-provider file (BYOK): $COPILOT_PROVIDERS_CONFIG,
	// else providers.json beside settings.json. It needs no GitHub sign-in.
	provs := filepath.Join(dir, "providers.json")
	if p := appdir.Getenv("COPILOT_PROVIDERS_CONFIG"); p != "" {
		provs = p
	}
	own := func() []Option {
		// "auto" is Copilot's own choice, not a model it lists; the rest
		// come from the list magpie last fetched from Copilot.
		out := []Option{{Value: "auto", Note: "let Copilot pick", Icon: "githubcopilot"}}
		if live, _, ok := catalog.Live("copilot"); ok {
			// magpie's list has Auto too, offered above
			live = slices.DeleteFunc(slices.Clone(live), func(m catalog.Model) bool { return m.ID == "auto" })
			out = append(out, options(live, "")...)
		}
		return out
	}
	get := jsonGet(path, "model")
	joined := func() bool { return len(copilotProvider(provs)) != 0 }
	drop := func() error { return copilotUnwrite(provs) }
	return atomic(&Agent{
		ID: "copilot", Name: "Copilot CLI", Icon: "githubcopilot", Aliases: []string{"gh-copilot"},
		UA:  []string{"copilot", "github-copilot"},
		Bin: "copilot", Dir: dir, Path: path,
		// GitHub Copilot's JetBrains and VS Code plugins write ~/.copilot
		// too (agents, skills, hooks, instructions, prompts, ide), so the
		// folder says nothing of the CLI: its settings.json or the copilot
		// command does (#1495)
		dirShared: true,
		// and they read its copilot-instructions.md as the user's own
		// instructions (VS Code's promptsServiceImpl, the JetBrains
		// plugin's getCopilotCliHomePath): the Library's row is GitHub
		// Copilot's, kept with VS Code or the plugin alone here
		shared: "GitHub Copilot",
		synced: copilotSynced,
		// it runs inside SharedRead's look, so VS Code's are looked at
		// there (detected), not in a look of their own (detectwait.go)
		sharedApp: func() bool {
			return copilotJBInstalled(home) || vscode(home, cfg).detected() || vscodeInsidersAgent(home, cfg).detected()
		},
		sharedApps: []string{copilotJBID, vscodeStable.id, vscodeInsiders.id},
		// VS Code 1.143 ships a copilot launcher of its own in
		// bin\copilot-shim in its install folder, which is on the user's
		// PATH, and running it only asks for the CLI to be installed
		// (#3269): a command of the editor's is not the CLI
		binNot: editorLauncher,
		// magpie/<model> is a model of the provider named magpie in providers.json
		Spelled:  prefixed,
		ListOnly: true,
		Joined:   joined,
		Unwire: func() error {
			if !joined() || prefixed(get()) {
				return nil
			}
			return drop()
		},
		Check: func() string {
			if !prefixed(get()) {
				return ""
			}
			p := copilotProvider(provs)
			return wiringOff("Copilot CLI", provs, func(k string) (string, bool) { v, ok := p[k].(string); return v, ok },
				"baseUrl", gateway.URL()+"/v1", "apiKey", agentKey("copilot"))
		},
		Sync: func() error { return copilotSync(provs, gateway.URL()+"/v1", agentKey("copilot")) },
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: get,
			Set: func(v string) error {
				if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
					if err := copilotWrite(provs, gateway.URL()+"/v1", agentKey("copilot")); err != nil {
						return err
					}
				}
				if v == "" {
					if prefixed(get()) {
						if err := edit.DelJSON(path, "model"); err != nil {
							return err
						}
					}
					return drop()
				}
				return edit.SetJSON(path, edit.KV{Path: "model", Value: v})
			},
			Options: func(cur map[string]string) []Option {
				return withVia(own(), "copilot", magpieID+"/")
			},
		}, {
			// effortLevel, which Copilot saves beside the model and clears
			// when its own /model changes the model; the levels are the
			// model's, low to xhigh when Copilot's list does not say
			Key: "effort", Label: "effort",
			Get: jsonGet(path, "effortLevel"),
			Set: jsonSet(path, "effortLevel"),
			Options: func(cur map[string]string) []Option {
				if live, _, ok := catalog.Live("copilot"); ok {
					if e := catalog.Efforts(live, cur["model"]); len(e) > 0 {
						return static(e...)
					}
				}
				return static("low", "medium", "high", "xhigh")
			},
		}},
	}, path, provs)
}

// editorLauncher reports whether bin is a launcher an editor ships beside
// itself, not the CLI it is named after (#3269): an editor's install is
// told by the product.json it keeps beside its program, as
// vscodeCodeBinary tells one. VS Code 1.143 puts its copilot launcher in
// <install>\bin\copilot-shim, with <install>\resources\app\product.json
// in a Windows or Linux install; a Mac's app keeps bin in
// Contents/Resources/app, beside product.json. So only bin's own folder
// and the two above it are looked in, never further up, where a folder of
// the user's (a home, a checkout of an editor's source) may hold a
// product.json of its own. A link on PATH is judged where it points.
// A copilot a user installed itself, in npm's global folder, Homebrew's,
// winget's Links or scoop's shims, is still the CLI.
//
// VS Code's versioned Windows layout (1.139's win32VersionedUpdate) moves
// that product.json one level under the install root: the app's payload
// lives in a folder named for the build's commit — the short hash, ten
// lowercase hex digits, 2c33b50b16 for 1.144.0 — with resources\app under
// it and bin beside it (microsoft/vscode#343045; Tony-ooo's 1.144.0, whose
// every product.json the six places above miss, #3269). A folder of the
// user's beside bin is not named as a commit's short hash is, so the cap
// keeps its meaning: nothing wider than the same three folders is read.
func editorLauncher(bin string) bool {
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	dir, err := filepath.Abs(filepath.Dir(bin))
	if err != nil {
		return false
	}
	for range 3 {
		if isFile(filepath.Join(dir, "product.json")) ||
			isFile(filepath.Join(dir, "resources", "app", "product.json")) {
			return true
		}
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if e.IsDir() && commitHashName(e.Name()) &&
					isFile(filepath.Join(dir, e.Name(), "resources", "app", "product.json")) {
					return true
				}
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return false
}

// commitHashName is whether a folder is named as a build's short commit
// hash is: ten lowercase hexadecimal digits (16507d91be, 2c33b50b16).
func commitHashName(name string) bool {
	if len(name) != 10 {
		return false
	}
	for _, c := range []byte(name) {
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}

func crush(home, cfg string) *Agent {
	path := filepath.Join(cfg, "crush", "crush.json")
	// Crush saves the models its own picker chooses to its data file, and
	// reads that after crush.json, so a pick there wins over one in path.
	// The picks are read as Crush merges the two files and written where
	// Crush writes them; magpie's provider stays in path, beside the
	// library's MCP servers.
	data := filepath.Join(home, ".local", "share", "crush", "crush.json")
	if dir := appdir.Getenv("XDG_DATA_HOME"); dir != "" {
		data = filepath.Join(dir, "crush", "crush.json")
	}
	if runtime.GOOS == "windows" {
		if app := appdir.Getenv("LOCALAPPDATA"); app != "" {
			path = filepath.Join(app, "crush", "crush.json")
		}
		// %LOCALAPPDATA%\crush is Crush's data folder there
		data = path
	}
	return crushAt(here(home), path, data)
}

// crushIn is Crush in a WSL distro: ~/.config/crush/crush.json, Linux's
// place for it.
func crushIn(at place) *Agent {
	// Crush's data file is in Linux's place there too
	return crushAt(at, at.join(".config", "crush", "crush.json"),
		at.join(".local", "share", "crush", "crush.json"))
}

// crushAt is Crush with its config at path and its data file at data,
// reaching the gateway as at does.
func crushAt(at place, path, data string) *Agent {
	// Windows keeps the provider and the picks in the same crush.json.
	// Give them the same draft, including across Disconnect's fields (#11639).
	if path == data {
		return oneWrite(at, func() {}, func(at place, files []string) *Agent {
			return crushOn(at, files[0], files[0])
		}, path)
	}
	return crushOn(at, path, data)
}

func crushOn(at place, path, data string) *Agent {
	// a type the user set for magpie's provider is theirs (protocolKept)
	provider := theirsKept(path, "providers."+magpieID, protocolKept(path, "providers."+magpieID, "type", crushServed,
		func() any { return magpieProviderJSONAt("crush", "crush", at.gw()) }), "models")
	get := func(k string) (string, bool) { return edit.GetJSON(path, k) }
	set := func(kvs ...edit.KV) error { return edit.SetJSON(path, kvs...) }
	pick := func(k string) (string, bool) {
		if v, ok := edit.GetJSON(data, k); ok {
			return v, true
		}
		return get(k)
	}
	setPick := func(kvs ...edit.KV) error {
		// Crush keeps API keys in its data file, so one magpie is first to
		// make is made readable by its owner only
		if data == path {
			edit.Private(data)
			return set(kvs...)
		}
		if _, err := os.Lstat(data); errors.Is(err, fs.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(data), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(data, []byte("{}\n"), 0o600); err != nil {
				return err
			}
		}
		return edit.SetJSON(data, kvs...)
	}
	delPick := func(k string) error {
		if err := edit.DelJSON(data, k); err != nil {
			return err
		}
		return edit.DelJSON(path, k)
	}
	opts := func(key string) func(map[string]string) []Option {
		return func(cur map[string]string) []Option {
			var extra []string
			if b, err := os.ReadFile(path); err == nil {
				var c struct {
					Providers map[string]json.RawMessage `json:"providers"`
				}
				if json.Unmarshal(edit.TrimBOM(b), &c) == nil {
					for p := range c.Providers {
						if p != magpieID {
							extra = append(extra, p)
						}
					}
				}
			}
			return withVia(ownOptions("", cur[key], extra...), "crush", magpieID+"/")
		}
	}
	// replacePick puts v in place of the whole models.<type> object in the
	// data file. Crush's own picker saves its per-model settings there
	// (max_tokens, think, reasoning_effort, sampling, provider_options),
	// and Crush applies them to whatever model the object names, so they
	// must not stay attached to the model magpie picks: a max_tokens meant
	// for another model can go upstream as an over-limit request. Only an
	// effort magpie set itself is kept: one on the large pick when that pick
	// is already magpie's and carries nothing Crush adds.
	replacePick := func(obj string) func(string) error {
		return func(v string) error {
			p, m, ok := strings.Cut(v, "/")
			if !ok || p == "" || m == "" {
				return fmt.Errorf("expected provider/model, got %q", v)
			}
			next := map[string]any{"provider": p, "model": m}
			if obj == "models.large" {
				if e, ok := magpieEffort(data, obj, magpieID); ok {
					next["reasoning_effort"] = e
				}
			}
			return setPick(edit.KV{Path: obj, Value: next})
		}
	}
	setter := func(pKey, mKey string) func(string) error {
		pair := replacePick(strings.TrimSuffix(pKey, ".provider"))
		return func(v string) error {
			if v == "" {
				if err := delPick(strings.TrimSuffix(pKey, ".provider")); err != nil {
					return err
				}
				large := pairGet(pick, "models.large.provider", "models.large.model")()
				small := pairGet(pick, "models.small.provider", "models.small.model")()
				if usesMagpie(large, small) {
					return nil
				}
				return edit.DelJSON(path, "providers."+magpieID)
			}
			if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
				if err := set(edit.KV{Path: "providers." + magpieID, Value: provider()}); err != nil {
					return err
				}
			}
			return pair(v)
		}
	}
	return &Agent{
		Telemetry: crushTelemetry(at, path),
		ID:        "crush", Name: "Crush", Icon: "crush", Bin: "crush", Dir: filepath.Dir(path), Path: path, Spelled: prefixed,
		UA: []string{"crush"},
		Check: func() string {
			large, _ := pick("models.large.provider")
			small, _ := pick("models.small.provider")
			if large != magpieID && small != magpieID {
				return ""
			}
			return wiringOff("Crush", path, func(k string) (string, bool) { return get("providers." + magpieID + "." + k) },
				"base_url", at.v1(), "api_key", at.gwKey())
		},
		ListOnly: true,
		Sync: func() error {
			return syncJSON(path, "providers."+magpieID, provider)
		},
		Fields: []Field{
			{Key: "model", Label: "large", Get: pairGet(pick, "models.large.provider", "models.large.model"), Set: setter("models.large.provider", "models.large.model"), Options: opts("model")},
			{Key: "small", Label: "small", Get: pairGet(pick, "models.small.provider", "models.small.model"), Set: setter("models.small.provider", "models.small.model"), Options: opts("small")},
			{
				// the large model's reasoning_effort, which Crush's schema
				// takes as low, medium or high (for OpenAI-style models)
				Key: "effort", Label: "effort",
				Get: func() string { v, _ := pick("models.large.reasoning_effort"); return v },
				Set: func(v string) error {
					if v == "" {
						return delPick("models.large.reasoning_effort")
					}
					if m, _ := pick("models.large.model"); m == "" {
						return fmt.Errorf("pick Crush's large model first; the effort is kept with it")
					}
					return setPick(edit.KV{Path: "models.large.reasoning_effort", Value: v})
				},
				Options: func(map[string]string) []Option { return static("low", "medium", "high") },
			},
		},
	}
}

// what goose says after a change (notice.go)
var (
	noticeGoose = newNotice("Goose loads its providers at start-up — quit and reopen Goose (and open goose sessions) to use magpie's models.")
)

// readOwnAuth is os.ReadFile for an agent's own sign-ins (OpenCode's
// auth.json and its kin), left unread with account discovery off (#1535).
func readOwnAuth(path string) ([]byte, error) {
	if settings.AccountDiscoveryOff() {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(path)
}
