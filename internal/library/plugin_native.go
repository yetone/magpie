package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
)

// A library plugin given to an agent that has a plugin system of its own
// goes in as that agent's plugin, whole: its name, its skills under it,
// its commands, hooks and MCP servers, as the plugin's author made them.
// Broken into loose parts it came out as a list of personal skills with
// the plugin's name before theirs (jtbbtnt54249 on X, Claude Desktop's
// Skills list). The agents that take one:
//
//   - Claude Code, through its own command: the library's plugins folder
//     is a directory marketplace, "magpie-library"
//     (<library>/plugins/.claude-plugin/marketplace.json, each plugin's
//     source its folder), added with `claude plugin marketplace add` and
//     each plugin installed with `claude plugin install
//     <name>@magpie-library`. Claude Code copies it into its plugin cache
//     and turns it on in settings.json's enabledPlugins, which is what
//     claudeAside reads: the loose parts then go to Claude Code no more.
//     Tried with Claude Code 2.1.327 and Codex 0.172.0 in a sandbox
//     HOME, through this code: install, a second plugin, an update,
//     taking one agent off, removing both.
//   - Codex, the same marketplace through `codex plugin marketplace add`
//     and `codex plugin add` (its loader reads .claude-plugin/plugin.json,
//     codex-rs core-plugins 0.172; config.toml [plugins."p@magpie-library"]).
//     It reads no hook's args, so a plugin whose hooks have them goes to it
//     in parts (plugin_hook_args.go).
//   - Claude Desktop's Cowork, in each account's cowork_plugins, the way
//     its own "Upload plugin" puts one there (2.7032's LocalPluginsWriter):
//     a copy in marketplaces/local-desktop-app-uploads/<name>, listed in
//     that marketplace's marketplace.json, in installed_plugins.json and
//     known_marketplaces.json, and turned on in cowork_settings.json. A
//     copy is magpie's by its mark (.magpie-plugin); one of the user's own
//     under that name is never touched.
//   - Antigravity, through agy's `agy plugin install <folder>` (1.5.6 and
//     later), which turns a Claude Code plugin into its own and copies it
//     to ~/.gemini/config/plugins/<name>, where the app reads it too. It is
//     magpie's by the same mark (plugin_native_agy.go).
//
// Every other agent gets the parts as before. A plugin is given whole
// only as it came: one whose parts the user took out one by one, a Pi
// package, or one with no .claude-plugin/plugin.json keeps its parts. An
// agent that loads a plugin of that name from another marketplace already
// is given nothing more of it.
//
// What magpie installed, and from which files, is kept in
// <library>/plugin-native.json: what it never installed it never removes.
// The commands run outside the library's lock (Sync's first step, and
// after a change, in the background), and the next sync leaves the loose
// parts out where the agent has the plugin itself. A user who had a
// plugin's parts as loose skills gets the plugin on the first sync after
// the update, and the loose copies go: links are taken out, and Desktop's
// copies are deleted, or set aside with the backups when they were
// changed in Desktop.

const (
	nativeMarket = "magpie-library"
	coworkMarket = "local-desktop-app-uploads"
	nativeMark   = ".magpie-plugin"
)

// nativeDelivery is off in tests, which turn it on with nativeRun faked:
// no test runs a real agent's command.
var nativeDelivery = !testing.Testing()

// NativeDelivery turns the plugins' delivery on or off and returns what it
// was: a test of another package turns it on with the agents' commands
// faked on PATH.
func NativeDelivery(on bool) (was bool) {
	was = nativeDelivery
	nativeDelivery = on
	return was
}

// nativeRun runs an agent's own plugin command. A var for tests.
var nativeRun = func(bin string, env []string, args ...string) (string, error) {
	return ctxRun(bin, env, args...)
}

// nativeBin is an agent's command, "" when it has none here. A var for
// tests.
var nativeBin = func(a *agent.Agent) string {
	if a.CLIMissing() {
		return ""
	}
	return ctxBin(a)
}

// nativeMu keeps one native delivery at a time in this magpie, and
// nativeLock among the magpies on this computer: the app that runs all
// day, and a command run from a terminal meanwhile. Two at once each saved
// plugin-native.json as they had read it, so what one installed was in
// nobody's record and never taken out.
var nativeMu sync.Mutex

func nativeLock() (unlock func()) {
	nativeMu.Lock()
	// longer than filelock.Wait: an agent's own command, run under it, can
	// take a while (Codex's fetches, Claude Code's start)
	let, _ := filelock.Lock(nativeStateFile()+".lock", nativeWait)
	return func() { let(); nativeMu.Unlock() }
}

