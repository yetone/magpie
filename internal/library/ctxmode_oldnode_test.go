//go:build !windows

package library

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// ctxNodeHome is ctxHome with real lookups of Node.js: nvm with a Node for
// each of versions, the first being the terminal's, and each agent's
// command writing context-mode's files as 2.2.24 has them.
func ctxNodeHome(t *testing.T, versions ...string) (h string, ran *[]string) {
	t.Helper()
	node := ctxNode
	var fake func(string, []string) (string, error)
	h, ran = ctxHome(t, "", func(name string, args []string) (string, error) {
		out, err := fake(name, args)
		if err == nil && len(args) > 2 && (strings.HasSuffix(args[1], "install") || args[1] == "add" || strings.HasSuffix(args[1], "update")) {
			for _, k := range ctxPlaces {
				if strings.HasPrefix(name, k.cmd) {
					k.put(t, h)
				}
			}
		}
		return out, err
	})
	fake = ctxAgentsDo(t, h)
	ctxNode = node // ctxHome puts it back too
	for _, k := range []string{"NVM_DIR", "FNM_DIR", "MISE_DATA_DIR", "XDG_DATA_HOME", "ASDF_DATA_DIR", "VOLTA_HOME", "NODENV_ROOT", "NODEBREW_ROOT", "N_PREFIX"} {
		t.Setenv(k, "")
	}
	for _, v := range versions {
		ctxPutNode(t, h, v)
	}
	ctxTerminal(t, h, versions[0])
	return h, ran
}

const ctxNodeWait = time.Minute // for a run that takes milliseconds

func ctxNodeOf(h, version string) string {
	return filepath.Join(h, ".nvm", "versions", "node", "v"+version, "bin", "node")
}

func ctxPutNode(t *testing.T, h, version string) {
	t.Helper()
	testenv.Program(t, ctxNodeOf(h, version), "#!/bin/sh\necho v"+version+"\n")
}

// ctxTerminal makes version the terminal's Node.js from now on.
func ctxTerminal(t *testing.T, h, version string) {
	t.Helper()
	testenv.LoginShell(t, t.TempDir(), []string{filepath.Dir(ctxNodeOf(h, version)), filepath.Join(h, "bin")}, nil)
}

// ctxPlace is where an agent keeps context-mode, the two files there that
// name its Node.js, and the hook's command as context-mode ships it.
type ctxPlace struct{ id, cmd, dir, server, hooks, hook string }

var ctxPlaces = []ctxPlace{
	{"claude", "claude", ".claude/plugins/cache/context-mode/context-mode/2.2.7", ".claude-plugin/plugin.json", "hooks/claude-code.json", `node "${CLAUDE_PLUGIN_ROOT}/hook.mjs" --agent claude-code`},
	{"codex", "codex", ".codex/plugins/cache/context-mode/context-mode/2.2.12", ".codex-plugin/mcp.json", ".codex-plugin/hooks.json", `node "${PLUGIN_ROOT}/hook.mjs" --agent codex`},
	{"zcode", "zcode", ".zcode/cli/plugins/cache/context-mode/context-mode/2.2.24", ".zcode-plugin/plugin.json", ".zcode-plugin/hooks.json", `node "${CLAUDE_PLUGIN_ROOT}/hook.mjs" --agent zcode`},
	{"gemini", "gemini", ".gemini/extensions/context-mode", "gemini-extension.json", "hooks/hooks.json", `node "${extensionPath}${/}plugins/claude-code/hook.mjs" --agent gemini`},
	{"qwen", "qwen", ".qwen/extensions/context-mode", "qwen-extension.json", "hooks/qwen.json", `node "${CLAUDE_PLUGIN_ROOT}/plugins/claude-code/hook.mjs" --agent qwen`},
}

func (p ctxPlace) file(h, f string) string {
	return filepath.Join(h, filepath.FromSlash(p.dir), filepath.FromSlash(f))
}

