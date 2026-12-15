package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/plugin"
)

// context-mode ships a release every day or two, often with a fix for one
// agent or one system: 2.2.14 stopped a Windows hook's exit from waiting on
// its database's flushes (0.38 to 4.9 seconds, under Codex's 5-second hook
// timeout), which a copy installed at 2.2.12 never gets (KwenSiu on X). An
// agent's copy stays at the version it was installed at until that agent's
// own update runs, so each row the switch is on for offers context-mode's
// documented update for that agent (UPGRADE_HOST_COMMAND in its
// src/core/contracts/constants.ts, docs/install/<agent>.md):
//
//   - Claude Code: `claude plugin marketplace update context-mode`, then
//     `claude plugin update context-mode@context-mode` (the update alone
//     reads the marketplace's old copy and says it is at the latest);
//   - Codex: `codex plugin marketplace upgrade context-mode`, which
//     reinstalls the cached plugin from the marketplace's new copy;
//   - Gemini CLI, Qwen Code: `<cli> extensions update context-mode`, which
//     asks "Do you want to continue? [Y/n]": with nobody to answer, Gemini
//     waits forever and Qwen leaves the old version and exits 0, so the
//     user's click is the yes on its stdin;
//   - ZCode: `zcode plugins update context-mode@context-mode`;
//   - OpenCode 2: `opencode plugin update context-mode`; 1.19, whose
//     `plugin update` installs the npm package named "update": `opencode
//     plugin context-mode --global --force`;
//   - Pi: `pi update npm:context-mode`, this package alone (`pi update
//     --extensions` would update every package the user has);
//   - omp: `omp plugin upgrade context-mode`.
//
// context-mode's own repair (`context-mode setup --repair`) is not offered:
// it is the npm route's, and installs a second copy from npm's global
// folder for Claude Code, OpenCode and Pi beside the one the agent's own
// command installed; the switch off and on again is the repair by the
// agent's own commands.

// ctxLatest is npm's latest context-mode as last read: good for six hours,
// a failure for fifteen minutes.
var ctxLatest struct {
	sync.Mutex
	v    string
	next time.Time
}

// ctxNPMLatest reads npm's latest context-mode. A var for tests.
var ctxNPMLatest = func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return plugin.NPMLatest(ctx, ctxName)
}

// CtxModeLatest is npm's latest context-mode, from the registry unless it
// was read lately; "" when it can't be read and never could.
func CtxModeLatest() string {
	ctxLatest.Lock()
	defer ctxLatest.Unlock()
	if time.Now().Before(ctxLatest.next) {
		return ctxLatest.v
	}
	ver, err := ctxNPMLatest()
	if err != nil || !biliVersionRe.MatchString(ver) {
		ctxLatest.next = time.Now().Add(15 * time.Minute)
		return ctxLatest.v
	}
	ctxLatest.v, ctxLatest.next = strings.TrimPrefix(ver, "v"), time.Now().Add(6*time.Hour)
	return ctxLatest.v
}

// CheckLatest fills in Latest when an agent here has context-mode on.
func (v *CtxModeView) CheckLatest() {
	for _, a := range v.Agents {
		if a.On {
			v.Latest = CtxModeLatest()
			return
		}
	}
}

