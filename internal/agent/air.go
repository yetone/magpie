package agent

// JetBrains Air, JetBrains' agentic development environment, runs its own
// agents (Claude Agent, Codex, Gemini CLI, Junie) on the accounts signed in
// under Settings | Account | AI Providers: a sign-in or an API key, with no
// base URL of its own to point at magpie (AIR-4541 asks for one). What it
// does take is any agent that speaks the Agent Client Protocol, listed in
// acp.json in its config folder — ~/Library/Application Support/JetBrains/Air
// on macOS, $XDG_CONFIG_HOME/JetBrains/Air on Linux, %APPDATA%\JetBrains\Air
// on Windows — as
//
//	{"agent_servers": {"<name in Air's agent menu>": {"command": …, "args": […], "env": {…}}}}
//
// and the models such an agent reports at session/new are its model menu
// in Air. So magpie adds an agent of its own there, "Magpie": OpenCode's ACP
// server (opencode acp), handed with OPENCODE_CONFIG a config file magpie
// keeps beside acp.json that has magpie's provider, its models, the one
// picked as the model a task starts on, and enabled_providers narrowed to
// magpie, so Air's menu lists magpie's models and routing groups and nothing
// of OpenCode's own. OpenCode merges that file over the user's own config
// and leaves the rest of it (their plugins, agents, MCP servers) as it is,
// but on OpenCode 2 an enabled_providers of the user's without magpie
// shuts magpie out, which the row says (openCodeShutsMagpie).
// Air's own agents, and the accounts they run on, aren't touched.
//
// Checked with OpenCode 2.0.20's opencode acp under a sandbox HOME, as Air
// starts it: session/new's model option lists magpie's models alone, the
// one set here current. Not with Air itself. One gap is OpenCode's: when a
// provider's key is in the environment it is started with (OPENAI_API_KEY,
// DEEPSEEK_API_KEY, … set, not empty), 2.0.20's ACP server lists that
// provider and none of its config's — this file's, the global one or a
// project's alike — so magpie's models don't show; an emptied key, or one
// kept in OpenCode's auth.json, doesn't do it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/jsonc"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// airAgent is the name magpie's agent has in acp.json, and so in Air's
// agent menu.
const airAgent = "Magpie"

// airDir is where Air keeps its settings and acp.json.
func airDir(home, cfg string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "JetBrains", "Air")
	case "windows":
		d := appdir.Getenv("APPDATA")
		if d == "" {
			d = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(d, "JetBrains", "Air")
	}
	return filepath.Join(cfg, "JetBrains", "Air")
}