// nativeWait is how long a delivery waits for another magpie's. A var for
// tests.
var nativeWait = 2 * time.Minute

func nativeStateFile() string { return filepath.Join(Dir(), "plugin-native.json") }

// nativeState is what magpie installed in the agents' plugin systems.
type nativeState struct {
	// Lanes are the plugin systems found at the last delivery, by key,
	// each the library agent id whose ticks it follows
	Lanes map[string]string `json:"lanes,omitempty"`
	// Given are, by lane, the plugins magpie installed there, each with
	// the token of the files it installed (nativeToken)
	Given map[string]map[string]string `json:"given,omitempty"`
	// Wanted are, by lane, the plugins it was to have at the last
	// delivery, with their tokens, installed or not (a command that
	// failed is tried again at the next sync, not at every change), and
	// Elsewhere the ones it loads from another marketplace
	Wanted    map[string]map[string]string `json:"wanted,omitempty"`
	Elsewhere map[string][]string          `json:"elsewhere,omitempty"`
}

// readNativeState: a file that isn't there is nothing installed; one
// that can't be read or parsed is unknown, an error.
func readNativeState() (*nativeState, error) {
	st := &nativeState{}
	b, err := os.ReadFile(nativeStateFile())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(b, st); err != nil {
			return nil, fmt.Errorf("plugin-native.json: %w", err)
		}
	}
	if st.Lanes == nil {
		st.Lanes = map[string]string{}
	}
	if st.Given == nil {
		st.Given = map[string]map[string]string{}
	}
	if st.Wanted == nil {
		st.Wanted = map[string]map[string]string{}
	}
	if st.Elsewhere == nil {
		st.Elsewhere = map[string][]string{}
	}
	return st, nil
}

// save writes st without its empty lists, which it leaves in st itself:
// a delivery saves as it goes, and fills them after.
func (st *nativeState) save() error {
	some := func(m map[string]map[string]string) map[string]map[string]string {
		m = maps.Clone(m)
		maps.DeleteFunc(m, func(_ string, g map[string]string) bool { return len(g) == 0 })
		return m
	}
	out := nativeState{Lanes: st.Lanes, Given: some(st.Given), Wanted: some(st.Wanted), Elsewhere: maps.Clone(st.Elsewhere)}
	maps.DeleteFunc(out.Elsewhere, func(_ string, g []string) bool { return len(g) == 0 })
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	return edit.WriteAtomic(nativeStateFile(), append(b, '\n'))
}

// nativeToken says which files of b were installed: a new fetch or an
// update gives another.
func nativeToken(b *Plugin) string { return b.Hash + "|" + b.Installed + "|" + b.Version }

// laneToken is b's token as agent id is given it: with how magpie makes the
// copy, where it makes one (agyStage), so that a copy made another way is
// replaced.
func laneToken(id string, b *Plugin) string {
	if id == "agy" {
		return nativeToken(b) + "|" + agyStaged
	}
	return nativeToken(b)
}

// nativeWhole is whether b can go to an agent as a plugin: as it came,
// a Claude Code plugin, every part of it still in the library.
func (l *Library) nativeWhole(b *Plugin) bool {
	if b.Pending || len(b.Extensions) > 0 || !isFile(filepath.Join(pluginDir(b.Name), ".claude-plugin", "plugin.json")) {
		return false
	}
	for _, n := range b.Skills {
		if s := l.skill(n); s == nil || s.Bundle != b.Name {
			return false
		}
	}
	for _, n := range b.MCP {
		if s := l.server(n); s == nil || s.Bundle != b.Name {
			return false
		}
	}
	for _, n := range b.Hooks {
		if h := l.hook(n); h == nil || h.Bundle != b.Name {
			return false
		}
	}
	for _, n := range b.Subagents {
		if s := l.subagent(n); s == nil || s.Bundle != b.Name {
			return false
		}
	}
	return true
}

// nativeLane is one agent's plugin system.
type nativeLane struct {
	key, agent, name string
	files            []string
	// has: magpie's plugin of that name is installed there, and on
	has func(name string) (bool, error)
	// elsewhere is the id the agent loads a plugin of b's name under
	// from anywhere but magpie, "" when it doesn't
	elsewhere func(b *Plugin) string
	add       func(b *Plugin, again bool) error
	drop      func(name string) error
	// clean takes magpie's marketplace out once it gives nothing there
	clean func() error
}

