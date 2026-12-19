package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// Each agent with context-mode on updates it with its own documented
// command (KwenSiu on X: Codex's 2.2.12 hook timed out on Windows, fixed
// in a later context-mode): Claude Code's marketplace first, or its update
// says the old copy is the latest; Gemini's and Qwen's update answered
// yes, or Gemini waits for an answer and Qwen leaves the old version. The
// version each now has is read back from the agent's own files.
func TestCtxModeUpdatesEachAgentWithItsOwnCommand(t *testing.T) {
	var h string
	var do func(string, []string) (string, error)
	h, ran := ctxHome(t, "24.15.0", func(name string, args []string) (string, error) { return do(name, args) })
	do = ctxAgentsDo(t, h)

	want := map[string][]string{
		"claude":   {"claude plugin marketplace update context-mode", "claude plugin update context-mode@context-mode"},
		"codex":    {"codex plugin marketplace upgrade context-mode"},
		"gemini":   {"gemini extensions update context-mode <<y"},
		"qwen":     {"qwen extensions update context-mode <<y"},
		"zcode":    {"zcode plugins update context-mode@context-mode"},
		"opencode": {"opencode plugin update context-mode"},
	}
	before := map[string]string{"claude": "2.2.7", "codex": "2.2.12", "gemini": "2.2.12", "qwen": "2.2.12", "opencode": "2.2.12"}
	for _, id := range []string{"claude", "codex", "gemini", "qwen", "zcode", "opencode"} {
		v, err := SetCtxMode(id, true)
		if err != nil {
			t.Fatalf("on for %s: %v", id, err)
		}
		if a, _ := ctxAgentOf(v, id); a.Version != before[id] {
			t.Errorf("%s's context-mode read as %q, want %q", id, a.Version, before[id])
		}
		*ran = nil
		if v, err = UpdateCtxMode(id); err != nil {
			t.Fatalf("update for %s: %v", id, err)
		}
		if got := *ran; !slices.Equal(got, want[id]) {
			t.Errorf("update for %s ran %q, want %q", id, got, want[id])
		}
		a, _ := ctxAgentOf(v, id)
		after := "2.2.17"
		if id == "zcode" {
			after = "" // asked of its command, which says nothing of it
		}
		if !a.On || a.Version != after {
			t.Errorf("after update for %s: on=%v version %q, want %q", id, a.On, a.Version, after)
		}
		if !slices.Equal(v.Restart, []string{id}) {
			t.Errorf("update for %s: restart %v", id, v.Restart)
		}
	}
}

// Update is for an agent that has context-mode: one that hasn't, one
// whose node can't run it, and one in WSL run nothing.
func TestCtxModeUpdateRefused(t *testing.T) {
	var h string
	var do func(string, []string) (string, error)
	h, ran := ctxHome(t, "24.15.0", func(name string, args []string) (string, error) { return do(name, args) })
	do = ctxAgentsDo(t, h)
	if _, err := UpdateCtxMode("codex"); err == nil || !strings.Contains(err.Error(), "doesn't have context-mode") {
		t.Errorf("update with it off: %v", err)
	}
	if _, err := UpdateCtxMode("copilot"); err == nil {
		t.Error("update for Copilot CLI, which isn't offered")
	}
	if len(*ran) != 0 {
		t.Errorf("ran %q", *ran)
	}
	if _, err := SetCtxMode("codex", true); err != nil {
		t.Fatal(err)
	}
	*ran = nil
	ctxNode = func() (string, string) { return "/x/node", "22.22.0" }
	if _, err := UpdateCtxMode("codex"); err == nil || !strings.Contains(err.Error(), "24.15.0") {
		t.Errorf("update with node 22: %v", err)
	}
	if len(*ran) != 0 {
		t.Errorf("ran %q with node 22", *ran)
	}
}