// airOpenCode is the OpenCode Air is to start: the one on PATH, else the
// one OpenCode's installer puts in ~/.opencode/bin, as a full path, since
// Air, an app, may not have the shell's PATH; "" when there is none.
var airOpenCode = func(home string) string {
	if p, err := proc.LookPath("opencode"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	name := "opencode"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if p := filepath.Join(home, ".opencode", "bin", name); isFile(p) {
		return p
	}
	return acpOpenCode(home, name, runtime.GOOS)
}

// acpOpenCodeIDs are the ACP registry's ids for OpenCode, each unpacked
// into a folder of its own name: opencode, and opencode-v2, listed as
// "OpenCode (legacy ID)" with the same archives (the registry the Air
// plugin of 2026.3 reads, opencode 2.4.4 under both). An IDE that installed
// it under the legacy id has it only there.
var acpOpenCodeIDs = []string{"opencode", "opencode-v2"}

// acpOpenCode is an OpenCode a JetBrains IDE or Zed installed from the ACP
// registry, unpacked into the editor's own folder and on no PATH (#2423:
// IDEA's at ~/Library/Caches/JetBrains/IntelliJIdea2026.2/acp-agents/
// opencode/1.19.0/opencode), under any of its registry ids; the newest
// when there are several, "" when none.
func acpOpenCode(home, name, goos string) string {
	var roots []string
	switch goos {
	case "darwin":
		roots = []string{
			filepath.Join(home, "Library", "Caches", "JetBrains", "*", "acp-agents"),
			filepath.Join(home, "Library", "Application Support", "Zed", "external_agents", "registry"),
		}
	case "windows":
		local := appdir.Getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		roots = []string{
			filepath.Join(local, "JetBrains", "*", "acp-agents"),
			filepath.Join(local, "Zed", "external_agents", "registry"),
		}
	default:
		cache := appdir.Getenv("XDG_CACHE_HOME")
		if cache == "" {
			cache = filepath.Join(home, ".cache")
		}
		data := appdir.Getenv("XDG_DATA_HOME")
		if data == "" {
			data = filepath.Join(home, ".local", "share")
		}
		roots = []string{
			filepath.Join(cache, "JetBrains", "*", "acp-agents"),
			filepath.Join(data, "zed", "external_agents", "registry"),
		}
	}
	var globs []string
	for _, r := range roots {
		for _, id := range acpOpenCodeIDs {
			globs = append(globs, filepath.Join(r, id, "*", name))
		}
	}
	best, at := "", time.Time{}
	for _, g := range globs {
		ps, _ := filepath.Glob(g)
		for _, p := range ps {
			fi, err := os.Stat(p)
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if best == "" || fi.ModTime().After(at) {
				best, at = p, fi.ModTime()
			}
		}
	}
	return best
}

func air(home, cfg string) *Agent {
	dir := airDir(home, cfg)
	return airAt(home, cfg, &Agent{
		ID: "air", Name: "JetBrains Air", Icon: "air", Aliases: []string{"jetbrains-air"},
		// no Bin: air is other tools' name too (Go's live reloader); its
		// requests are its OpenCode's, and counted as OpenCode's
		Dir: dir,
	}, filepath.Join(dir, "acp.json"), noticeAir2)
}

// airIDE is Air in JetBrains IDEs: the Air plugin, bundled with 2026.3
// IDEs and installed from JetBrains Marketplace in 2026.2 (com.intellij.air;
// Settings › AI › Air). It isn't the standalone app's code: its
// AcpConfigurationLoader (intellij.air.backend.acp.runtime in
// air-plugin-262.8665.521) reads the custom ACP agents from
// user.home/.jetbrains/acp.json on every system, the file AI Assistant's
// "Add Custom Agent" writes too, where the app reads acp.json in its own
// config folder. An entry takes command, args, env, use_idea_mcp and
// use_custom_mcp. Its own agents (Claude Agent, Codex, Junie, …) run on
// JetBrains AI, the agent's own login, or an Anthropic, OpenAI, Gemini or
// OpenRouter key under AI › Air › Accounts, none with a base URL. On its
// own login its Codex runs this computer's codex (the terminal's PATH, else
// the @openai/codex it installs) as `codex app-server`, with the user's
// CODEX_HOME or ~/.codex and no model_provider or CODEX_HOME of its own
// (CodexAppServerProcessKt, CodexCliUtils), its model menu Codex's
// model/list and its default config/read's model; its Claude Agent runs
// claude with only Air's hooks in --settings. So both are on magpie while
// Codex and Claude Code are connected here, and the model picked on Air's
// row is the Magpie agent's alone (jumy_18634 on Discord), which the row
// says (airSaid in app.js). magpie adds the same Magpie agent as the
// app's, with its OpenCode config beside acp.json.
func airIDE(home, cfg string) *Agent {
	dir := filepath.Join(home, ".jetbrains")
	path := filepath.Join(dir, "acp.json")
	ocPath := filepath.Join(dir, "magpie-opencode.json")
	return airAt(home, cfg, &Agent{
		ID: "air-ide", Name: "Air (JetBrains IDEs)", Icon: "air",
		Aliases: []string{"air-plugin", "air-in-ides", "jetbrains-acp"},
		Dir:     dir,
		// ~/.jetbrains is there for AI Assistant's agents too: magpie's
		// pick, an acp.json either app made, the Air plugin, or bundled Air
		// with the platform ACP extension enabled says Air can serve ACP
		detect: func() bool {
			if v, _ := edit.GetJSON(path, "agent_servers."+airAgent+".env.OPENCODE_CONFIG"); v == ocPath || isFile(ocPath) || isFile(path) {
				return true
			}
			return jetBrainsAirIDE(home, cfg)
		},
	}, path, noticeAirIDE)
}

// JetBrains 2026.2 has Air as an installable plugin; 2026.3 bundles it in
// the IDE. Both need the platform ACP extension, and a plugin can be turned
// off in disabled_plugins.txt while its folder and the IDE's config remain.
const (
	airIDEPlugin = "air-plugin"
	airIDEACP    = "com.intellij.platform.acp"
	airIDEID     = "com.intellij.air"
)

// jetBrainsAirIDE reports whether a JetBrains IDE on this machine can serve
// Air's ACP agents. A config folder alone is not enough (#8307).
func jetBrainsAirIDE(home, cfg string) bool {
	var configBase, pluginBase string
	switch runtime.GOOS {
	case "darwin":
		configBase = filepath.Join(home, "Library", "Application Support", "JetBrains")
		pluginBase = configBase
	case "windows":
		d := appdir.Getenv("APPDATA")
		if d == "" {
			d = filepath.Join(home, "AppData", "Roaming")
		}
		configBase = filepath.Join(d, "JetBrains")
		pluginBase = configBase
	default:
		configBase = filepath.Join(cfg, "JetBrains")
		d := appdir.Getenv("XDG_DATA_HOME")
		if d == "" {
			d = filepath.Join(home, ".local", "share")
		}
		pluginBase = filepath.Join(d, "JetBrains")
	}
	es, _ := os.ReadDir(configBase)
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		m := jetBrainsVersioned.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		y, _ := strconv.Atoi(m[1])
		n, _ := strconv.Atoi(m[2])
		dir := filepath.Join(configBase, e.Name())
		if jetBrainsPluginOff(dir, airIDEACP) || jetBrainsPluginOff(dir, airIDEID) {
			continue
		}
		if y > 2026 || y == 2026 && n >= 3 {
			return true
		}
		if y == 2026 && n == 2 && isDir(filepath.Join(pluginBase, e.Name(), "plugins", airIDEPlugin)) {
			return true
		}
	}
	return false
}

