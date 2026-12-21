package library

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// An agent that can't take an item by what it is isn't a write that
// failed: Claude Desktop off magpie's gateway ticked on a remote server
// (WaiooT on X: five servers, five rows of "no-remote" under "Some of the
// Library couldn't be written"), an agent with no SSE given an SSE server,
// one with no slash commands given one. Each is Unfit, its row
// still says why, and a write that did fail stays a failure.
func TestUnfitIsNoFailure(t *testing.T) {
	h := sandbox(t)
	d, _ := os.UserConfigDir()
	p := filepath.Join(d, "Claude", "claude_desktop_config.json")
	if !strings.HasPrefix(p, h) {
		t.Skip("config dir outside the sandbox: " + p)
	}
	write(t, p, `{"mcpServers": {"mine": {"command": "x"}}}`)
	if runtime.GOOS == "darwin" {
		holdApp(t, h, "Claude.app", "com.anthropic.claudefordesktop")
	}
	write(t, filepath.Join(h, ".codex/config.toml"), "")
	if targetByID("claude-desktop") == nil || targetByID("codex") == nil {
		t.Fatal("Claude Desktop or Codex not found")
	}
	unfitOnly := func(name string, r *Result, err error, agent, what string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f := Failed(r.Problems); len(f) > 0 {
			t.Errorf("%s: counted as failed: %+v", name, f)
		}
		for _, x := range r.Problems {
			if x.Agent == agent && x.What == what && x.Unfit {
				return
			}
		}
		t.Errorf("%s: %s %s not said: %+v", name, agent, what, r.Problems)
	}
	r, err := SaveServer("", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{"claude-desktop"}})
	unfitOnly("remote on Desktop", r, err, "claude-desktop", "mcp:web")
	r, err = SaveServer("", Server{Name: "old", Transport: "sse", URL: "https://example.com/sse", Agents: []string{"codex"}})
	unfitOnly("sse on Codex", r, err, "codex", "mcp:old")
	// the page doesn't offer it, but a library carried from another
	// computer (or made by an older magpie) can have it ticked
	r, err = change(func(l *Library) error {
		l.Commands = append(l.Commands, &Command{Name: "review", Prompt: "Review it.", Agents: []string{"claude-desktop"}})
		return nil
	})
	unfitOnly("a slash command on Desktop", r, err, "claude-desktop", "command:review")
	// a whole sync says the same
	r, err = Sync()
	if err != nil || len(Failed(r.Problems)) > 0 {
		t.Errorf("sync: %+v %v", r, err)
	}

	// each row still says why
	v, err := Read(r.Problems)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Servers {
		if s.Name == "web" && s.Problems["claude-desktop"] != errNoRemote.Error() || s.Name == "old" && s.Problems["codex"] != errNoSSE.Error() {
			t.Errorf("%s's row: %v", s.Name, s.Problems)
		}
	}
	for _, c := range v.Commands {
		if c.Name == "review" && c.Problems["claude-desktop"] == "" {
			t.Errorf("review's row says nothing of Desktop: %v", c.Problems)
		}
	}

	// a file Desktop can't have read is a failure still
	write(t, p, `{"mcpServers": `)
	r, err = SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"claude-desktop"}})
	if err != nil {
		t.Fatal(err)
	}
	f := Failed(r.Problems)
	if len(f) != 1 || f[0].Agent != "claude-desktop" || f[0].What != "mcp" {
		t.Errorf("an unreadable config isn't a failure: %+v", r.Problems)
	}
}
