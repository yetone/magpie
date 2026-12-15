package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/settings"
)

// Download Claude Code automatically (Alex on Discord): on by default;
// the switch saves it off and on, a save of the Settings page keeps it,
// and the delete button removes magpie's cache folder of Claude Code and
// nothing else: a claude the user installed stays.
func TestClaudeCodeDownloadSwitchAndDelete(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := Handler(nil, nil)
	post := func(path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if settings.Load().ClaudeCodeNoDownload || claudecode.DownloadOff() {
		t.Fatal("the download is off by default")
	}
	if b := post("/api/settings/claude-code-download", `{"on":false}`); !strings.Contains(b, `"claudeCodeNoDownload":true`) {
		t.Fatalf("the state sent back doesn't say it is off: %s", b)
	}
	if !claudecode.DownloadOff() {
		t.Fatal("turned off, DownloadOff() is false")
	}
	post("/api/settings", `{"theme":"dark"}`)
	if !settings.Load().ClaudeCodeNoDownload {
		t.Fatal("a save of the page turned the download back on")
	}

	exe := "claude"
	if filepath.Separator == '\\' {
		exe = "claude.exe"
	}
	kept := filepath.Join(claudecode.Root(), "2.1.200", exe)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(home, ".local", "bin", exe)
	for _, f := range []string{kept, own} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Remove(own); claudecode.Remove() })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/settings", nil))
	if !strings.Contains(rec.Body.String(), `"claudeCodeKept":true`) {
		t.Fatalf("the settings don't say magpie keeps a download: %s", rec.Body)
	}
	if b := post("/api/claude-code/remove", `{}`); strings.Contains(b, `"claudeCodeKept":true`) {
		t.Errorf("after the delete, the state still says one is kept: %s", b)
	}
	if _, err := os.Stat(claudecode.Root()); !os.IsNotExist(err) {
		t.Errorf("magpie's Claude Code folder is still there: %v", err)
	}
	if _, err := os.Stat(own); err != nil {
		t.Errorf("the user's own claude went: %v", err)
	}

	if b := post("/api/settings/claude-code-download", `{"on":true}`); strings.Contains(b, `"claudeCodeNoDownload":true`) {
		t.Fatalf("turned on, the state still says off: %s", b)
	}
	if claudecode.DownloadOff() {
		t.Fatal("turned on, DownloadOff() is true")
	}
}
