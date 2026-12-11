package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// eerttreeeert on X: on the Agents page, switching Codex switched Orca
// too and back, with nothing said why. Orca runs the user's own Codex on
// ~/.codex/config.toml, so the two can't be switched apart: Orca's row
// says it switches with the Codex it runs, Codex's Disconnect names Orca
// before it is done, and each switch's answer says what moved with it.
func TestOrcaAndCodexSwitchTogetherSaidAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("PATH", t.TempDir())
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"m2\"\n"), 0o600)
	// Orca: its data folder, and on macOS and Windows its app, which the
	// folder is taken for only beside (on Windows an uninstall leaves the
	// folder behind, #9712)
	switch runtime.GOOS {
	case "darwin":
		os.MkdirAll(filepath.Join(home, "Library", "Application Support", "Orca"), 0o700)
		contents := filepath.Join(home, "Applications", "Orca.app", "Contents")
		os.MkdirAll(contents, 0o755)
		os.WriteFile(filepath.Join(contents, "Info.plist"), []byte("<plist><dict><key>CFBundleIdentifier</key><string>com.stablyai.orca</string><key>CFBundleShortVersionString</key><string>1.4.284</string></dict></plist>"), 0o644)
	case "windows":
		os.MkdirAll(filepath.Join(home, "AppData", "Roaming", "Orca"), 0o700)
		local := filepath.Join(home, "AppData", "Local")
		t.Setenv("LOCALAPPDATA", local)
		os.MkdirAll(filepath.Join(local, "Programs", "orca"), 0o755)
		os.WriteFile(filepath.Join(local, "Programs", "orca", "Orca.exe"), []byte("MZ"), 0o755)
	default:
		os.MkdirAll(filepath.Join(home, ".config", "Orca"), 0o700)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	h := Handler(nil, nil)
	call := func(path, body string) stateJSON {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body)
		}
		var s stateJSON
		json.Unmarshal(rec.Body.Bytes(), &s)
		return s
	}
	row := func(s stateJSON, id string) agentJSON {
		t.Helper()
		for _, a := range s.Agents {
			if a.ID == id {
				return a
			}
		}
		t.Fatalf("no %s in the agents", id)
		return agentJSON{}
	}
	s := call("/api/state", "")
	if o := row(s, "orca"); o.Wired || !slices.Equal(o.Runs, []string{"Codex"}) {
		t.Fatalf("Orca before: wired %v, runs %v", o.Wired, o.Runs)
	}
	s = call("/api/agents/connect/codex", "{}")
	if !row(s, "codex").Wired || !row(s, "orca").Wired {
		t.Fatalf("after Codex's connect: Codex wired %v, Orca wired %v", row(s, "codex").Wired, row(s, "orca").Wired)
	}
	if !strings.Contains(s.Notice, "Orca runs Codex on Codex's own settings, so Orca is on magpie too.") {
		t.Errorf("Codex connected, notice %q", s.Notice)
	}
	if got := row(s, "codex").Along; !slices.Equal(got, []string{"Orca"}) {
		t.Errorf("Codex's Disconnect takes along %v, want Orca", got)
	}
	// Codex is the user's own: Orca's Disconnect takes nothing along,
	// and is refused, said in the reader's language (eerttreeeert on X:
	// turning Orca off took their Codex off too)
	if got := row(s, "orca").Along; len(got) != 0 {
		t.Errorf("Orca's Disconnect takes along %v, the user's own", got)
	}
	for _, off := range []struct{ path, body string }{
		{"/api/agents/disconnect/orca", "{}"},
		{"/api/set", `{"agent":"orca","field":"provider","value":""}`},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", off.path, strings.NewReader(off.body)))
		var e map[string]string
		json.Unmarshal(rec.Body.Bytes(), &e)
		if rec.Code != 400 || e["code"] != "follows" || e["app"] != "Orca" || e["agent"] != "Codex" || !strings.HasPrefix(e["said"], "{app} runs {agent} on {agent}'s own settings") {
			t.Errorf("%s: %d %s", off.path, rec.Code, rec.Body)
		}
	}
	if s = call("/api/state", ""); !row(s, "codex").Wired || !row(s, "orca").Wired {
		t.Fatalf("after the refusals: Codex wired %v, Orca wired %v", row(s, "codex").Wired, row(s, "orca").Wired)
	}
	s = call("/api/agents/disconnect/codex", "{}")
	if row(s, "orca").Wired {
		t.Fatal("Orca on magpie with the Codex it runs off it")
	}
	if !strings.Contains(s.Notice, "Orca runs Codex on Codex's own settings, so Orca is off magpie too.") {
		t.Errorf("Codex disconnected, notice %q", s.Notice)
	}
	if got := row(s, "codex").Along; len(got) != 0 {
		t.Errorf("Codex off, along %v", got)
	}
	s = call("/api/agents/connect/orca", "{}")
	if !row(s, "codex").Wired {
		t.Fatal("Codex not connected with Orca")
	}
	// the Codex magpie connected along with Orca goes off with it
	if got := row(s, "orca").Along; !slices.Equal(got, []string{"Codex"}) {
		t.Errorf("Orca's Disconnect takes along %v, want Codex", got)
	}
	s = call("/api/agents/disconnect/orca", "{}")
	if row(s, "codex").Wired {
		t.Fatal("Codex left on after Orca's Disconnect")
	}
	if !strings.Contains(s.Notice, "Orca runs Codex on Codex's own settings, so turning Orca off took Codex off magpie too.") {
		t.Errorf("Orca disconnected, notice %q", s.Notice)
	}
}