// said are the two files as context-mode ships them, but running node.
func (p ctxPlace) said(node string) (server, hooks string) {
	hook, _ := json.Marshal(node + strings.TrimPrefix(p.hook, "node"))
	cmd := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(hook))
	server = "{\n  \"mcpServers\": {\n    \"context-mode\": {\n      \"args\": [\n        \"./server.mjs\"\n      ],\n      \"command\": \"" + node + "\"\n    }\n  },\n  \"name\": \"context-mode\",\n  \"version\": \"2.2.24\"\n}\n"
	entry := "{\n            \"command\": " + cmd + ",\n            \"timeout\": 5,\n            \"type\": \"command\"\n          }"
	hooks = "{\n  \"hooks\": {\n    \"PostToolUse\": [{ \"hooks\": [" + entry + "], \"matcher\": \"^(Bash|mcp__.*)$\" }],\n    \"PreToolUse\": [{ \"hooks\": [" + entry + "] }]\n  }\n}\n"
	return server, hooks
}

func (p ctxPlace) put(t *testing.T, h string) {
	t.Helper()
	server, hooks := p.said("node")
	write(t, p.file(h, p.server), server)
	write(t, p.file(h, p.hooks), hooks)
	if p.id == "zcode" {
		b, _ := json.Marshal(map[string]any{"plugins": []any{map[string]string{"id": "context-mode@context-mode", "installPath": filepath.Join(h, filepath.FromSlash(p.dir))}}})
		write(t, filepath.Join(h, ".zcode", "cli", "plugins", "installed_plugins.json"), string(b))
	}
}

// runs checks that p's files are context-mode's own but for the Node.js.
func (p ctxPlace) runs(t *testing.T, h, node string) {
	t.Helper()
	server, hooks := p.said(node)
	for f, want := range map[string]string{p.server: server, p.hooks: hooks} {
		b, err := os.ReadFile(p.file(h, f))
		if err != nil {
			t.Error(p.id, err)
		}
		got, want := strings.Split(string(b), "\n"), strings.Split(want, "\n")
		for i := 0; i < len(got) || i < len(want); i++ {
			if g, w := append(got, make([]string, len(want))...)[i], append(want, make([]string, len(got))...)[i]; g != w {
				t.Errorf("%s's %s, line %d:\n%s\nwant\n%s", p.id, f, i+1, g, w)
				break
			}
		}
	}
}

// The report (999gml269557 on X): several Node.js installed, the
// terminal's older than context-mode runs on, one that is new enough
// beside it. magpie said Node.js was too old. It is switched on, and every
// agent that starts it as `node` is pointed at the new enough one.
func TestCtxModeTakesTheNodeThatWillDo(t *testing.T) {
	h, _ := ctxNodeHome(t, "22.22.0", "24.15.0", "20.1.0")
	if v := ReadCtxMode(); !v.NodeOK || v.Node != "24.15.0" {
		t.Fatalf("Node.js %q, ok %v; want 24.15.0, which is here", v.Node, v.NodeOK)
	}
	for _, p := range ctxPlaces {
		if _, err := SetCtxMode(p.id, true); err != nil {
			t.Errorf("%s: %v", p.id, err)
			continue
		}
		p.runs(t, h, ctxNodeOf(h, "24.15.0"))
	}
	// an update writes the files anew
	for _, p := range ctxPlaces[3:] {
		if _, err := UpdateCtxMode(p.id); err != nil {
			t.Errorf("%s: %v", p.id, err)
		}
		p.runs(t, h, ctxNodeOf(h, "24.15.0"))
	}
}

// The terminal's own is new enough: nothing of the agents' is changed, and
// it is the one named, a newer one beside it or not.
func TestCtxModeLeavesTheTerminalsNode(t *testing.T) {
	h, _ := ctxNodeHome(t, "24.15.0", "26.0.0", "22.22.0")
	if v := ReadCtxMode(); !v.NodeOK || v.Node != "24.15.0" && v.Node != "26.0.0" {
		t.Fatalf("Node.js %q, ok %v", v.Node, v.NodeOK)
	}
	for _, p := range ctxPlaces {
		v, err := SetCtxMode(p.id, true)
		if err != nil {
			t.Errorf("%s: %v", p.id, err)
			continue
		}
		p.runs(t, h, "node")
		if v.Node != "24.15.0" {
			t.Errorf("%s: runs on %q, want the terminal's 24.15.0", p.id, v.Node)
		}
	}
}

