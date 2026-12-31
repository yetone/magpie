package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// Orca (orca.dev, github.com/stablyai/orca, read at v1.4.290) is a
// desktop app that runs agents in parallel worktrees. It keeps no provider
// of its own: its chat runs the user's own Codex and Claude Code CLIs
// (src/main/runtime/agent-session/installation/
// structured-agent-runtime-registrations.ts), each on that CLI's own
// settings. Codex's managed homes mirror ~/.codex/config.toml
// (src/main/codex-accounts/managed-homes/codex-config-mirror.ts), model
// providers and model_catalog_json kept; a Claude profile has
// ~/.claude/settings.json synced in (src/main/claude-accounts/profiles/
// setup/claude-profile-provisioning.ts). Its own settings (agentDefaultEnv
// and the rest) are in a SQLite profile store, which is the app's alone
// (src/main/persistence/profile-state/legacy-json/README.md). So Orca is
// on magpie exactly when the Codex and Claude Code it runs are: connecting
// it connects those of them installed here and not on magpie yet, and
// turning it off takes off again the ones it connected. One the user
// connected themselves is theirs and stays on: with none magpie connected
// along with Orca, turning Orca off is refused and says to disconnect
// them (FollowsError; eerttreeeert on X).
//
// Its Codex sessions say clientInfo orca_desktop (src/main/codex/
// app-server/codex-app-server-handshake.ts), which Codex sends as its
// User-Agent's product. The gateway counts such a turn, which carries
// Codex's turn headers, as Codex's (codexForHost; HeavenZhi on X), as it
// does T3 Code's: UA names the rest, and the calls recorded as Orca's
// before.

// orcaEngines are the magpie agents Orca's chat runs, in order.
var orcaEngines = []string{"codex", "claude"}

// orcaEngine is the magpie agent of an engine; a var so tests can stand
// one in.
var orcaEngine = func(id string) *Agent {
	home, _ := homes()
	switch id {
	case "codex":
		return codex(home)
	case "claude":
		return claude(home)
	}
	return nil
}

// orcaJoinedKey is the stash key of the engines magpie connected along
// with Orca, for its Disconnect to take off again.
const orcaJoinedKey = "orca.joined"

var (
	noticeOrca       = newNotice("Orca's new sessions run on magpie; sessions already open keep what they had.")
	noticeOrcaJoined = newNotice("Orca runs {agents} with their own settings, so magpie connected them too; turning Orca off disconnects them again.")
	errOrcaNoEngine  = errors.New("Orca runs Codex and Claude Code: install either one, then connect Orca")
)

// orcaNote is the provider's note.
const orcaNote = "the Codex and Claude Code it runs are connected to magpie"

// orcaJoined is an engine magpie connected along with Orca, and whether
// the user had disconnected it before that.
type orcaJoined struct {
	Agent string `json:"agent"`
	Off   bool   `json:"off,omitempty"`
}

func orcaJoinedNow() []orcaJoined {
	var js []orcaJoined
	if s := stashShared()[orcaJoinedKey]; s != "" {
		json.Unmarshal([]byte(s), &js)
	}
	return slices.DeleteFunc(js, func(j orcaJoined) bool { return j.Agent == "" })
}

func orcaJoinedSave(js []orcaJoined) {
	if len(js) == 0 {
		forget(orcaJoinedKey)
		return
	}
	b, _ := json.Marshal(js)
	stash(map[string]string{orcaJoinedKey: string(b)})
}

// orcaUserLeft: the user disconnected the engine id themselves. Connected
// again after, it is theirs, and Orca's Disconnect leaves it on. Orca
// runs on it, so Orca is off magpie now too, by the user's say, not
// changed outside magpie.
func orcaUserLeft(id string) {
	if !slices.Contains(orcaEngines, id) {
		return
	}
	js := orcaJoinedNow()
	if left := slices.DeleteFunc(slices.Clone(js), func(j orcaJoined) bool { return j.Agent == id }); len(left) != len(js) {
		orcaJoinedSave(left)
	}
	(&Agent{ID: "orca"}).forgetSetUp()
}

// orcaOS is the system Orca's folders are looked for on; tests stand in
// another.
var orcaOS = runtime.GOOS

// orcaDataDir is Orca's Electron userData folder: its productName, Orca
// (config/electron-builder.config.cjs), under the system's app data
// folder.
func orcaDataDir(home, cfg string) string {
	switch orcaOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Orca")
	case "windows":
		d := appdir.Getenv("APPDATA")
		if d == "" {
			d = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(d, "Orca")
	}
	return filepath.Join(cfg, "Orca")
}

