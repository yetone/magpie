package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// The TUI's list, and a session the Sessions page opens in the terminal,
// are put on the side the gateway's calls say (baranwang on X): a Claude
// Code session whose last turn went through magpie resumes in
// claude-magpie, and one resumed in plain claude since, or never sent
// through the gateway, in plain claude. Another agent's is left alone.
func TestClaudeSidesFromTheGatewaysCalls(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	now := Clock()
	enc := json.NewEncoder(f)
	for _, r := range []Record{
		{Time: now.Add(-40 * time.Second), Agent: "claude", Session: "on-magpie", Provider: "p", Model: "glm-5", Input: 10, Status: 200},
		{Time: now.Add(-2 * time.Hour), Agent: "claude", Session: "back-home", Provider: "p", Model: "glm-5", Input: 10, Status: 200},
		{Time: now.Add(-40 * time.Second), Agent: "codex", Session: "codex-1", Provider: "p", Model: "gpt-5", Input: 10, Status: 200},
	} {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	row := func(agent, id string) sessions.Session {
		return sessions.Session{Agent: agent, ID: id, Cwd: "/w", Start: now.Add(-3 * time.Hour), Last: now,
			Resume: agent + " --resume " + id, Carry: []sessions.Carry{{Agent: sessions.ClaudeMagpie, Command: "claude-magpie --resume " + id}}}
	}
	list := []sessions.Session{row("claude", "on-magpie"), row("claude", "back-home"), row("claude", "never"), row("codex", "codex-1")}
	ClaudeSides(list)
	want := []string{"claude-magpie --resume on-magpie", "claude --resume back-home", "claude --resume never", "codex --resume codex-1"}
	for i, s := range list {
		if s.Resume != want[i] {
			t.Fatalf("%s resumes with %q, want %q", s.ID, s.Resume, want[i])
		}
	}
	if c := list[0].Carry; len(c) != 1 || c[0].Agent != "claude" || c[0].Command != "claude --resume on-magpie" {
		t.Fatalf("on magpie, carried to %+v, want plain claude", c)
	}
	if c := list[1].Carry; c[0].Agent != sessions.ClaudeMagpie {
		t.Fatalf("back home, carried to %+v, want claude-magpie", c)
	}
}