// jetBrainsPluginOff reports whether id is listed in an IDE's disabled
// plugins. A missing or unreadable list means its default, enabled.
func jetBrainsPluginOff(dir, id string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "disabled_plugins.txt"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == id {
			return true
		}
	}
	return false
}

// jetBrainsVersioned is an IDE's config folder name: the product, then its
// year and release.
var jetBrainsVersioned = lazyre.New(`^[A-Za-z]+(\d{4})\.(\d+)$`)

// airAt is an Air agent on the acp.json at path: a, with its id, name,
// icon and detection, gets the Magpie entry there and its OpenCode config
// beside it; done is the notice once it is there. cfg is the user's config
// folder, where OpenCode's own config is (openCodeDir).
func airAt(home, cfg string, a *Agent, path string, done notice) *Agent {
	dir := filepath.Dir(path)
	// the OpenCode config magpie's agent runs on, magpie's own file
	ocPath := filepath.Join(dir, "magpie-opencode.json")
	entry := "agent_servers." + airAgent
	id := a.ID
	// the IDE's agent reaches WSL projects too (air_wsl.go)
	wsl := id == "air-ide"
	// on the protocol the user set there (opencode_follow.go)
	provider := openCodeKept(ocPath, openCodeFollowed(ocPath, func(api string) any {
		return magpieProviderJSONOn("opencode", id, gateway.URL(), api)
	}))
	// ours: acp.json's Magpie is the agent magpie added, on its file
	ours := func() bool {
		v, _ := edit.GetJSON(path, entry+".env.OPENCODE_CONFIG")
		return v == ocPath
	}
	// model is the one a task starts on, read from magpie's own file: with
	// Magpie gone from acp.json it still reads, for Check to say so and a
	// set again to put the entry back
	model := func() string { v, _ := edit.GetJSON(ocPath, "model"); return v }
	// command is the OpenCode acp.json's Magpie starts
	command := func() string { v, _ := edit.GetJSON(path, entry+".command"); return v }
	a.Path = path
	a.Notice = func() string {
		if !ours() {
			return ""
		}
		if airOpenCode(home) == "" {
			return noticeAir1.String()
		}
		return done.String()
	}
	a.Check = func() string {
		if !usesMagpie(model()) {
			return ""
		}
		if !ours() {
			return "Air's Magpie agent (" + filepath.Base(path) + ") is gone, so Air no longer reaches magpie"
		}
		// an OpenCode that isn't there, with one found now: setting it
		// again (or the next sync) points the entry at that one
		if cmd := command(); airGone(cmd) {
			if bin := airOpenCode(home); bin != "" && bin != cmd {
				return noticeAirOpenCodeMoved.say("command", cmd, "found", bin)
			}
		}
		if s := wiringOff("Air", ocPath, func(k string) (string, bool) { return edit.GetJSON(ocPath, "provider."+magpieID+".options."+k) },
			"baseURL", gatewayV1(), "apiKey", hereKey()); s != "" {
			return s
		}
		if wsl {
			return airWSLCheck(path)
		}
		return ""
	}
	// with no OpenCode found at all, setting it again can't help: the
	// row says to install it, and the next sync after points Air at it
	a.Outside = func() string {
		if !usesMagpie(model()) || !ours() {
			return ""
		}
		cmd := command()
		if airGone(cmd) && airOpenCode(home) == "" {
			return noticeAirNoOpenCode.say("command", cmd)
		}
		// a config of the user's that OpenCode reads before magpie's can
		// shut magpie's provider out; magpie only says so, as it is theirs
		v := ""
		if isFile(cmd) {
			v = installedVersion(cmd)
		}
		n, ok := openCodeVersionParts(v)
		return openCodeShutsMagpie(openCodeShared(cfg), !ok || n[0] >= 2)
	}
	a.ListOnly = true
	a.Sync = func() error {
		var mended error
		if ours() {
			mended = airMend(home, path, entry)
		}
		if wsl && ours() {
			airWSLSync(path, id, model)
		}
		return errors.Join(mended, syncJSONInOrder(ocPath, "provider."+magpieID, provider))
	}
	a.Fields = []Field{{
		Key: "model", Label: "model",
		Get: model,
		Set: func(v string) error {
			if v == "" {
				if err := edit.DelJSON(path, entry); err != nil {
					return err
				}
				if err := edit.Remove(ocPath); err != nil && !os.IsNotExist(err) {
					return err
				}
				if wsl {
					return airWSLDrop(path)
				}
				return nil
			}
			ref, ok := strings.CutPrefix(v, magpieID+"/")
			if !ok || !isMagpie(ref) {
				return fmt.Errorf("Air takes only magpie's models here (its own agents are picked in Air): %s isn't one", v)
			}
			// each key new to the file goes in at its top: last first,
			// so a new file reads $schema, model, …, provider
			if err := edit.SetJSON(ocPath,
				edit.KV{Path: "provider." + magpieID, Value: provider()},
				edit.KV{Path: "enabled_providers", Value: []string{magpieID}},
				// titles and summaries too, as the user's own small
				// model may be a provider left out here
				edit.KV{Path: "small_model", Value: v},
				edit.KV{Path: "model", Value: v},
				edit.KV{Path: "$schema", Value: "https://opencode.ai/config.json"}); err != nil {
				return err
			}
			bin := airOpenCode(home)
			if bin == "" {
				bin = "opencode"
			}
			if err := edit.SetJSON(path, edit.KV{Path: entry, Value: map[string]any{
				"command": bin, "args": []string{"acp"},
				"env": map[string]string{"OPENCODE_CONFIG": ocPath},
			}}); err != nil {
				return err
			}
			if wsl {
				airWSLPut(path, id, v)
			}
			return nil
		},
		Options: func(map[string]string) []Option { return viaMagpie(id, magpieID+"/") },
	}}
	return atomic(a, path, ocPath)
}