// UpdateCtxMode updates context-mode for an agent that has it, with that
// agent's own update command.
func UpdateCtxMode(id string) (*CtxModeView, error) {
	ctxMu.Lock()
	defer ctxMu.Unlock()
	var a *agent.Agent
	for _, x := range ctxAgents() {
		if x.ID == id {
			a = x
		}
	}
	lane, ok := ctxLanes[ctxKind(id)]
	switch {
	case !ok:
		return nil, fmt.Errorf("context-mode isn't offered for %s", id)
	case a == nil:
		return nil, fmt.Errorf("%s isn't installed", id)
	}
	if wsl, noCLI := ctxCant(a); wsl != "" {
		return nil, fmt.Errorf("%s is in WSL %s, where it runs the distro's own Node.js and commands: magpie updates context-mode only for agents on this computer", a.Name, wsl)
	} else if noCLI {
		return nil, fmt.Errorf("context-mode is updated with %s's own command, which isn't on this computer: install %s's command line first", a.Name, a.Name)
	}
	if on, err := lane.on(a); err != nil {
		return nil, err
	} else if !on {
		return nil, fmt.Errorf("%s doesn't have context-mode on: switch it on, which installs the latest", a.Name)
	}
	// the update runs context-mode's own install scripts and hooks with
	// node, as switching it on does
	if err := ctxNodeErr(); err != nil {
		return nil, err
	}
	b := newBackups()
	if lane.files != nil {
		for _, p := range lane.files(a) {
			if err := b.keep(a.ID, p); err != nil {
				return nil, err
			}
		}
	}
	if err := lane.update(a); err != nil {
		return nil, err
	}
	v := ReadCtxMode()
	v.Restart, v.Backup = []string{id}, b.dir
	if b.dir != "" {
		pruneBackups()
	}
	return v, nil
}

// ctxVersionOf is the version of a's context-mode, "" when it can't be
// told.
func ctxVersionOf(a *agent.Agent) string {
	if f := ctxLanes[ctxKind(a.ID)].version; f != nil {
		return f(a)
	}
	return ""
}

// ---- each agent's ----

func ctxClaudeVersion(a *agent.Agent) string {
	raw, err := readClaudeJSON(filepath.Join(ctxClaudeDir(a), "plugins", "installed_plugins.json"))
	if err != nil || raw == nil {
		return ""
	}
	var inst struct {
		Plugins map[string][]struct {
			Scope   string `json:"scope"`
			Version string `json:"version"`
		} `json:"plugins"`
	}
	if json.Unmarshal(raw, &inst) != nil {
		return ""
	}
	// the user's own install is the one the switch made; a project's
	// install of another version is that project's
	rs := inst.Plugins[ctxPlugin]
	for _, r := range rs {
		if r.Scope == "user" {
			return r.Version
		}
	}
	if len(rs) > 0 {
		return rs[0].Version
	}
	return ""
}

func ctxClaudeUpdate(a *agent.Agent) error {
	bin, env := ctxBin(a), ctxClaudeEnv(a)
	if bin == "" {
		var err error
		if bin, err = ctxGetClaude(); err != nil {
			return err
		}
	}
	// the marketplace's copy first: `plugin update` compares the
	// installed version with it, and an old copy says it is the latest
	if _, err := ctxRun(bin, env, "plugin", "marketplace", "update", ctxName); err != nil {
		return err
	}
	_, err := ctxRun(bin, env, "plugin", "update", ctxPlugin)
	return err
}

// ctxCodexVersion is the newest version in Codex's plugin cache:
// plugins/cache/<marketplace>/<plugin>/<version> (0.172), or
// plugins/cache/<plugin>/<version> as a Windows report showed it.
func ctxCodexVersion(a *agent.Agent) string {
	c := filepath.Join(a.Dir, "plugins", "cache", ctxName)
	if v := ctxNewestDir(filepath.Join(c, ctxName)); v != "" {
		return v
	}
	return ctxNewestDir(c)
}

// ctxNewestDir is the newest version among dir's folders' names.
func ctxNewestDir(dir string) string {
	es, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best := ""
	for _, e := range es {
		if n := e.Name(); e.IsDir() && biliVersionRe.MatchString(n) && (best == "" || agent.Newer(n, best)) {
			best = n
		}
	}
	return best
}

func ctxCodexUpdate(a *agent.Agent) error {
	_, err := ctxRun(ctxBin(a), nil, "plugin", "marketplace", "upgrade", ctxName)
	return err
}