// OpenCode 2's background service says a plugin "is not configured" until
// it has read the config, a second after it starts: the update is asked
// again then, and a real failure is not. 1.19's `plugin update` would
// install the npm package "update": it gets `plugin context-mode --global
// --force`, and an OpenCode whose version can't be read gets nothing.
func TestCtxModeOpenCodeUpdate(t *testing.T) {
	cold := 2
	var h string
	h, ran := ctxHome(t, "24.15.0", func(name string, args []string) (string, error) {
		switch strings.Join(args, " ") {
		case "plugin update context-mode":
			if cold > 0 {
				cold--
				return "Error: Plugin is not configured: context-mode", errors.New("exit 1")
			}
			return "Updated context-mode", nil
		case "plugin context-mode --global --force":
			return "", nil
		}
		return "", fmt.Errorf("not faked")
	})
	write(t, filepath.Join(h, ".config", "opencode", "opencode.json"), `{"plugin":["context-mode"]}`)
	if a, _ := ctxAgentOf(ReadCtxMode(), "opencode"); !a.On {
		t.Fatalf("opencode with context-mode in its plugin list read as off")
	}
	if _, err := UpdateCtxMode("opencode"); err != nil {
		t.Fatal(err)
	}
	if want := slices.Repeat([]string{"opencode plugin update context-mode"}, 3); !slices.Equal(*ran, want) {
		t.Errorf("ran %q, want %q", *ran, want)
	}

	*ran = nil
	// ReadCtxMode asks zcode too: only opencode's calls are counted
	ctxRun = func(bin string, env []string, args ...string) (string, error) {
		if !strings.Contains(filepath.Base(bin), "opencode") {
			return "", errors.New("not faked")
		}
		*ran = append(*ran, strings.Join(args, " "))
		return "Error: network down", errors.New("exit 1")
	}
	if _, err := UpdateCtxMode("opencode"); err == nil || len(*ran) != 1 {
		t.Errorf("a real failure: err %v, ran %q; want the error after one try", err, *ran)
	}

	*ran = nil
	ctxRun = func(bin string, env []string, args ...string) (string, error) {
		if !strings.Contains(filepath.Base(bin), "opencode") {
			return "", errors.New("not faked")
		}
		*ran = append(*ran, strings.Join(args, " "))
		return "", nil
	}
	ctxOpenCodeVersion = func(*agent.Agent) string { return "1.19.3" }
	if _, err := UpdateCtxMode("opencode"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"plugin context-mode --global --force"}; !slices.Equal(*ran, want) {
		t.Errorf("1.19 ran %q, want %q", *ran, want)
	}
	*ran = nil
	ctxOpenCodeVersion = func(*agent.Agent) string { return "" }
	if _, err := UpdateCtxMode("opencode"); err == nil || len(*ran) != 0 {
		t.Errorf("unknown OpenCode: err %v, ran %q", err, *ran)
	}
}

// OpenCode 2 keeps npm plugins in timestamped numeric generations under
// <cache>/opencode/npm/<name>@<spec>/<generation>/node_modules/<name>/package.json,
// skipping rejected generations and staging folders (#10791); OpenCode 1 falls
// back to <cache>/opencode/node_modules/context-mode/package.json.
func TestCtxModeOpenCodeVersion(t *testing.T) {
	t.Run("numeric generations and rejected skip", func(t *testing.T) {
		h := sandbox(t)
		cfg := filepath.Join(h, ".config", "opencode")
		write(t, filepath.Join(cfg, "opencode.json"), `{"plugins":["context-mode"]}`)
		npmDir := filepath.Join(h, ".cache", "opencode", "npm", "context-mode@latest")
		write(t, filepath.Join(npmDir, "999", "node_modules", "context-mode", "package.json"), `{"version":"2.2.10"}`)
		write(t, filepath.Join(npmDir, "1000", "node_modules", "context-mode", "package.json"), `{"version":"2.2.22"}`)
		write(t, filepath.Join(npmDir, "2000", "node_modules", "context-mode", "package.json"), `{"version":"2.2.99"}`)
		write(t, filepath.Join(npmDir, "2000.rejected"), "")
		write(t, filepath.Join(npmDir, ".staging-3000-abc", "node_modules", "context-mode", "package.json"), `{"version":"2.3.0"}`)
		if got := ctxOpenCodePkgVersion(&agent.Agent{ID: "opencode", Dir: cfg}); got != "2.2.22" {
			t.Fatalf("version %q, want 2.2.22", got)
		}
	})
	t.Run("pinned spec and XDG_CACHE_HOME", func(t *testing.T) {
		h := sandbox(t)
		xdg := filepath.Join(h, "xdg-cache")
		t.Setenv("XDG_CACHE_HOME", xdg)
		cfg := filepath.Join(h, ".config", "opencode")
		write(t, filepath.Join(cfg, "opencode.jsonc"), `{"plugins":["context-mode@2.2.20"]}`)
		write(t, filepath.Join(xdg, "opencode", "npm", "context-mode@latest", "1700000009000", "node_modules", "context-mode", "package.json"), `{"version":"2.2.22"}`)
		write(t, filepath.Join(xdg, "opencode", "npm", "context-mode@2.2.20", "1700000001000", "node_modules", "context-mode", "package.json"), `{"version":"2.2.20"}`)
		if got := ctxOpenCodePkgVersion(&agent.Agent{ID: "opencode", Dir: cfg}); got != "2.2.20" {
			t.Fatalf("version %q, want 2.2.20", got)
		}
	})
	t.Run("opencode 1 fallback", func(t *testing.T) {
		h := sandbox(t)
		cfg := filepath.Join(h, ".config", "opencode")
		write(t, filepath.Join(cfg, "opencode.json"), `{"plugin":["context-mode"]}`)
		write(t, filepath.Join(h, ".cache", "opencode", "node_modules", "context-mode", "package.json"), `{"version":"2.2.15"}`)
		if got := ctxOpenCodePkgVersion(&agent.Agent{ID: "opencode", Dir: cfg}); got != "2.2.15" {
			t.Fatalf("version %q, want 2.2.15", got)
		}
	})
	t.Run("missing cache returns empty", func(t *testing.T) {
		h := sandbox(t)
		cfg := filepath.Join(h, ".config", "opencode")
		write(t, filepath.Join(cfg, "opencode.json"), `{"plugins":["context-mode"]}`)
		if got := ctxOpenCodePkgVersion(&agent.Agent{ID: "opencode", Dir: cfg}); got != "" {
			t.Fatalf("version %q, want empty", got)
		}
	})
}