// None here will do: the page and the refusal say which there are, and
// where.
func TestCtxModeNamesTheNodesFound(t *testing.T) {
	h, ran := ctxNodeHome(t, "20.1.0", "22.22.0")
	v := ReadCtxMode()
	b, _ := json.Marshal(v)
	_, err := SetCtxMode("claude", true)
	if v.NodeOK || err == nil {
		t.Fatalf("ok %v, err %v with no Node.js new enough", v.NodeOK, err)
	}
	for _, n := range []string{"20.1.0", "22.22.0"} {
		if !strings.Contains(string(b), ctxNodeOf(h, n)) || !strings.Contains(err.Error(), "v"+n+" ("+ctxNodeOf(h, n)+")") {
			t.Errorf("%s isn't named with where it is:\n%s\n%v", n, b, err)
		}
	}
	if len(*ran) > 0 {
		t.Errorf("ran %v", *ran)
	}
}

// An agent's install command runs context-mode's scripts with node, so it
// gets the one that will do first on its PATH, an old one beside the
// command itself (Homebrew's codex and node) or not.
func TestCtxModeInstallsOnTheNodeThatWillDo(t *testing.T) {
	run := ctxRun
	h, _ := ctxNodeHome(t, "22.22.0", "24.15.0")
	testenv.Program(t, filepath.Join(h, "bin", "node"), "#!/bin/sh\necho v18.0.0\n")
	bin := filepath.Join(h, "bin", "asks")
	testenv.Program(t, bin, "#!/bin/sh\nnode --version\n")
	if out, err := run(bin, nil); err != nil || out != "v24.15.0" {
		t.Errorf("the install runs on %q, err %v; want v24.15.0", out, err)
	}
	if out, err := biliRunEnv(bin, nil, ctxNodeWait, nil); err != nil || out != "v24.15.0" {
		t.Errorf("bili runs on %q, err %v; want v24.15.0", out, err)
	}
}

// bili runs on Node.js 20: the one it finds stays when it is that.
func TestBiliKeepsANodeThatWillDo(t *testing.T) {
	h, _ := ctxNodeHome(t, "18.0.0", "24.15.0")
	testenv.Program(t, filepath.Join(h, "bin", "node"), "#!/bin/sh\necho v20.0.0\n")
	bin := filepath.Join(h, "bin", "asks")
	testenv.Program(t, bin, "#!/bin/sh\nnode --version\n")
	if out, err := biliRunEnv(bin, nil, ctxNodeWait, nil); err != nil || out != "v20.0.0" {
		t.Errorf("bili runs on %q, err %v; want v20.0.0", out, err)
	}
}

// A distro's bili gets one that will do too, where a version manager there
// keeps it beside an old default; the script is the distro's sh's.
func TestBiliWSLTakesTheNodeThatWillDo(t *testing.T) {
	for _, c := range []struct {
		name string
		has  []string // the terminal's first
		want string
	}{
		{"a new enough one beside the default", []string{"18.20.0", "22.9.0", "22.22.0", "8.1.0"}, "v22.22.0"},
		{"the default will do", []string{"20.1.0", "22.22.0"}, "v20.1.0"},
		{"none will", []string{"18.20.0", "16.0.0"}, "v18.20.0"},
		{"none on PATH", []string{"", "22.22.0"}, "v22.22.0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := t.TempDir()
			path := "/usr/bin:/bin"
			for _, v := range c.has {
				if v != "" {
					ctxPutNode(t, h, v)
				}
			}
			if v := c.has[0]; v != "" {
				path = filepath.Dir(ctxNodeOf(h, v)) + ":" + path
			}
			bin := filepath.Join(h, "asks")
			testenv.Program(t, bin, "#!/bin/sh\n"+biliWSLPath+"node --version\n")
			cmd := exec.Command(bin)
			cmd.Env = []string{"HOME=" + h, "PATH=" + path}
			out, err := cmd.Output()
			if got := strings.TrimSpace(string(out)); got != c.want {
				t.Errorf("the distro's node is %q, err %v; want %s", got, err, c.want)
			}
		})
	}
}