// airGone says whether cmd, the command of Air's Magpie agent, is an
// OpenCode that isn't on this computer: the bare name magpie writes when it
// found none (the IDE, started from the Dock or Start, has no shell PATH to
// look it up on), or a path an update or the IDE's removal of its registry
// agent took away. A command of another name is the user's, never judged.
// A path whose stat fails for any other reason than not being there (a
// folder it can't read, a drive not answering) is unknown, so not gone:
// the user's command is never written over on a failed read.
func airGone(cmd string) bool {
	base := strings.ToLower(filepath.Base(cmd))
	if ext := filepath.Ext(base); ext == ".exe" || ext == ".cmd" {
		base = strings.TrimSuffix(base, ext)
	}
	if base != "opencode" {
		return false
	}
	if !filepath.IsAbs(cmd) {
		return true
	}
	st, err := os.Stat(cmd)
	return errors.Is(err, fs.ErrNotExist) || err == nil && st.IsDir()
}

// airMend points the Magpie entry in the acp.json at path at the OpenCode
// found now when its command is gone (airGone): one installed after the
// model was picked, or moved since. Only the command is written.
func airMend(home, path, entry string) error {
	cmd, _ := edit.GetJSON(path, entry+".command")
	if !airGone(cmd) {
		return nil
	}
	if bin := airOpenCode(home); bin != "" && bin != cmd {
		return edit.SetJSON(path, edit.KV{Path: entry + ".command", Value: bin})
	}
	return nil
}