// Codex keeps a plugin under plugins/cache/<marketplace>/<plugin>/<version>;
// a Windows report showed plugins/cache/context-mode/2.2.12: both read,
// the newest version by its numbers, not its name's order.
func TestCtxModeCodexVersion(t *testing.T) {
	for name, dirs := range map[string][]string{
		"marketplace": {"context-mode/context-mode/2.2.9", "context-mode/context-mode/2.2.12"},
		"plugin only": {"context-mode/2.2.9", "context-mode/2.2.12"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, d := range dirs {
				if err := os.MkdirAll(filepath.Join(dir, "plugins", "cache", filepath.FromSlash(d), ".codex-plugin"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if v := ctxCodexVersion(&agent.Agent{ID: "codex", Dir: dir}); v != "2.2.12" {
				t.Errorf("version %q, want 2.2.12", v)
			}
		})
	}
}

// A Pi updates context-mode alone (`pi update npm:context-mode`, never
// every package), for its own folder, and reads its version from the
// installed package.
func TestCtxModePiUpdate(t *testing.T) {
	here, _ := piTwo(t)
	runs := piFake(t)
	write(t, filepath.Join(here, "settings.json"), `{"packages":["npm:other","npm:context-mode"]}`)
	write(t, filepath.Join(here, "npm", "node_modules", "context-mode", "package.json"), `{"name":"context-mode","version":"2.2.12"}`)
	pi := &agent.Agent{ID: "pi", Name: "Pi"}
	if v := ctxPiVersion(pi); v != "2.2.12" {
		t.Errorf("version %q, want 2.2.12", v)
	}
	piRun = func(bin, dir string, args ...string) (string, error) {
		*runs = append(*runs, append([]string{bin, dir}, args...))
		return "", nil
	}
	if err := ctxPiUpdate(pi); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"/fake/pi", here, "update", "npm:context-mode"}}; !slices.EqualFunc(*runs, want, slices.Equal) {
		t.Errorf("runs %q, want %q", *runs, want)
	}
}

// omp updates context-mode with `omp plugin upgrade context-mode`, a
// profile's as that profile.
func TestCtxModeOmpUpdate(t *testing.T) {
	def, work := ompHome(t)
	ompPlugins(t, def)
	runs := ompFake(t)
	if _, err := InstallOmpPlugin("omp#work", ctxName); err != nil {
		t.Fatal(err)
	}
	if v := ctxOmpVersion(&agent.Agent{ID: "omp#work"}); v != "1.0.0" {
		t.Errorf("version %q, want 1.0.0 (%s)", v, work)
	}
	*runs = nil
	if err := ctxOmpUpdate(&agent.Agent{ID: "omp#work"}); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"/fake/omp", "omp#work", "upgrade", ctxName}}; !slices.EqualFunc(*runs, want, slices.Equal) {
		t.Errorf("runs %q, want %q", *runs, want)
	}
}

// npm's latest is read once per six hours, a failure kept a quarter of an
// hour and never wiping the version read before; nobody with
// context-mode on asks nothing.
func TestCtxModeLatestKept(t *testing.T) {
	was := ctxNPMLatest
	ctxLatest.Lock()
	ctxLatest.v, ctxLatest.next = "", ctxLatest.next.AddDate(-1, 0, 0)
	ctxLatest.Unlock()
	t.Cleanup(func() {
		ctxNPMLatest = was
		ctxLatest.Lock()
		ctxLatest.v, ctxLatest.next = "", ctxLatest.next.AddDate(-1, 0, 0)
		ctxLatest.Unlock()
	})
	asked := 0
	ctxNPMLatest = func() (string, error) { asked++; return "2.2.17", nil }

	v := &CtxModeView{Agents: []CtxModeAgent{{ID: "codex"}}}
	v.CheckLatest()
	if asked != 0 || v.Latest != "" {
		t.Errorf("nobody has it on: asked %d, latest %q", asked, v.Latest)
	}
	v.Agents[0].On = true
	v.CheckLatest()
	v.CheckLatest()
	if asked != 1 || v.Latest != "2.2.17" {
		t.Errorf("asked %d, latest %q; want once, 2.2.17", asked, v.Latest)
	}
	ctxLatest.Lock()
	ctxLatest.next = ctxLatest.next.AddDate(-1, 0, 0)
	ctxLatest.Unlock()
	ctxNPMLatest = func() (string, error) { asked++; return "", errors.New("offline") }
	if got := CtxModeLatest(); got != "2.2.17" {
		t.Errorf("after a failed read: %q, want the one read before", got)
	}
	CtxModeLatest()
	if asked != 2 {
		t.Errorf("asked %d, want the failure kept", asked)
	}
}