// nativeLanes are the plugin systems of the agents here.
func nativeLanes(all []*Target) []*nativeLane {
	var out []*nativeLane
	for _, a := range detected() {
		if a.WSL != "" || a.ID != "claude" && a.ID != "codex" && !agyPlugs(a) {
			continue
		}
		bin := nativeBin(a)
		switch {
		case bin == "":
		case a.ID == "claude":
			out = append(out, claudeLane(a, bin))
		case a.ID == "agy":
			out = append(out, agyLane(a, bin))
		default:
			out = append(out, codexLane(a, bin))
		}
	}
	for _, t := range all {
		if t.Agent == nil || t.Gone || (t.Agent.ID != "claude-desktop" && t.Agent.ID != agent.DesktopTwinID) {
			continue
		}
		for _, root := range t.Desktop {
			c := coworkDir(root)
			if c != "" && !slices.ContainsFunc(out, func(ln *nativeLane) bool { return ln.key == "desktop:"+c }) {
				out = append(out, coworkLane(t.Agent, c))
			}
		}
	}
	return out
}

// nativeAgent is whether a plugin can go whole to agent id.
func nativeAgent(id string) bool {
	return id == "claude" || id == "codex" || id == "claude-desktop" || id == agent.DesktopTwinID
}

// nativeWants are, by lane, the plugins each is to have, and those it
// would but loads from elsewhere already.
func (l *Library) nativeWants(lanes []*nativeLane) (map[string]map[string]*Plugin, map[string][]string) {
	out, away := map[string]map[string]*Plugin{}, map[string][]string{}
	for _, ln := range lanes {
		want := map[string]*Plugin{}
		for _, b := range l.nativeFor(ln.agent) {
			if ln.elsewhere != nil && ln.elsewhere(b) != "" {
				away[ln.key] = append(away[ln.key], b.Name)
				continue
			}
			c := *b
			want[b.Name] = &c
		}
		out[ln.key] = want
	}
	return out, away
}

// nativeFor are the plugins given whole to agent id.
func (l *Library) nativeFor(id string) []*Plugin {
	var out []*Plugin
	for _, b := range l.Plugins {
		if !b.Off && b.nativeTo(id) && l.nativeWhole(b) && b.wholeTo(id) {
			out = append(out, b)
		}
	}
	return out
}

