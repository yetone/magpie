package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// Another Claude Code's row (FremontDango on Discord) starts as the user
// would type it: claude with CLAUDE_CONFIG_DIR on its folder, in each
// system's shell, a path that needs it quoted.
func TestClaudeFolderLine(t *testing.T) {
	for _, c := range []struct{ dir, bin, home, goos, want string }{
		{"/Users/a/.claude-work", "claude", "/Users/a", "darwin", "CLAUDE_CONFIG_DIR=~/.claude-work claude"},
		{"/home/a/.claude_2", "claude", "/home/a/", "linux", "CLAUDE_CONFIG_DIR=~/.claude_2 claude"},
		{"/home/a/.claude-work", "/opt/my tools/claude", "/home/a", "linux", "CLAUDE_CONFIG_DIR=~/.claude-work '/opt/my tools/claude'"},
		{"/srv/it's/.claude-x", "claude", "/home/a", "linux", `CLAUDE_CONFIG_DIR='/srv/it'\''s/.claude-x' claude`},
		{"/home/ab/.claude-x", "claude", "/home/a", "linux", "CLAUDE_CONFIG_DIR='/home/ab/.claude-x' claude"},
		{`C:\Users\a\.claude-work`, "claude", `C:\Users\a`, "windows", `$env:CLAUDE_CONFIG_DIR="$HOME\.claude-work"; claude`},
		{`D:\it's\.claude-x`, `C:\Program Files\claude.exe`, `C:\Users\a`, "windows", `$env:CLAUDE_CONFIG_DIR='D:\it''s\.claude-x'; & 'C:\Program Files\claude.exe'`},
		{`D:\a’;calc;‘\.claude-x`, `C:\b‛;calc;‚\claude.exe`, `C:\Users\a`, "windows", `$env:CLAUDE_CONFIG_DIR='D:\a’’;calc;‘‘\.claude-x'; & 'C:\b‛‛;calc;‚‚\claude.exe'`},
	} {
		if got := claudeFolderLine(c.dir, c.bin, c.home, c.goos); got != c.want {
			t.Errorf("%s %s on %s: %s, want %s", c.dir, c.bin, c.goos, got, c.want)
		}
	}
}

// Add another Claude Code: the folder is made in the user's home and its
// row comes back with its line to start it, which runs claude on that
// folder. Made while Claude Code is on magpie, it is connected too; a
// folder already there is left as the user has it, and a bad name is
// refused in words the window translates.
func TestClaudeFolderRoute(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the line is run by a POSIX shell here")
	}
	home := sandboxHome(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho \"$CLAUDE_CONFIG_DIR\" > \"$OUT\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	proc.Forget()
	t.Cleanup(proc.Forget)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-sonnet-4.5"}}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	main := filepath.Join(home, ".claude", "settings.json")
	os.WriteFile(main, []byte(`{}`), 0o600)

	h := Handler(nil, nil)
	post := func(path, body string) (int, stateJSON, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		var s stateJSON
		json.Unmarshal(rec.Body.Bytes(), &s)
		out := rec.Body.String()
		if rec.Code == 200 {
			out = "added " + s.Added
			if s.Connected != nil {
				out += ", connected"
			}
		}
		return rec.Code, s, out
	}
	find := func(s stateJSON, id string) *agentJSON {
		for i := range s.Agents {
			if s.Agents[i].ID == id {
				return &s.Agents[i]
			}
		}
		return nil
	}

	// Claude Code isn't on magpie: the new one is left to sign in itself
	code, s, body := post("/api/agents/claude-folder", `{"name":"work"}`)
	if code != 200 || s.Added != "claude#work" || s.Connected != nil {
		t.Fatalf("%d %s", code, body)
	}
	dir := filepath.Join(home, ".claude-work")
	if v, _ := edit.GetJSON(filepath.Join(dir, "settings.json"), "env.ANTHROPIC_BASE_URL"); v != "" {
		t.Fatalf("connected while Claude Code isn't: %s", v)
	}
	row := find(s, "claude#work")
	if row == nil {
		t.Fatal("no claude#work row")
	}
	if row.Command != "CLAUDE_CONFIG_DIR=~/.claude-work claude" {
		t.Fatalf("claude#work starts as %q", row.Command)
	}
	if row.Terminal != terminalHere() {
		t.Fatalf("Open in terminal is %v", row.Terminal)
	}
	out := filepath.Join(t.TempDir(), "out")
	cmd := proc.Command("/bin/sh", "-c", row.Command)
	cmd.Env = append(os.Environ(), "OUT="+out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", row.Command, err, b)
	}
	if b, _ := os.ReadFile(out); strings.TrimSpace(string(b)) != dir {
		t.Fatalf("claude ran on %q, want %s", b, dir)
	}

	// on magpie: the new one is connected as Claude Code is
	if code, _, body := post("/api/agents/connect/claude", "{}"); code != 200 {
		t.Fatalf("connect %d %s", code, body)
	}
	code, s, body = post("/api/agents/claude-folder", `{"name":"Team"}`)
	if code != 200 || s.Added != "claude#team" || s.Connected == nil {
		t.Fatalf("%d %s", code, body)
	}
	if v, _ := edit.GetJSON(filepath.Join(home, ".claude-team", "settings.json"), "env.ANTHROPIC_BASE_URL"); v != gateway.URL() {
		t.Fatalf("claude#team isn't on magpie: %q", v)
	}
	if r := find(s, "claude#team"); r == nil || !r.Wired {
		t.Fatal("claude#team's row isn't connected")
	}

	// work is there: left as it is, not connected
	code, s, body = post("/api/agents/claude-folder", `{"name":"work"}`)
	if code != 200 || s.Added != "claude#work" || s.Connected != nil {
		t.Fatalf("again: %d %s", code, body)
	}
	if v, _ := edit.GetJSON(filepath.Join(dir, "settings.json"), "env.ANTHROPIC_BASE_URL"); v != "" {
		t.Fatalf("a folder already there was connected: %s", v)
	}

	for name, want := range map[string]string{
		"a b":            "Use lowercase letters, digits, - and _",
		"default":        "That name is taken",
		"magpie-desktop": "That name is taken",
	} {
		b, _ := json.Marshal(map[string]string{"name": name})
		code, _, body := post("/api/agents/claude-folder", string(b))
		var e struct{ Error string }
		json.Unmarshal([]byte(body), &e)
		if code != http.StatusBadRequest || e.Error != want {
			t.Fatalf("%q: %d %s", name, code, body)
		}
	}
	os.MkdirAll(filepath.Join(home, ".claude-tool"), 0o755)
	if code, _, body := post("/api/agents/claude-folder", `{"name":"tool"}`); code != http.StatusBadRequest || !strings.Contains(body, "isn't Claude Code's") {
		t.Fatalf("another program's folder: %d %s", code, body)
	}
}