// OrcaClaudeConfigs are the .claude.json files of the Claude Code
// accounts Orca manages, each Claude Code's own while Orca runs it on that
// account with CLAUDE_CONFIG_DIR at the profile's home: <userData>/
// claude-profiles/<account>/home (src/main/claude-accounts/profiles/
// claude-profile-paths.ts, claude-profile-homes.ts, v1.4.290). Orca
// brings the user's own .claude.json mcpServers into each on every launch,
// but only adds: a server gone from the user's file stays in the profile's
// (claude-profile-state.ts mergeClaudeProfileState). The file is the one
// Orca and Claude Code read there, the legacy .config.json if it is there
// (claude-folder-trust-file.ts resolveClaudeGlobalConfigFile); a profile
// with neither is set up from the user's file on its next launch, and one
// that is a link Orca leaves alone as the user's (copyState).
func OrcaClaudeConfigs(home string) []string {
	cfg := appdir.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	root := filepath.Join(orcaDataDir(home, cfg), "claude-profiles")
	ids, _ := os.ReadDir(root)
	var out []string
	for _, id := range ids {
		h := filepath.Join(root, id.Name(), "home")
		if fi, err := os.Lstat(h); err != nil || !fi.IsDir() {
			continue
		}
		for _, name := range []string{".config.json", ".claude.json"} {
			p := filepath.Join(h, name)
			if fi, err := os.Lstat(p); err == nil {
				if fi.Mode().IsRegular() {
					out = append(out, p)
				}
				break
			}
		}
	}
	return out
}

// orcaBotFolder is a bot's folder as Orca names it, [a-z0-9-] and its id
// after it for one shared by another computer (src/shared/bots/folders/
// bot-folder-name.ts, src/main/bots/core/bot-home-allocation.ts), and no
// name that couldn't be the end of an agent's id.
var orcaBotFolder = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// OrcaBots are the bots made in Orca, each an agent for the Library alone,
// orca#<folder>, for the skills picked for that bot (#11377). A bot's home
// is <home>/.orca/bots/<folder> on every system, as Orca builds it from
// os.homedir() (src/main/bots/core/profile-state-root.ts, src/main/bots/
// workspaces/bot-home.ts, stablyai/orca 8baae637). Orca writes its bot.json,
// AGENTS.md and CLAUDE.md there, and magpie only ever reads the first, for
// the bot's name. A folder without a bot.json that reads is no bot: a
// group's home, or one Orca is only now writing, which the next look
// finds. They are looked for each time, so a bot made or deleted in Orca
// comes and goes by itself.
func OrcaBots(home string) []*Agent {
	root := filepath.Join(home, ".orca", "bots")
	es, _ := os.ReadDir(root)
	var out []*Agent
	for _, e := range es {
		if !orcaBotFolder.MatchString(e.Name()) || !dirent.IsFolder(root, e) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		b, err := os.ReadFile(filepath.Join(dir, "bot.json"))
		if err != nil {
			continue
		}
		var bot struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(b, &bot) != nil {
			continue
		}
		name := strings.TrimSpace(bot.Name)
		if name == "" {
			continue
		}
		out = append(out, &Agent{
			ID: "orca#" + e.Name(), Name: "Orca · " + name, Icon: "orca",
			Nested: true, Dir: dir,
			detect: func() bool { return isDir(dir) },
		})
	}
	return out
}