// openCodeSystemDir is the folder OpenCode 2 reads a config for every
// user of this computer from (ConfigDiscovery.systemDirectory); a var so
// tests can move it.
var openCodeSystemDir = func() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/opencode"
	case "windows":
		if d := appdir.Getenv("ProgramData"); d != "" {
			return filepath.Join(d, "opencode")
		}
		return `C:\ProgramData\opencode`
	}
	return "/etc/opencode"
}

// openCodeShared are the OpenCode configs every project reads before the
// one OPENCODE_CONFIG names: the system folder's, then the user's
// (openCodeDir), each opencode.json, then opencode.jsonc.
func openCodeShared(cfg string) []string {
	var out []string
	for _, dir := range []string{openCodeSystemDir(), openCodeDir(cfg)} {
		out = append(out, filepath.Join(dir, "opencode.json"), filepath.Join(dir, "opencode.jsonc"))
	}
	return out
}

// openCodeShutsMagpie says which of files, OpenCode configs read before
// magpie's own, keeps magpie's provider from Air's agent, "" when none
// does. OpenCode 2 makes an enabled_providers a policy that denies every
// provider but those listed, and the policy of the file loaded first
// wins, so one in the user's own config without magpie leaves Air's agent
// no model: session/new fails "No models are available" (OpenCode
// 2.4.4's normalizePolicies; run against 2.4.4 in a sandbox, while 1.19.6
// lets the list in magpie's file stand). So that is asked only when two
// (the OpenCode is 2.x, or its version isn't known). A disabled_providers
// naming magpie shuts it out on either. A file that can't be read or
// parsed is said too, never taken as one that lets magpie in; one that
// isn't there lets it in. Nothing is written: the file is the user's.
func openCodeShutsMagpie(files []string, two bool) string {
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return noticeAirOpenCodeUnread.say("file", p)
		}
		raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var c struct {
			Enabled  *[]string `json:"enabled_providers"`
			Disabled []string  `json:"disabled_providers"`
		}
		if !edit.ValidJSONC(raw) || json.Unmarshal(jsonc.ToJSON(raw), &c) != nil {
			return noticeAirOpenCodeUnread.say("file", p)
		}
		if slices.Contains(c.Disabled, magpieID) {
			return noticeAirProviderDisabled.say("file", p)
		}
		if two && c.Enabled != nil && !slices.Contains(*c.Enabled, magpieID) {
			return noticeAirProvidersOnly.say("file", p)
		}
	}
	return ""
}

// what air says after a change (notice.go)
var (
	noticeAir1 = newNotice("Air runs magpie's models through OpenCode's ACP server, and OpenCode isn't installed here: install OpenCode (npm i -g --allow-scripts=@opencode/cli @opencode/cli), then pick Magpie in a new Air task.")
	noticeAir2 = newNotice("In Air, start a new task and pick Magpie in its agent menu: magpie's models and routing groups are in its model menu.")
	// on the row, while Air's Magpie agent can't start
	noticeAirOpenCodeMoved    = newNotice("Air's Magpie agent starts {command}, which isn't on this computer; OpenCode is at {found}.")
	noticeAirNoOpenCode       = newNotice("Air's Magpie agent starts {command}, and OpenCode isn't installed here, so Air lists no models: install OpenCode (npm i -g --allow-scripts=@opencode/cli @opencode/cli), and magpie points Air at it when it next starts.")
	noticeAirProvidersOnly    = newNotice("OpenCode's {file} turns on only the providers its enabled_providers lists, and magpie isn't one, so Air lists no models: add \"magpie\" to enabled_providers there.")
	noticeAirProviderDisabled = newNotice("OpenCode's {file} turns magpie off (disabled_providers), so Air lists no models: take \"magpie\" out of disabled_providers there.")
	noticeAirOpenCodeUnread   = newNotice("magpie couldn't read OpenCode's {file}, whose enabled_providers can keep Air from listing magpie's models: if it has enabled_providers, add \"magpie\" to it.")
	noticeAirIDE              = newNotice("In your JetBrains IDE (2026.3, or 2026.2 with the Air plugin), pick Magpie in Air's agent menu — restart the IDE if it isn't listed yet: magpie's models and routing groups are in its model menu.")
)