// ctxExtensionVersion is the version in the extension's own manifest
// (gemini-extension.json, qwen-extension.json).
func ctxExtensionVersion(a *agent.Agent) string {
	raw, err := os.ReadFile(filepath.Join(a.Dir, "extensions", ctxName, ctxKind(a.ID)+"-extension.json"))
	if err != nil {
		return ""
	}
	var m struct{ Version string }
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	return m.Version
}

func ctxExtensionUpdate(a *agent.Agent) error {
	_, err := ctxRunYes(ctxBin(a), nil, "extensions", "update", ctxName)
	return err
}

func ctxZCodeUpdate(a *agent.Agent) error {
	_, err := ctxRun(ctxBin(a), nil, "plugins", "update", ctxPlugin)
	return err
}

// ctxOpenCodeVersion is what the opencode CLI says its version is. A var
// for tests.
var ctxOpenCodeVersion = func(a *agent.Agent) string { return a.InstalledVersion() }

func ctxOpenCodeUpdate(a *agent.Agent) error {
	bin := ctxBin(a)
	v := ctxOpenCodeVersion(a)
	major, err := strconv.Atoi(strings.SplitN(strings.TrimPrefix(v, "v"), ".", 2)[0])
	if v == "" || err != nil {
		// 1.19's `plugin update` installs the npm package "update": which
		// line to run is never guessed
		return fmt.Errorf("magpie can't tell which OpenCode %s is, so it doesn't know its update command", bin)
	}
	if major < 2 {
		_, err := ctxRun(bin, nil, "plugin", ctxName, "--global", "--force")
		return err
	}
	// OpenCode 2 asks its background service, which answers that a plugin
	// "is not configured" until it has read the config, a second or so
	// after it starts (2.4.5): asked again then
	for i := 0; ; i++ {
		out, err := ctxRun(bin, nil, "plugin", "update", ctxName)
		if err == nil || i == 4 || !strings.Contains(out, "is not configured") {
			return err
		}
		ctxPause(time.Second)
	}
}

// ctxPause waits between tries. A var for tests.
var ctxPause = time.Sleep

func ctxPiVersion(a *agent.Agent) string {
	p, err := piPlaceOf(a.ID)
	if err != nil {
		return ""
	}
	s, err := p.settings()
	if err != nil {
		return ""
	}
	id := p.piIdentity(ctxPiPkg)
	for _, r := range s.pkgs {
		if pk, ok := piPackageOf(r); ok && p.piIdentity(pk.Source) == id {
			_, v := p.installed(pk)
			return v
		}
	}
	return ""
}

func ctxPiUpdate(a *agent.Agent) error {
	piMu.Lock()
	defer piMu.Unlock()
	p, err := piPlaceOf(a.ID)
	if err != nil {
		return err
	}
	bin := piBin(p)
	if bin == "" {
		return fmt.Errorf("magpie can't find the pi command to update context-mode with")
	}
	if err := newBackups().keep(p.a.ID, p.settingsPath()); err != nil {
		return err
	}
	// this package alone: `pi update --extensions` updates every one
	_, err = piRun(bin, p.dir, "update", ctxPiPkg)
	return err
}

func ctxOmpVersion(a *agent.Agent) string {
	p, err := ompPlaceOf(a.ID)
	if err != nil {
		return ""
	}
	x, err := p.plugin(ctxName)
	if err != nil {
		return ""
	}
	return x.Version
}

func ctxOmpUpdate(a *agent.Agent) error {
	ompMu.Lock()
	defer ompMu.Unlock()
	p, err := ompPlaceOf(a.ID)
	if err != nil {
		return err
	}
	bin := ompBin(p)
	if bin == "" {
		return errors.New("magpie can't find the omp command to update context-mode with")
	}
	b := newBackups()
	for _, f := range []string{p.pkgPath(), p.lockPath(), p.registryPath()} {
		if err := b.keep(p.a.ID, f); err != nil {
			return err
		}
	}
	_, err = ompRun(bin, p, "upgrade", ctxName)
	return err
}
