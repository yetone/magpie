package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// BieJian21872 on X: a second Claude Code (CLAUDE_CONFIG_DIR=~/.claude-work)
// was never found; only ~/.claude was. Each extra folder holding Claude
// Code's files is a row of its own, connected in its own settings.json.
func TestClaudeCodeInMoreThanOneFolder(t *testing.T) {
	home, _ := claudeDottedHome(t, provider.Provider{ID: "relay", Name: "Relay", Anthropic: "https://example.test", Key: "k",
		Models: []string{"claude-sonnet-4.5", "glm-4.6"}}, `{}`)
	work := filepath.Join(home, ".claude-work")
	writeFile(t, filepath.Join(work, "settings.json"), `{"theme": "dark"}`)
	writeFile(t, filepath.Join(home, ".claude2", "projects", "p", "s.jsonl"), `{}`)
	// not Claude Code's: another tool's folder, a file, a backup, the launch file's name
	writeFile(t, filepath.Join(home, ".claude-code-router", "config.json"), `{}`)
	writeFile(t, filepath.Join(home, ".claude.json"), `{}`)
	writeFile(t, filepath.Join(home, ".claude.json.backup"), `{}`)
	writeFile(t, filepath.Join(home, ".claude-launch", "settings.json"), `{}`)
	t.Setenv("PATH", t.TempDir())

	got := map[string]*Agent{}
	for _, a := range claudeDirAgents(home) {
		got[a.ID] = a
	}
	if len(got) != 2 || got["claude#work"] == nil || got["claude#2"] == nil {
		t.Fatalf("rows %v, want claude#work and claude#2 only", got)
	}
	// listed on the Agents page with the others
	listed := false
	for _, b := range onMachine(home, filepath.Join(home, ".config")) {
		listed = listed || b.ID == "claude#work"
	}
	if !listed {
		t.Fatal("claude#work isn't among the agents magpie lists")
	}
	a := got["claude#work"]
	if a.Dir != work || !a.Detected() || a.Name != "Claude Code · work" {
		t.Fatalf("row %q at %s detected %v", a.Name, a.Dir, a.Detected())
	}
	if err := a.Field("model").Set("relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "settings.json")
	if v, _ := edit.GetJSON(path, "env.ANTHROPIC_BASE_URL"); v != gateway.URL() {
		b, _ := os.ReadFile(path)
		t.Fatalf("%s doesn't point at magpie:\n%s", path, b)
	}
	if v, _ := edit.GetJSON(path, "theme"); v != "dark" {
		t.Fatalf("the user's theme is %q", v)
	}
	// the default row is untouched
	if v, _ := edit.GetJSON(filepath.Join(home, ".claude", "settings.json"), "env.ANTHROPIC_BASE_URL"); v != "" {
		t.Fatalf("~/.claude was written: %q", v)
	}
	if !claude(home).Detected() {
		t.Fatal("the default row is gone")
	}

	// with CLAUDE_CONFIG_DIR at one of them, the others (~/.claude too) are rows
	t.Setenv("CLAUDE_CONFIG_DIR", work)
	ids := map[string]bool{}
	for _, a := range claudeDirAgents(home) {
		ids[a.ID] = true
	}
	if ids["claude#work"] || !ids["claude#default"] || !ids["claude#2"] {
		t.Fatalf("rows with CLAUDE_CONFIG_DIR at .claude-work: %v", ids)
	}
}

// FremontDango on Discord: another Claude Code is made from magpie. The
// folder holds an empty settings.json and nothing of ~/.claude's, its row
// is listed at once, and it starts as claude on that folder.
func TestNewClaudeFolder(t *testing.T) {
	home, mainSettings := claudeDottedHome(t, provider.Provider{ID: "relay", Name: "Relay", Anthropic: "https://example.test", Key: "k",
		Models: []string{"claude-sonnet-4.5"}}, `{"theme": "dark"}`)
	writeFile(t, filepath.Join(home, ".claude", ".credentials.json"), `{"secret": 1}`)
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")
	os.Chmod(filepath.Join(bin, "claude"), 0o755)
	t.Setenv("PATH", bin)

	id, created, err := newClaudeFolderIn(home, " Work ")
	if err != nil || id != "claude#work" || !created {
		t.Fatalf("got %q %v %v, want claude#work made", id, created, err)
	}
	dir := filepath.Join(home, ".claude-work")
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Fatalf("%s holds %v, want settings.json alone", dir, entries)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); string(b) != "{}\n" {
		t.Fatalf("settings.json is %q", b)
	}
	if fi, _ := os.Lstat(filepath.Join(dir, "settings.json")); fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("settings.json is a link")
	}
	if b, _ := os.ReadFile(mainSettings); string(b) != `{"theme": "dark"}` {
		t.Fatalf("~/.claude/settings.json became %s", b)
	}
	var row *Agent
	for _, a := range claudeDirAgents(home) {
		if a.ID == id {
			row = a
		}
	}
	if row == nil || !row.Detected() {
		t.Fatalf("no detected row %s after making it", id)
	}
	if d, b := row.ClaudeFolder(); d != dir || b != "claude" && runtime.GOOS != "windows" {
		t.Fatalf("starts as %q on %q, want claude on %s", b, d, dir)
	}
	// a claude PATH doesn't find is named by its path
	t.Setenv("PATH", t.TempDir())
	if _, b := row.ClaudeFolder(); b == "claude" {
		t.Fatalf("claude off PATH starts as %q", b)
	}

	// again: the row it is, made by no one
	if id, created, err := newClaudeFolderIn(home, "work"); err != nil || id != "claude#work" || created {
		t.Fatalf("again: %q %v %v", id, created, err)
	}
	// another spelling's row
	writeFile(t, filepath.Join(home, ".claude_team", "settings.json"), `{}`)
	if id, created, err := newClaudeFolderIn(home, "team"); err != nil || id != "claude#team" || created {
		t.Fatalf("team: %q %v %v", id, created, err)
	}
	// ~/.claude itself
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-main"))
	if id, _, err := newClaudeFolderIn(home, "main"); err != nil || id != "claude" {
		t.Fatalf("main: %q %v", id, err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	// another program's folder is left alone
	writeFile(t, filepath.Join(home, ".claude-code-router", "config.json"), `{"x": 1}`)
	if _, _, err := newClaudeFolderIn(home, "code-router"); err != ErrClaudeFolderNotClaude {
		t.Fatalf("code-router: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude-code-router", "settings.json")); err == nil {
		t.Fatal("settings.json written into another program's folder")
	}
	writeFile(t, filepath.Join(home, ".claude-file"), "x")
	if _, _, err := newClaudeFolderIn(home, "file"); err != ErrClaudeFolderNotClaude {
		t.Fatalf("a file: %v", err)
	}
	for _, name := range []string{"default", "launch", "magpie-desktop"} {
		if _, _, err := newClaudeFolderIn(home, name); err != ErrClaudeFolderTaken {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"", "-a", "a-", "a b", "a/b", "../x", "a.b", "é", "a__", strings.Repeat("a", 33)} {
		if _, _, err := newClaudeFolderIn(home, name); err != ErrClaudeFolderName {
			t.Fatalf("%q: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude-")); err == nil {
		t.Fatal("a refused name made a folder")
	}
}

// The isolated Claude Desktop's folder is its app's to start, and the
// claude row starts as it always has.
func TestClaudeFolderStartsOnlyFolderRows(t *testing.T) {
	home, _ := claudeDottedHome(t, provider.Provider{ID: "relay", Name: "Relay", Anthropic: "https://example.test", Key: "k",
		Models: []string{"claude-sonnet-4.5"}}, `{}`)
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")
	os.Chmod(filepath.Join(bin, "claude"), 0o755)
	t.Setenv("PATH", bin)
	writeFile(t, filepath.Join(desktopIsolatedClaudeDir(home), "settings.json"), `{}`)
	writeFile(t, filepath.Join(home, ".claude-a", "settings.json"), `{}`)
	n := 0
	for _, a := range claudeDirAgents(home) {
		d, _ := a.ClaudeFolder()
		switch a.ID {
		case "claude#a":
			n++
			if d == "" {
				t.Fatal("claude#a has no start")
			}
		default:
			n++
			if d != "" {
				t.Fatalf("%s starts on %s", a.ID, d)
			}
		}
	}
	if n != 2 {
		t.Fatalf("%d rows", n)
	}
	if d, _ := claude(home).ClaudeFolder(); d != "" {
		t.Fatalf("the claude row starts on %s", d)
	}
}
