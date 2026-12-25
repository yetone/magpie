package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/testenv"
)

// ctxHome is a machine with Claude Code, Codex, Gemini CLI, Qwen Code,
// ZCode, OpenCode and Copilot CLI, a node of version node, and each
// agent's command faked by fake: what it runs is recorded in *ran, as
// "<command> <args>", but for ZCode's list, which reads its state.
func ctxHome(t *testing.T, node string, fake func(name string, args []string) (string, error)) (h string, ran *[]string) {
	t.Helper()
	h = sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	for _, d := range []string{".claude", ".codex", ".gemini", ".qwen", ".zcode", ".config/opencode", ".copilot"} {
		if err := os.MkdirAll(filepath.Join(h, filepath.FromSlash(d)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"qwen", "zcode"} {
		testenv.Program(t, filepath.Join(h, "bin", name), "#!/bin/sh\n")
		write(t, filepath.Join(h, "bin", name+".exe"), "")
	}
	write(t, filepath.Join(h, ".copilot", "settings.json"), "{}\n")
	zcodeAppHere(t, h)
	testenv.LoginShell(t, h, []string{filepath.Join(h, "bin")}, nil)
	n := ctxNode
	ctxNode = func() (string, string) { return filepath.Join(h, "bin", "node"), node }
	r := ctxRun
	ran = &[]string{}
	ctxRun = func(bin string, env []string, args ...string) (string, error) {
		name := strings.TrimSuffix(filepath.Base(bin), ".exe")
		// ZCode's list is how its state is read: only what changes counts
		if c := name + " " + strings.Join(args, " "); c != "zcode plugins list --json" {
			*ran = append(*ran, c)
		}
		return fake(name, args)
	}
	y, ov, ps := ctxRunYes, ctxOpenCodeVersion, ctxPause
	ctxRunYes = func(bin string, env []string, args ...string) (string, error) {
		name := strings.TrimSuffix(filepath.Base(bin), ".exe")
		*ran = append(*ran, name+" "+strings.Join(args, " ")+" <<y")
		return fake(name, args)
	}
	ctxOpenCodeVersion = func(*agent.Agent) string { return "2.4.5" }
	ctxPause = func(time.Duration) {}
	t.Cleanup(func() { ctxNode, ctxRun, ctxRunYes, ctxOpenCodeVersion, ctxPause = n, r, y, ov, ps })
	return h, ran
}

// ctxAgentsDo fakes each agent's own commands as they leave its files
// (the formats ctxmode.go reads), on h.
func ctxAgentsDo(t *testing.T, h string) func(name string, args []string) (string, error) {
	zcodeOn := false
	return func(name string, args []string) (string, error) {
		cmd := strings.Join(args, " ")
		switch name + " " + cmd {
		case "claude plugin marketplace add mksglu/context-mode":
			write(t, filepath.Join(h, ".claude", "plugins", "known_marketplaces.json"), `{"context-mode":{"source":{"source":"github","repo":"mksglu/context-mode"}}}`)
		case "claude plugin install context-mode@context-mode":
			write(t, filepath.Join(h, ".claude", "plugins", "installed_plugins.json"), `{"version":2,"plugins":{"context-mode@context-mode":[{"scope":"user","version":"2.2.7"}]}}`)
		case "claude plugin marketplace update context-mode":
			write(t, filepath.Join(h, ".claude", "plugins", "marketplaces", "context-mode", "new"), "")
		case "claude plugin update context-mode@context-mode":
			// as Claude Code does: the installed version against the
			// marketplace's copy, an old one saying it is the latest
			if _, err := os.Stat(filepath.Join(h, ".claude", "plugins", "marketplaces", "context-mode", "new")); err != nil {
				return "context-mode is already at the latest version (2.2.7).", nil
			}
			write(t, filepath.Join(h, ".claude", "plugins", "installed_plugins.json"), `{"version":2,"plugins":{"context-mode@context-mode":[{"scope":"project","version":"2.2.1"},{"scope":"user","version":"2.2.17"}]}}`)
		case "claude plugin uninstall context-mode@context-mode":
			write(t, filepath.Join(h, ".claude", "plugins", "installed_plugins.json"), `{"version":2,"plugins":{}}`)
		case "codex plugin marketplace add mksglu/context-mode":
			write(t, filepath.Join(h, ".codex", "config.toml"), "model = \"magpie/gpt\"\n\n[marketplaces.context-mode]\nsource = \"mksglu/context-mode\"\n")
		case "codex plugin add context-mode@context-mode":
			b, _ := os.ReadFile(filepath.Join(h, ".codex", "config.toml"))
			write(t, filepath.Join(h, ".codex", "config.toml"), string(b)+"\n[plugins.\"context-mode@context-mode\"]\nenabled = true\n")
			write(t, filepath.Join(h, ".codex", "plugins", "cache", "context-mode", "context-mode", "2.2.12", ".codex-plugin", "hooks.json"), "{}")
		case "codex plugin marketplace upgrade context-mode":
			write(t, filepath.Join(h, ".codex", "plugins", "cache", "context-mode", "context-mode", "2.2.17", ".codex-plugin", "hooks.json"), "{}")
		case "codex plugin remove context-mode@context-mode":
			b, _ := os.ReadFile(filepath.Join(h, ".codex", "config.toml"))
			s, _, _ := strings.Cut(string(b), "\n[plugins.")
			write(t, filepath.Join(h, ".codex", "config.toml"), s)
		case "gemini extensions install https://github.com/mksglu/context-mode --consent":
			write(t, filepath.Join(h, ".gemini", "extensions", "context-mode", "gemini-extension.json"), `{"name":"context-mode","version":"2.2.12"}`)
		case "qwen extensions install https://github.com/mksglu/context-mode:context-mode --consent":
			write(t, filepath.Join(h, ".qwen", "extensions", "context-mode", "qwen-extension.json"), `{"name":"context-mode","version":"2.2.12"}`)
		case "gemini extensions update context-mode":
			write(t, filepath.Join(h, ".gemini", "extensions", "context-mode", "gemini-extension.json"), `{"name":"context-mode","version":"2.2.17"}`)
		case "qwen extensions update context-mode":
			write(t, filepath.Join(h, ".qwen", "extensions", "context-mode", "qwen-extension.json"), `{"name":"context-mode","version":"2.2.17"}`)
		case "zcode plugins update context-mode@context-mode":
		case "opencode plugin update context-mode":
			write(t, filepath.Join(h, ".cache", "opencode", "npm", "context-mode@latest", "1700000005000", "node_modules", "context-mode", "package.json"), `{"name":"context-mode","version":"2.2.17"}`)
		case "gemini extensions uninstall context-mode":
			os.RemoveAll(filepath.Join(h, ".gemini", "extensions", "context-mode"))
		case "qwen extensions uninstall context-mode":
			os.RemoveAll(filepath.Join(h, ".qwen", "extensions", "context-mode"))
		case "zcode plugins list --json":
			return fmt.Sprintf(`[{"id":"other@x","enabled":true},{"id":"context-mode@context-mode","enabled":%v}]`, zcodeOn), nil
		case "zcode plugins marketplace add mksglu/context-mode":
		case "zcode plugins install context-mode@context-mode":
			zcodeOn = true
		case "zcode plugins uninstall context-mode@context-mode":
			zcodeOn = false
		case "opencode plugin add context-mode":
			write(t, filepath.Join(h, ".config", "opencode", "opencode.json"), `{"plugins":["other-plugin","context-mode"]}`)
			write(t, filepath.Join(h, ".cache", "opencode", "npm", "context-mode@latest", "1700000000000", "node_modules", "context-mode", "package.json"), `{"name":"context-mode","version":"2.2.12"}`)
		case "opencode plugin remove context-mode":
			write(t, filepath.Join(h, ".config", "opencode", "opencode.json"), `{"plugins":["other-plugin"]}`)
		default:
			return "", fmt.Errorf("%s %s: not faked", name, cmd)
		}
		return "", nil
	}
}

func ctxAgentOf(v *CtxModeView, id string) (CtxModeAgent, bool) {
	i := slices.IndexFunc(v.Agents, func(a CtxModeAgent) bool { return a.ID == id })
	if i < 0 {
		return CtxModeAgent{}, false
	}
	return v.Agents[i], true
}

// Each agent gets context-mode with its own install command and loses it
// with its own uninstall, one agent at a time: context-mode's `setup
// --remove`, which puts back every agent's files at once, is never run,
// and Copilot CLI, which has only that route, isn't offered.
func TestCtxModeSwitchesEachAgentWithItsOwnCommand(t *testing.T) {
	var h string
	var do func(string, []string) (string, error)
	h, ran := ctxHome(t, "24.15.0", func(name string, args []string) (string, error) { return do(name, args) })
	do = ctxAgentsDo(t, h)

	v := ReadCtxMode()
	if !v.NodeOK || v.Node != "24.15.0" {
		t.Errorf("node 24.15.0 read as %q ok=%v", v.Node, v.NodeOK)
	}
	var ids []string
	for _, a := range v.Agents {
		ids = append(ids, a.ID)
		if a.On || a.Err != "" {
			t.Errorf("%s before any switch: on=%v err=%q", a.ID, a.On, a.Err)
		}
	}
	for _, id := range []string{"claude", "codex", "gemini", "qwen", "zcode", "opencode"} {
		if !slices.Contains(ids, id) {
			t.Errorf("%s isn't offered: %v", id, ids)
		}
	}
	if slices.Contains(ids, "copilot") {
		t.Errorf("Copilot CLI is offered, but context-mode has no way to take it from Copilot CLI alone: %v", ids)
	}

	want := map[string][]string{
		"claude":   {"claude plugin marketplace add mksglu/context-mode", "claude plugin install context-mode@context-mode"},
		"codex":    {"codex plugin marketplace add mksglu/context-mode", "codex plugin add context-mode@context-mode"},
		"gemini":   {"gemini extensions install https://github.com/mksglu/context-mode --consent"},
		"qwen":     {"qwen extensions install https://github.com/mksglu/context-mode:context-mode --consent"},
		"zcode":    {"zcode plugins marketplace add mksglu/context-mode", "zcode plugins install context-mode@context-mode"},
		"opencode": {"opencode plugin add context-mode"},
	}
	off := map[string][]string{
		"claude":   {"claude plugin uninstall context-mode@context-mode"},
		"codex":    {"codex plugin remove context-mode@context-mode"},
		"gemini":   {"gemini extensions uninstall context-mode"},
		"qwen":     {"qwen extensions uninstall context-mode"},
		"zcode":    {"zcode plugins uninstall context-mode@context-mode"},
		"opencode": {"opencode plugin remove context-mode"},
	}
	for _, id := range []string{"claude", "codex", "gemini", "qwen", "zcode", "opencode"} {
		*ran = nil
		v, err := SetCtxMode(id, true)
		if err != nil {
			t.Fatalf("on for %s: %v", id, err)
		}
		if got := *ran; !slices.Equal(got, want[id]) {
			t.Errorf("on for %s ran %q, want %q", id, got, want[id])
		}
		for _, a := range v.Agents {
			if a.On != (a.ID == id) {
				t.Errorf("after on for %s, %s on=%v", id, a.ID, a.On)
			}
		}
		if !slices.Equal(v.Restart, []string{id}) {
			t.Errorf("on for %s: restart %v", id, v.Restart)
		}
		*ran = nil
		if v, err = SetCtxMode(id, false); err != nil {
			t.Fatalf("off for %s: %v", id, err)
		}
		if got := *ran; !slices.Equal(got, off[id]) {
			t.Errorf("off for %s ran %q, want %q", id, got, off[id])
		}
		if a, _ := ctxAgentOf(v, id); a.On {
			t.Errorf("%s still on after off", id)
		}
	}
	// Codex's own lines, magpie's wiring among them, stay as Codex left them
	if b, _ := os.ReadFile(filepath.Join(h, ".codex", "config.toml")); !strings.Contains(string(b), `model = "magpie/gpt"`) {
		t.Errorf("codex's config.toml lost its model: %s", b)
	}
}

// context-mode's server refuses a node older than 24.15.0, so nothing is
// switched on with one; switching off still works.
func TestCtxModeNeedsNode2415(t *testing.T) {
	for _, node := range []string{"22.22.0", "24.14.9", ""} {
		t.Run("node "+node, func(t *testing.T) {
			var h string
			var do func(string, []string) (string, error)
			h, ran := ctxHome(t, node, func(name string, args []string) (string, error) { return do(name, args) })
			do = ctxAgentsDo(t, h)
			if v := ReadCtxMode(); v.NodeOK {
				t.Errorf("node %q read as new enough", node)
			}
			if _, err := SetCtxMode("claude", true); err == nil || !strings.Contains(err.Error(), "24.15.0") {
				t.Errorf("on with node %q: err %v, want one naming 24.15.0", node, err)
			}
			if len(*ran) != 0 {
				t.Errorf("on with node %q ran %q", node, *ran)
			}
			// installed while node was new enough: off still goes
			write(t, filepath.Join(h, ".claude", "plugins", "installed_plugins.json"), `{"plugins":{"context-mode@context-mode":[{"scope":"user"}]}}`)
			if _, err := SetCtxMode("claude", false); err != nil {
				t.Errorf("off with node %q: %v", node, err)
			}
		})
	}
}

// Claude Code with the marketplace already there, and the plugin turned
// off in its settings.json: on is Claude Code's own enable, nothing added.
func TestCtxModeClaudeTurnedOffIsEnabled(t *testing.T) {
	var h string
	h, ran := ctxHome(t, "25.1.0", func(name string, args []string) (string, error) {
		if strings.Join(args, " ") == "plugin enable context-mode@context-mode" {
			write(t, filepath.Join(h, ".claude", "settings.json"), `{"enabledPlugins":{"context-mode@context-mode":true}}`)
			return "", nil
		}
		return "", fmt.Errorf("not faked")
	})
	write(t, filepath.Join(h, ".claude", "plugins", "known_marketplaces.json"), `{"context-mode":{}}`)
	write(t, filepath.Join(h, ".claude", "plugins", "installed_plugins.json"), `{"plugins":{"context-mode@context-mode":[{"scope":"user"}]}}`)
	write(t, filepath.Join(h, ".claude", "settings.json"), `{"enabledPlugins":{"context-mode@context-mode":false}}`)
	if a, _ := ctxAgentOf(ReadCtxMode(), "claude"); a.On {
		t.Errorf("a plugin settings.json turns off read as on")
	}
	if _, err := SetCtxMode("claude", true); err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude plugin enable context-mode@context-mode"}; !slices.Equal(*ran, want) {
		t.Errorf("ran %q, want %q", *ran, want)
	}
}

// OpenCode 1.19 has no `plugin remove`: off takes the entry `plugin
// context-mode --global` added out of opencode.json's plugin list, and
// leaves the user's other plugins and keys.
func TestCtxModeOpenCode119(t *testing.T) {
	var h string
	cfg := func() string { return filepath.Join(h, ".config", "opencode", "opencode.json") }
	h, ran := ctxHome(t, "24.15.0", func(name string, args []string) (string, error) {
		switch strings.Join(args, " ") {
		case "plugin add context-mode", "plugin remove context-mode":
			return "Error: Unknown subcommand", fmt.Errorf("exit 1")
		case "plugin context-mode --global":
			write(t, cfg(), `{"model":"magpie/x","plugin":["mine","context-mode"]}`)
			return "", nil
		}
		return "", fmt.Errorf("not faked")
	})
	write(t, cfg(), `{"model":"magpie/x","plugin":["mine"]}`)
	if _, err := SetCtxMode("opencode", true); err != nil {
		t.Fatal(err)
	}
	if want := []string{"opencode plugin add context-mode", "opencode plugin context-mode --global"}; !slices.Equal(*ran, want) {
		t.Errorf("on ran %q, want %q", *ran, want)
	}
	if _, err := SetCtxMode("opencode", false); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	b, _ := os.ReadFile(cfg())
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(doc["plugin"]) != "[mine]" || doc["model"] != "magpie/x" {
		t.Errorf("opencode.json after off: %s", b)
	}
}

// A config.toml that starts with a UTF-8 BOM, as Windows editors save it
// (#8795), is read: context-mode on in it reads as on, not as an error.
func TestCtxModeCodexConfigWithBOM(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "config.toml"), "\xef\xbb\xbfmodel = \"magpie/gpt\"\n\n[plugins.\"context-mode@context-mode\"]\nenabled = true\n")
	on, err := ctxCodexOn(&agent.Agent{ID: "codex", Dir: dir})
	if err != nil || !on {
		t.Errorf("ctxCodexOn = %v, %v; want true, nil", on, err)
	}
}
