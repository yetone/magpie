package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// jetBrainsConfigs is where a JetBrains IDE keeps its config folders on
// this system, under a sandbox home.
func jetBrainsConfigs(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "JetBrains")
	case "windows":
		return filepath.Join(home, "AppData", "Roaming", "JetBrains")
	}
	return filepath.Join(home, ".config", "JetBrains")
}

// jetBrainsPlugins is where an IDE keeps the plugins it installs: beside
// its config on macOS and Windows, under $XDG_DATA_HOME on Linux.
func jetBrainsPlugins(home string) string {
	if runtime.GOOS == "linux" {
		return filepath.Join(home, ".local", "share", "JetBrains")
	}
	return jetBrainsConfigs(home)
}

// Air in an IDE (the Air plugin, Settings › AI › Air) reads its custom ACP
// agents from ~/.jetbrains/acp.json, not the Air app's folder: magpie adds
// its Magpie agent there, keeps what the IDE and the user put in the file
// (AI Assistant's agents, default_mcp_settings), and taking it off takes
// out that entry and its OpenCode config alone.
func TestAirIDEAddsMagpieAgent(t *testing.T) {
	home, appDir := airHome(t, "/opt/bin/opencode")
	acp := filepath.Join(home, ".jetbrains", "acp.json")
	// the file as AI Assistant's "Add Custom Agent" leaves it, with an
	// agent of the user's
	user := `{
  "default_mcp_settings": {
    "use_idea_mcp": true,
    "use_custom_mcp": true
  },
  "agent_servers": {
    "Goose": {"command": "/usr/local/bin/goose", "args": ["acp"], "use_idea_mcp": false}
  }
}
`
	writeFile(t, acp, user)
	a := airIDE(home, filepath.Join(home, ".config"))
	if a.Path != acp {
		t.Fatalf("path %s", a.Path)
	}
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, ".jetbrains", "magpie-opencode.json")
	for k, v := range map[string]string{
		"default_mcp_settings.use_idea_mcp":        "true",
		"agent_servers.Goose.command":              "/usr/local/bin/goose",
		"agent_servers.Goose.use_idea_mcp":         "false",
		"agent_servers.Magpie.command":             "/opt/bin/opencode",
		"agent_servers.Magpie.args.0":              "acp",
		"agent_servers.Magpie.env.OPENCODE_CONFIG": cfg,
	} {
		if got, _ := edit.GetJSON(acp, k); got != v {
			t.Fatalf("%s = %q, want %q\n%s", k, got, v, readFile(acp))
		}
	}
	if v, _ := edit.GetJSON(cfg, "provider.magpie.options.baseURL"); v != gatewayV1() {
		t.Fatalf("baseURL = %q\n%s", v, readFile(cfg))
	}
	if v := a.Field("model").Get(); v != "magpie/fake/m1" {
		t.Fatalf("model = %q", v)
	}
	if !a.Detected() {
		t.Fatal("not detected with magpie's agent in acp.json")
	}
	if n := a.Notice(); !strings.Contains(n, "JetBrains IDE") {
		t.Fatalf("notice: %q", n)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift: %+v", d)
	}
	// the Air app's own acp.json isn't this one, and isn't written
	if _, err := os.Stat(filepath.Join(appDir, "acp.json")); !os.IsNotExist(err) {
		t.Fatalf("the Air app's acp.json was written: %v", err)
	}
	if err := a.Apply("model", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetJSON(acp, "agent_servers.Magpie"); ok {
		t.Fatalf("Magpie still in acp.json: %s", readFile(acp))
	}
	for _, k := range []string{"agent_servers.Goose.command", "default_mcp_settings.use_custom_mcp"} {
		if _, ok := edit.GetJSON(acp, k); !ok {
			t.Fatalf("%s went: %s", k, readFile(acp))
		}
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Fatalf("magpie's OpenCode config left: %v", err)
	}
}

// An IDE config folder alone isn't Air. The Air plugin installed in a 2026.2
// IDE, the platform ACP extension enabled, bundled Air in 2026.3, or an
// acp.json that Air and AI Assistant read says Air can serve ACP. An existing
// Magpie pick stays visible when those signals go, so its row can repair or
// clear it (#8307).
func TestAirIDEDetection(t *testing.T) {
	fixture := func(t *testing.T) (home, cfg, ide string) {
		t.Helper()
		home, _ = airHome(t, "/opt/bin/opencode")
		cfg = filepath.Join(home, ".config")
		ide = filepath.Join(jetBrainsConfigs(home), "IntelliJIdea2026.2")
		os.MkdirAll(ide, 0o755)
		t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
		return home, cfg, ide
	}
	// the Air plugin as the IDE installs it
	airPlugin := func(home string) string {
		return filepath.Join(jetBrainsPlugins(home), "IntelliJIdea2026.2", "plugins", "air-plugin")
	}

	t.Run("IDE config folder without ACP", func(t *testing.T) {
		home, cfg, ide := fixture(t)
		writeFile(t, filepath.Join(ide, "disabled_plugins.txt"), "com.intellij.air\ncom.intellij.platform.acp\n")
		os.MkdirAll(airPlugin(home), 0o755)
		if airIDE(home, cfg).Detected() {
			t.Fatal("detected a disabled Air plugin and ACP extension")
		}
	})

	t.Run("Air plugin installed", func(t *testing.T) {
		home, cfg, _ := fixture(t)
		os.MkdirAll(airPlugin(home), 0o755)
		if !airIDE(home, cfg).Detected() {
			t.Fatal("did not detect the Air plugin")
		}
	})

	t.Run("ACP configuration exists", func(t *testing.T) {
		home, cfg, ide := fixture(t)
		writeFile(t, filepath.Join(ide, "disabled_plugins.txt"), "com.intellij.air\ncom.intellij.platform.acp\n")
		writeFile(t, filepath.Join(home, ".jetbrains", "acp.json"), `{"agent_servers":{}}`)
		if !airIDE(home, cfg).Detected() {
			t.Fatal("did not detect an existing acp.json")
		}
	})

	t.Run("bundled Air in 2026.3", func(t *testing.T) {
		home, cfg, ide := fixture(t)
		os.MkdirAll(filepath.Join(filepath.Dir(ide), "GoLand2026.3"), 0o755)
		if !airIDE(home, cfg).Detected() {
			t.Fatal("did not detect Air bundled in 2026.3")
		}
	})

	t.Run("bundled Air with ACP disabled", func(t *testing.T) {
		home, cfg, _ := fixture(t)
		ide := filepath.Join(jetBrainsConfigs(home), "GoLand2026.3")
		os.MkdirAll(ide, 0o755)
		writeFile(t, filepath.Join(ide, "disabled_plugins.txt"), "com.intellij.platform.acp\n")
		if airIDE(home, cfg).Detected() {
			t.Fatal("detected bundled Air with the platform ACP extension disabled")
		}
	})

	t.Run("existing Magpie pick", func(t *testing.T) {
		home, _ := airHome(t, "/opt/bin/opencode")
		cfg := filepath.Join(home, ".config")
		writeFile(t, filepath.Join(home, ".jetbrains", "magpie-opencode.json"), `{"model":"magpie/fake/m1"}`)
		if !airIDE(home, cfg).Detected() {
			t.Fatal("an existing Magpie pick disappeared")
		}
	})
}