// writeNativeMarket writes the library's plugins folder's marketplace.json,
// the plugins that can go whole in it.
func (l *Library) writeNativeMarket() error {
	type entry struct {
		Name        string `json:"name"`
		Source      string `json:"source"`
		Version     string `json:"version,omitempty"`
		Description string `json:"description,omitempty"`
	}
	list := []entry{}
	for _, b := range l.Plugins {
		if l.nativeWhole(b) {
			list = append(list, entry{Name: b.Name, Source: "./" + b.Name, Version: b.Version, Description: b.Description})
		}
	}
	slices.SortFunc(list, func(a, b entry) int { return strings.Compare(a.Name, b.Name) })
	doc := map[string]any{"name": nativeMarket, "owner": map[string]any{"name": "magpie"},
		"description": "The plugins in magpie's library", "plugins": list}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	p := filepath.Join(pluginsDir(), ".claude-plugin", "marketplace.json")
	if old, err := os.ReadFile(p); err == nil && string(old) == string(data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return edit.WriteAtomic(p, data)
}

// syncNative installs the library's plugins in the agents' plugin systems,
// and takes out the ones magpie put there that an agent is no longer to
// have. It takes the library's lock only to read it and its commands run
// without it. changed is whether anything was installed or taken out.
func syncNative(all []*Target, res *Result) (changed bool) {
	if !nativeDelivery {
		return false
	}
	defer nativeLock()()
	lanes := nativeLanes(all)
	b := newBackups()
	// again when the library changed while the commands ran: a plugin
	// taken out meanwhile is taken out here too. Each round tries once
	// more what the one before couldn't do, so that one's problems go.
	for range 3 {
		had := len(res.Problems)
		did, again := deliverNative(lanes, b, res)
		changed = changed || did
		if !again {
			break
		}
		res.Problems = res.Problems[:had]
	}
	if b.dir != "" {
		res.Backup = b.dir
	}
	return changed
}

// deliverNative is one round of syncNative; again is whether the library
// has other plugins for the lanes by its end than it had at its start.
func deliverNative(lanes []*nativeLane, b *backups, res *Result) (changed, again bool) {
	st, err := readNativeState()
	if err != nil {
		res.Problems = append(res.Problems, Problem{Agent: "library", What: "plugins", Error: err.Error()})
		return false, false
	}
	var wants map[string]map[string]*Plugin
	mu.Lock()
	l, err := load()
	if err == nil {
		wants, st.Elsewhere = l.nativeWants(lanes)
		if len(l.Plugins) > 0 || len(st.Given) > 0 {
			err = l.writeNativeMarket()
		}
	}
	mu.Unlock()
	if err != nil {
		res.Problems = append(res.Problems, Problem{Agent: "library", What: "plugins", Error: err.Error()})
		return false, false
	}
	st.Lanes = map[string]string{}
	for _, ln := range lanes {
		st.Lanes[ln.key] = ln.agent
		st.Wanted[ln.key] = nativeTokens(ln.agent, wants[ln.key])
		if st.Given[ln.key] == nil {
			st.Given[ln.key] = map[string]string{}
		}
	}
	// what each is to have is saved before any command runs, for a change
	// made meanwhile to see it differs (kickNative), and what each was
	// given after each command, for one stopped halfway to leave nothing
	// it installed out of the record
	saved := func() {
		if err := st.save(); err != nil {
			res.fail("library", "plugins", err)
		}
	}
	saved()
	for _, ln := range lanes {
		given, want := st.Given[ln.key], wants[ln.key]
		keep := func() bool {
			for _, p := range ln.files {
				if err := b.keep(ln.agent, p); err != nil {
					res.fail(ln.agent, "plugins", err)
					return false
				}
			}
			return true
		}
		for _, name := range slices.Sorted(maps.Keys(given)) {
			if _, ok := want[name]; ok {
				continue
			}
			if !keep() {
				break
			}
			if err := ln.drop(name); err != nil {
				res.fail(ln.agent, "plugin:"+name, err)
				continue
			}
			delete(given, name)
			saved()
			changed = true
			res.changed(ln.agent)
		}
		for _, name := range slices.Sorted(maps.Keys(want)) {
			p := want[name]
			tok := laneToken(ln.agent, p)
			on, err := ln.has(name)
			if err != nil {
				// unknown: nothing is installed over it
				res.fail(ln.agent, "plugin:"+name, err)
				continue
			}
			if on && given[name] == tok {
				continue
			}
			if !keep() {
				break
			}
			if err := ln.add(p, on); err != nil {
				res.fail(ln.agent, "plugin:"+name, err)
				continue
			}
			if on, err := ln.has(name); err != nil || !on {
				res.fail(ln.agent, "plugin:"+name, fmt.Errorf("%s's command ran, but %s isn't installed there", ln.name, name))
				continue
			}
			given[name] = tok
			saved()
			changed = true
			res.changed(ln.agent)
		}
		if len(given) == 0 && len(want) == 0 && ln.clean != nil {
			if err := ln.clean(); err != nil {
				res.fail(ln.agent, "plugins", err)
			}
		}
	}
	// a lane no longer here (the agent uninstalled) keeps its record: its
	// files may be back, and nothing can be taken out of them meanwhile
	mu.Lock()
	defer mu.Unlock()
	if l, err = load(); err != nil {
		return changed, false // the sync's next step says so
	}
	now, _ := l.nativeWants(lanes)
	return changed, slices.ContainsFunc(lanes, func(ln *nativeLane) bool {
		return !maps.Equal(nativeTokens(ln.agent, now[ln.key]), st.Wanted[ln.key])
	})
}

// nativeTokens are ps' tokens as agent id is given them, by name.
func nativeTokens(id string, ps map[string]*Plugin) map[string]string {
	out := map[string]string{}
	for name, p := range ps {
		out[name] = laneToken(id, p)
	}
	return out
}

// kickNative starts a sync in the background when a change left what the
// agents' plugin systems are to have other than at the last delivery:
// the commands can take a while, and never run under the library's lock.
// l is the library as the change saved it, under the lock.
func (l *Library) kickNative() {
	if !nativeDelivery {
		return
	}
	st, err := readNativeState()
	if err != nil {
		return
	}
	if _, err := os.Lstat(nativeStateFile()); errors.Is(err, fs.ErrNotExist) {
		// no delivery yet, and so no lanes to compare: a plugin imported
		// by a command before magpie's first sync
		if slices.ContainsFunc(l.Plugins, func(b *Plugin) bool {
			return !b.Off && (slices.ContainsFunc(b.Agents, nativeAgent) || b.nativeTo("agy")) && l.nativeWhole(b)
		}) {
			resync("a plugin change")
		}
		return
	}
	for key, id := range st.Lanes {
		want := map[string]string{}
		for _, b := range l.nativeFor(id) {
			if !slices.Contains(st.Elsewhere[key], b.Name) {
				want[b.Name] = laneToken(id, b)
			}
		}
		if !maps.Equal(want, st.Wanted[key]) {
			resync("a plugin change")
			return
		}
	}
}

// nativeGiven are, by plugin, the agents magpie installed it in as their
// own plugin, for the page.
func nativeGiven() map[string][]string {
	st, err := readNativeState()
	if err != nil {
		return nil
	}
	out := map[string][]string{}
	for key, given := range st.Given {
		id := st.Lanes[key]
		if id == "" {
			continue
		}
		for name := range given {
			for _, id := range nativeIDs(id) {
				if !slices.Contains(out[name], id) {
					out[name] = append(out[name], id)
				}
			}
		}
	}
	for _, v := range out {
		slices.Sort(v)
	}
	return out
}

// nativeAside takes t's agent out of the parts of the plugins magpie
// installed in its own plugin system, for one step of a sync, as
// claudeAside does for Claude Code: the returned func puts each back.
// Codex's skills, servers and hooks; Desktop's skills alone, as its
// servers are its chats' too, and Antigravity's, whose servers magpie
// gives it apart from the plugin.
func (l *Library) nativeAside(t *Target) func() {
	if t == nil || t.Agent == nil || len(l.Plugins) == 0 {
		return func() {}
	}
	id := t.Agent.ID
	var names []string
	skillsOnly := false
	switch {
	case id == "codex" && t.Agent.WSL == "":
		names = codexMagpiePlugins(t.Agent.Dir)
	case t.Desktop != nil && (id == "claude-desktop" || id == agent.DesktopTwinID):
		names, skillsOnly = coworkMagpiePlugins(t.Desktop), true
	case (id == "agy" || id == "antigravity") && t.Agent.WSL == "":
		names, skillsOnly = agyMagpiePlugins(), true
	}
	if len(names) == 0 {
		return func() {}
	}
	var undo []func()
	// both of Antigravity's: its skills folder is one, and a skill the other
	// is given would stay in it
	ids := nativeIDs(id)
	take := func(agents *[]string) {
		if slices.ContainsFunc(*agents, func(a string) bool { return slices.Contains(ids, a) }) {
			old := *agents
			*agents = slices.DeleteFunc(slices.Clone(old), func(a string) bool { return slices.Contains(ids, a) })
			undo = append(undo, func() { *agents = old })
		}
	}
	for _, name := range names {
		b := l.plugin(name)
		if b == nil {
			continue
		}
		for _, n := range b.Skills {
			if s := l.skill(n); s != nil && s.Bundle == name {
				take(&s.Agents)
			}
		}
		if skillsOnly {
			continue
		}
		for _, n := range b.MCP {
			if s := l.server(n); s != nil && s.Bundle == name {
				take(&s.Agents)
			}
		}
		for _, n := range b.Hooks {
			if h := l.hook(n); h != nil && h.Bundle == name {
				take(&h.Agents)
			}
		}
	}
	return func() {
		for _, u := range slices.Backward(undo) {
			u()
		}
	}
}

// ---- Claude Code ---------------------------------------------------------------

func claudeLane(a *agent.Agent, bin string) *nativeLane {
	dir := claudeDir()
	known := filepath.Join(dir, "plugins", "known_marketplaces.json")
	ln := &nativeLane{key: "claude", agent: "claude", name: a.Name, files: []string{
		filepath.Join(dir, "settings.json"), filepath.Join(dir, "plugins", "installed_plugins.json"), known}}
	id := func(name string) string { return name + "@" + nativeMarket }
	ln.has = func(name string) (bool, error) {
		inst, err := readClaudeJSON(filepath.Join(dir, "plugins", "installed_plugins.json"))
		if err != nil {
			return false, err
		}
		var doc struct {
			Plugins map[string][]json.RawMessage `json:"plugins"`
		}
		if inst != nil {
			if err := json.Unmarshal(inst, &doc); err != nil {
				return false, fmt.Errorf("installed_plugins.json: %w", err)
			}
		}
		if len(doc.Plugins[id(name)]) == 0 {
			return false, nil
		}
		on := claudeEnabledIn(filepath.Join(dir, "settings.json"))
		v, set := on[id(name)]
		return !set || v, nil
	}
	ln.elsewhere = func(b *Plugin) string {
		on := claudeLoads("")
		maps.DeleteFunc(on, func(k string, _ bool) bool { return strings.HasSuffix(k, "@"+nativeMarket) })
		return b.claudeID(on, claudeMarketRepos())
	}
	market := func() (string, bool) {
		raw, _ := readClaudeJSON(known)
		var m map[string]struct {
			InstallLocation string `json:"installLocation"`
		}
		if raw == nil || json.Unmarshal(raw, &m) != nil {
			return "", false
		}
		e, ok := m[nativeMarket]
		return e.InstallLocation, ok
	}
	ln.add = func(b *Plugin, again bool) error {
		if at, ok := market(); !ok || realDir(at) != realDir(pluginsDir()) {
			if ok {
				// another library's folder (a moved one)
				if _, err := nativeRun(bin, nil, "plugin", "marketplace", "remove", nativeMarket); err != nil {
					return err
				}
			}
			if _, err := nativeRun(bin, nil, "plugin", "marketplace", "add", pluginsDir()); err != nil {
				return err
			}
		} else if _, err := nativeRun(bin, nil, "plugin", "marketplace", "update", nativeMarket); err != nil {
			return err
		}
		if again {
			if _, err := nativeRun(bin, nil, "plugin", "uninstall", "--keep-data", id(b.Name)); err != nil {
				return err
			}
		}
		_, err := nativeRun(bin, nil, "plugin", "install", id(b.Name))
		return err
	}
	ln.drop = func(name string) error {
		if inst, _ := ln.has(name); !inst {
			return nil
		}
		_, err := nativeRun(bin, nil, "plugin", "uninstall", "--keep-data", id(name))
		return err
	}
	ln.clean = func() error {
		if _, ok := market(); !ok {
			return nil
		}
		_, err := nativeRun(bin, nil, "plugin", "marketplace", "remove", nativeMarket)
		return err
	}
	return ln
}

// ---- Codex -------------------------------------------------------------------------

// codexMagpiePlugins are the plugins of magpie's marketplace Codex has
// on in its config.toml (home is its CODEX_HOME).
func codexMagpiePlugins(home string) []string {
	if home == "" {
		home = codexDir()
	}
	_, plugins, err := ctxCodexRead(&agent.Agent{Dir: home})
	if err != nil {
		return nil
	}
	var out []string
	for k, v := range plugins {
		name, ok := strings.CutSuffix(k, "@"+nativeMarket)
		if p, isMap := v.(map[string]any); ok && name != "" && isMap && p["enabled"] != false {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func codexLane(a *agent.Agent, bin string) *nativeLane {
	home := a.Dir
	if home == "" {
		home = codexDir()
	}
	env := []string{"CODEX_HOME=" + home}
	x := &agent.Agent{Dir: home}
	ln := &nativeLane{key: "codex", agent: "codex", name: a.Name, files: []string{ctxCodexConfig(x)}}
	id := func(name string) string { return name + "@" + nativeMarket }
	ln.has = func(name string) (bool, error) {
		_, plugins, err := ctxCodexRead(x)
		if err != nil {
			return false, err
		}
		p, ok := plugins[id(name)].(map[string]any)
		return ok && p["enabled"] != false, nil
	}
	ln.elsewhere = func(b *Plugin) string {
		_, plugins, err := ctxCodexRead(x)
		if err != nil {
			return ""
		}
		for _, k := range slices.Sorted(maps.Keys(plugins)) {
			name, market, _ := strings.Cut(k, "@")
			p, _ := plugins[k].(map[string]any)
			if name == b.Name && market != nativeMarket && p != nil && p["enabled"] != false {
				return k
			}
		}
		return ""
	}
	market := func() (string, bool) {
		markets, _, err := ctxCodexRead(x)
		if err != nil {
			return "", false
		}
		m, ok := markets[nativeMarket].(map[string]any)
		src, _ := m["source"].(string)
		return src, ok
	}
	ln.add = func(b *Plugin, again bool) error {
		if at, ok := market(); !ok || realDir(at) != realDir(pluginsDir()) {
			if ok {
				if _, err := nativeRun(bin, env, "plugin", "marketplace", "remove", nativeMarket); err != nil {
					return err
				}
			}
			if _, err := nativeRun(bin, env, "plugin", "marketplace", "add", pluginsDir()); err != nil {
				return err
			}
		}
		if again {
			if _, err := nativeRun(bin, env, "plugin", "remove", id(b.Name)); err != nil {
				return err
			}
		}
		_, err := nativeRun(bin, env, "plugin", "add", id(b.Name))
		return err
	}
	ln.drop = func(name string) error {
		_, plugins, err := ctxCodexRead(x)
		if err != nil {
			return err
		}
		if _, ok := plugins[id(name)]; !ok {
			return nil
		}
		_, err = nativeRun(bin, env, "plugin", "remove", id(name))
		return err
	}
	ln.clean = func() error {
		if _, ok := market(); !ok {
			return nil
		}
		_, err := nativeRun(bin, env, "plugin", "marketplace", "remove", nativeMarket)
		return err
	}
	return ln
}

// ---- Claude Desktop's Cowork ------------------------------------------------------

// coworkDir is the cowork_plugins folder of the account whose
// skills-plugin root is, "" when Cowork has no folder for it: root is
// <userData>/local-agent-mode-sessions/skills-plugin/<a>/<b>, the
// account's <userData>/local-agent-mode-sessions/<a>/<b>, or the short
// form Desktop uses when it is there (each uuid's first eight letters,
// lower case; zD in 2.7032's index).
func coworkDir(root string) string {
	root = filepath.Clean(root)
	b := filepath.Base(root)
	a := filepath.Base(filepath.Dir(root))
	sessions := filepath.Dir(filepath.Dir(filepath.Dir(root)))
	short := func(s string) string {
		if len(s) == 36 && strings.Count(s, "-") == 4 {
			return strings.ToLower(s[:8])
		}
		return s
	}
	for _, d := range []string{filepath.Join(sessions, short(a), short(b)), filepath.Join(sessions, a, b)} {
		if isDir(d) {
			return filepath.Join(d, "cowork_plugins")
		}
	}
	return ""
}

// coworkMagpiePlugins are the plugins magpie installed, and Desktop has
// on, in every one of roots' accounts: a skill is left out of Desktop's
// skills-plugin only where each account has its plugin.
func coworkMagpiePlugins(roots []string) []string {
	var out []string
	for i, root := range roots {
		c := coworkDir(root)
		if c == "" {
			return nil
		}
		var here []string
		inst, _ := readJSONFile(filepath.Join(c, "installed_plugins.json"))
		plugins, _ := inst["plugins"].(map[string]any)
		on := claudeEnabledIn(filepath.Join(filepath.Dir(c), "cowork_settings.json"))
		for k := range plugins {
			name, ok := strings.CutSuffix(k, "@"+coworkMarket)
			if !ok || name == "" || !isFile(filepath.Join(c, "marketplaces", coworkMarket, name, nativeMark)) {
				continue
			}
			if v, set := on[k]; set && !v {
				continue
			}
			here = append(here, name)
		}
		if i == 0 {
			out = here
		} else {
			out = slices.DeleteFunc(out, func(n string) bool { return !slices.Contains(here, n) })
		}
	}
	slices.Sort(out)
	return out
}

func coworkLane(a *agent.Agent, c string) *nativeLane {
	market := filepath.Join(c, "marketplaces", coworkMarket)
	manifest := filepath.Join(market, ".claude-plugin", "marketplace.json")
	installed := filepath.Join(c, "installed_plugins.json")
	known := filepath.Join(c, "known_marketplaces.json")
	settings := filepath.Join(filepath.Dir(c), "cowork_settings.json")
	ln := &nativeLane{key: "desktop:" + c, agent: a.ID, name: a.Name, files: []string{installed, known, settings, manifest}}
	id := func(name string) string { return name + "@" + coworkMarket }
	ln.has = func(name string) (bool, error) {
		inst, err := readJSONIfThere(installed)
		if err != nil {
			return false, err
		}
		plugins, _ := inst["plugins"].(map[string]any)
		if list, _ := plugins[id(name)].([]any); len(list) == 0 || !isFile(filepath.Join(market, name, nativeMark)) {
			return false, nil
		}
		v, set := claudeEnabledIn(settings)[id(name)]
		return !set || v, nil
	}
	ln.elsewhere = func(b *Plugin) string {
		inst, _ := readJSONFile(installed)
		plugins, _ := inst["plugins"].(map[string]any)
		for _, k := range slices.Sorted(maps.Keys(plugins)) {
			name, m, _ := strings.Cut(k, "@")
			if name == b.Name && m != coworkMarket {
				return k
			}
		}
		// the user's own upload of that name
		if p := filepath.Join(market, b.Name); isDir(p) && !isFile(filepath.Join(p, nativeMark)) {
			return id(b.Name)
		}
		return ""
	}
	ln.add = func(b *Plugin, _ bool) error {
		version := "0.0.0"
		if m, err := readJSONFile(filepath.Join(pluginDir(b.Name), ".claude-plugin", "plugin.json")); err == nil && plStr(m["version"]) != "" {
			version = plStr(m["version"])
		}
		dst := filepath.Join(market, b.Name)
		if isDir(dst) && !isFile(filepath.Join(dst, nativeMark)) {
			return fmt.Errorf("Claude Desktop has a plugin of its own named %s", b.Name)
		}
		if err := coworkCopy(pluginDir(b.Name), dst, nativeToken(b)); err != nil {
			return err
		}
		now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		if err := patchJSON(manifest, func(m map[string]any) {
			if len(m) == 0 {
				m["name"], m["version"], m["description"] = coworkMarket, "1.0.0", "Locally uploaded plugins via Claude Desktop app"
				m["owner"] = map[string]any{"name": "Local User"}
			}
			list, _ := m["plugins"].([]any)
			list = slices.DeleteFunc(list, func(e any) bool { x, _ := e.(map[string]any); return plStr(x["name"]) == b.Name })
			m["plugins"] = append(list, map[string]any{"name": b.Name, "version": version, "source": "./" + b.Name})
		}); err != nil {
			return err
		}
		if err := patchJSON(known, func(m map[string]any) {
			if e, _ := m[coworkMarket].(map[string]any); e != nil && plStr(e["installLocation"]) == market {
				return
			}
			m[coworkMarket] = map[string]any{"source": map[string]any{"source": "directory", "path": market}, "installLocation": market, "lastUpdated": now}
		}); err != nil {
			return err
		}
		if err := patchJSON(installed, func(m map[string]any) {
			m["version"] = 2
			plugins, _ := m["plugins"].(map[string]any)
			if plugins == nil {
				plugins = map[string]any{}
			}
			first := now
			list, _ := plugins[id(b.Name)].([]any)
			list = slices.DeleteFunc(list, func(e any) bool {
				x, _ := e.(map[string]any)
				if plStr(x["scope"]) == "user" && plStr(x["installedAt"]) != "" {
					first = plStr(x["installedAt"])
				}
				return plStr(x["scope"]) == "user"
			})
			plugins[id(b.Name)] = append(list, map[string]any{"scope": "user", "installPath": dst, "version": version, "installedAt": first, "lastUpdated": now})
			m["plugins"] = plugins
		}); err != nil {
			return err
		}
		return patchJSON(settings, func(m map[string]any) {
			on, _ := m["enabledPlugins"].(map[string]any)
			if on == nil {
				on = map[string]any{}
			}
			on[id(b.Name)] = true
			m["enabledPlugins"] = on
		})
	}
	ln.drop = func(name string) error {
		dst := filepath.Join(market, name)
		if isDir(dst) && !isFile(filepath.Join(dst, nativeMark)) {
			return nil // the user's own now
		}
		if err := patchJSON(installed, func(m map[string]any) {
			if plugins, _ := m["plugins"].(map[string]any); plugins != nil {
				delete(plugins, id(name))
			}
		}); err != nil {
			return err
		}
		if err := patchJSON(settings, func(m map[string]any) {
			if on, _ := m["enabledPlugins"].(map[string]any); on != nil {
				delete(on, id(name))
			}
		}); err != nil {
			return err
		}
		if err := patchJSON(manifest, func(m map[string]any) {
			if list, ok := m["plugins"].([]any); ok {
				m["plugins"] = slices.DeleteFunc(list, func(e any) bool { x, _ := e.(map[string]any); return plStr(x["name"]) == name })
			}
		}); err != nil {
			return err
		}
		return os.RemoveAll(dst)
	}
	return ln
}

// readJSONIfThere is a JSON file's object, empty when there is no file,
// an error when it can't be read or parsed.
func readJSONIfThere(p string) (map[string]any, error) {
	m, err := readJSONFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	return m, err
}

// patchJSON changes a JSON file's object with f and writes it whole again
// (temp and rename); one that isn't there starts empty, one that can't
// be read or parsed is left as it is, an error. A file f leaves as it
// was isn't written.
func patchJSON(p string, f func(map[string]any)) error {
	m, err := readJSONIfThere(p)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(p), err)
	}
	if m == nil {
		m = map[string]any{}
	}
	before, _ := json.Marshal(m)
	_, had := os.Stat(p)
	f(m)
	after, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if had == nil && string(before) == string(after) {
		return nil
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return edit.WriteAtomic(p, append(out, '\n'))
}

// coworkCopy puts a copy of the plugin's folder at dst, every file a real
// one (Desktop refuses a link), and magpie's mark in it, through a
// folder beside it renamed over the old copy.
func coworkCopy(from, dst, token string) error {
	next := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".magpie-next")
	os.RemoveAll(next)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	src := realDir(from)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(next, rel)
		if d.IsDir() {
			if d.Name() == ".git" && p != src {
				return filepath.SkipDir
			}
			return os.MkdirAll(to, 0o755)
		}
		fi, err := os.Stat(p) // a link's target, when it is a file
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fi.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
	if err == nil {
		err = os.WriteFile(filepath.Join(next, nativeMark), []byte("copied from "+from+" by magpie, and copied again when it changes\n"+token+"\n"), 0o644)
	}
	if err != nil {
		os.RemoveAll(next)
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		os.RemoveAll(next)
		return err
	}
	if err := os.Rename(next, dst); err != nil {
		os.RemoveAll(next)
		return err
	}
	return nil
}