func orca(home, cfg string) *Agent {
	dir := orcaDataDir(home, cfg)
	// installed is each engine installed here, in orcaEngines' order
	installed := func() []*Agent {
		var as []*Agent
		for _, id := range orcaEngines {
			if e := orcaEngine(id); e != nil && e.Detected() {
				as = append(as, e)
			}
		}
		return as
	}
	on := func() bool {
		es := installed()
		return len(es) > 0 && !slices.ContainsFunc(es, func(e *Agent) bool { return !e.Wired() })
	}
	leave := func(e *Agent, j orcaJoined) error {
		if !e.Wired() {
			return nil
		}
		if err := e.Disconnect(); err != nil {
			return err
		}
		if !j.Off {
			forget(e.ID + disconnectedKey)
		}
		return nil
	}
	// offTakes is what Set("") takes off magpie: the engines magpie
	// connected along with Orca that are on it, and never one the user
	// connected themselves (eerttreeeert on X: turning Orca off took
	// their own Codex off too)
	offTakes := func() []*Agent {
		var out []*Agent
		for _, j := range orcaJoinedNow() {
			if e := orcaEngine(j.Agent); e != nil && e.Wired() {
				out = append(out, e)
			}
		}
		return out
	}
	var a *Agent
	a = &Agent{
		ID: "orca", Name: "Orca", Icon: "orca", UA: []string{"orca_desktop"},
		Dir: dir, Runs: installed, OffTakes: offTakes,
		// its app, or its data folder where an uninstall cannot be told
		// from it; on Windows its executable is what says it is installed
		// (#9712), never the data folder an uninstall leaves behind
		detect: func() bool {
			return a.HasApp() || isDir(dir) && orcaOS != "windows" && !macAppRemoved("orca")
		},
		Notice: func() string {
			if !on() {
				return ""
			}
			notes := []string{noticeOrca.String()}
			var names []string
			for _, j := range orcaJoinedNow() {
				if e := orcaEngine(j.Agent); e != nil && e.Wired() {
					names = append(names, e.Name)
				}
			}
			if len(names) > 0 {
				notes = append(notes, noticeOrcaJoined.say("agents", strings.Join(names, ", ")))
			}
			return strings.Join(notes, " ")
		},
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if on() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error {
				if v == "" {
					// the engines magpie connected along with Orca go off;
					// with none on, Orca is on through the user's own, which
					// stay theirs: refused, saying so, before anything is
					// written
					if err := follows(a); err != nil {
						return err
					}
					js := orcaJoinedNow()
					forget(orcaJoinedKey)
					for _, j := range js {
						if e := orcaEngine(j.Agent); e != nil {
							if err := leave(e, j); err != nil {
								return err
							}
						}
					}
					return nil
				}
				es := installed()
				if len(es) == 0 {
					return errOrcaNoEngine
				}
				js := orcaJoinedNow()
				var now []orcaJoined
				for _, e := range es {
					if e.Wired() {
						continue
					}
					j := orcaJoined{Agent: e.ID, Off: e.Disconnected()}
					if _, err := e.ConnectHow(); err != nil {
						// what this connect put on goes off again
						for _, j := range now {
							if e := orcaEngine(j.Agent); e != nil {
								leave(e, j)
							}
						}
						return err
					}
					now = append(now, j)
					js = append(slices.DeleteFunc(js, func(o orcaJoined) bool { return o.Agent == j.Agent }), j)
					orcaJoinedSave(js)
				}
				return nil
			},
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: orcaNote}}
			},
		}, orcaCodexAsTUIField},
	}
	return a
}

// orcaCodexAsTUIField is the switch, under Advanced in Orca's Settings,
// that has the gateway send the Codex Orca runs upstream under the Codex
// TUI's name (settings.OrcaCodexAsTUI, gateway orcaAsTUI): Orca's Codex
// names itself orca_desktop in its originator and User-Agent (ALL on
// Discord). It is magpie's own setting, read on each request, so Live,
// and the user's (Own): Disconnect leaves it and a profile doesn't carry
// it. Off by default; `magpie orca codex_as_tui true` sets it too.
var orcaCodexAsTUIField = Field{
	Key: "codex_as_tui", Label: "send Codex requests as Codex TUI", Quiet: true, Live: true, Own: true,
	Setting: &agentplug.Setting{
		Key: "codex_as_tui", Type: "toggle", Default: false, Advanced: true,
		Label: "Send Codex requests as Codex TUI",
		Labels: map[string]string{
			"zh":    "以 Codex TUI 身份发送 Codex 请求",
			"zh-TW": "以 Codex TUI 身分傳送 Codex 請求",
			"ja":    "Codex のリクエストを Codex TUI として送信",
			"de":    "Codex-Anfragen als Codex TUI senden",
			"ko":    "Codex request를 Codex TUI로 보내기",
		},
	},
	Get: func() string {
		if provider.OrcaCodexAsTUI() {
			return "true"
		}
		return ""
	},
	Set: func(v string) error {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "on":
			return provider.SetOrcaCodexAsTUI(true)
		case "false", "off", "":
			return provider.SetOrcaCodexAsTUI(false)
		}
		return fmt.Errorf("send Codex requests as Codex TUI: true or false, not %q", v)
	},
	Options: func(map[string]string) []Option {
		return []Option{{Value: "true", Label: "on"}, {Value: "false", Label: "off"}}
	},
}
