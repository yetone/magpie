package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// magpie sessions read (RustCats on X): a fresh install reads no agent's
// sessions, so the list is empty and the agents found are off until
// `read on` allows them; `read off all` turns every one off again. A flag
// or an unknown agent is refused, never saved.
func TestSessionsRead(t *testing.T) {
	now := sessionsHome(t)
	// a fresh install as SettleReads leaves it: decided, not asked
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{}
	}); err != nil {
		t.Fatal(err)
	}
	read := func(args ...string) (string, error) {
		var b bytes.Buffer
		err := sessionReadsTo(&b, args)
		return b.String(), err
	}
	out, err := read()
	if err != nil {
		t.Fatal(err)
	}
	wantAll(t, out, "Not asked yet", "off  Claude Code (claude)", "off  Codex (codex)")
	if l := runSessions(t, now); strings.Contains(l, "Fix login bug") || strings.Contains(l, "Add a README") {
		t.Fatalf("not asked, the list read sessions:\n%s", l)
	}

	out, err = read("on", "claude")
	if err != nil {
		t.Fatal(err)
	}
	wantAll(t, out, "Agents found later: not read", "on   Claude Code (claude)", "off  Codex (codex)")
	l := runSessions(t, now)
	if !strings.Contains(l, "Fix login bug") || strings.Contains(l, "Add a README") {
		t.Fatalf("claude allowed, the list:\n%s", l)
	}

	if _, err := read("off", "all"); err != nil {
		t.Fatal(err)
	}
	if l := runSessions(t, now); strings.Contains(l, "Fix login bug") {
		t.Fatalf("off all, the list still read claude:\n%s", l)
	}

	before := settings.Load().SessionReads
	for _, bad := range [][]string{{"--help"}, {"on"}, {"on", "--help"}, {"on", "no-such-agent"}, {"maybe", "claude"}} {
		if _, err := read(bad...); err == nil || !strings.Contains(err.Error(), "usage: magpie sessions read") {
			t.Errorf("read %v: %v, want the usage", bad, err)
		}
	}
	if after := settings.Load().SessionReads; after.All != before.All || len(after.Agents) != len(before.Agents) {
		t.Errorf("a refused command changed the choice: %+v to %+v", before, after)
	}
}

// `magpie sessions read off all` turns off an agent allowed before whose
// session folder is gone just then, and `on all` turns on one turned off
// before (#8794, from lxy_lyric's patch). The agent's own choice is asked
// before All, so "off all" said Claude Code was still on, and once its
// projects folder came back its sessions were read again. Settings' "agents
// found later" switch (SetReads with all alone) still keeps each agent's
// own choice.
func TestSessionsReadAllIncludesAbsentSavedAgents(t *testing.T) {
	now := sessionsHome(t)
	claudeDir := os.Getenv("CLAUDE_CONFIG_DIR")
	projects := filepath.Join(claudeDir, "projects")
	// Claude Code's folder with no projects in it yet
	held := filepath.Join(t.TempDir(), "projects")
	if err := os.Rename(projects, held); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{}
	}); err != nil {
		t.Fatal(err)
	}
	read := func(args ...string) string {
		t.Helper()
		var b bytes.Buffer
		if err := sessionReadsTo(&b, args); err != nil {
			t.Fatalf("read %v: %v", args, err)
		}
		return b.String()
	}

	wantAll(t, read("on", "claude"), "on   Claude Code (claude)")
	out := read("off", "all")
	if !strings.Contains(out, "off  Claude Code (claude)") || strings.Contains(out, "on   Claude Code (claude)") {
		t.Fatalf("off all left Claude Code, its folder gone, on:\n%s", out)
	}
	sr := settings.Load().SessionReads
	if sr.Reads("claude") || sr.All {
		t.Fatalf("off all still reads Claude Code: %+v", sr)
	}
	if sr.Kept["claude"] {
		t.Fatalf("off all marked Claude Code turned off on its own: %+v", sr)
	}

	// its sessions back on disk: still not read
	if err := os.Rename(held, projects); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	if sessions.Reads("claude") {
		t.Fatal("Claude Code's sessions read again once its folder came back")
	}
	if l := runSessions(t, now); strings.Contains(l, "Fix login bug") {
		t.Fatalf("off all, the list read Claude Code once its folder came back:\n%s", l)
	}

	// the other way: turned off on its own, folder gone, then "on all"
	if err := os.Rename(projects, held); err != nil {
		t.Fatal(err)
	}
	read("off", "claude")
	if sr = settings.Load().SessionReads; !sr.Kept["claude"] {
		t.Fatalf("off claude alone is kept off: %+v", sr)
	}
	if out = read("on", "all"); !strings.Contains(out, "on   Claude Code (claude)") {
		t.Fatalf("on all left Claude Code, its folder gone, off:\n%s", out)
	}
	if sr = settings.Load().SessionReads; !sr.Reads("claude") || sr.Kept["claude"] || !sr.All {
		t.Fatalf("on all did not read Claude Code: %+v", sr)
	}

	// Settings' "agents found later" alone keeps each agent's own choice
	off := false
	if err := sessions.SetReads(&off, nil); err != nil {
		t.Fatal(err)
	}
	if sr = settings.Load().SessionReads; sr.All || !sr.Reads("claude") {
		t.Fatalf("SetReads(&false, nil) changed more than All: %+v", sr)
	}
}

// An agent whose sessions are read under an id no agent in the list has is
// shown by its name too, not by the id (Xiao-Chenguang, #11681, on a real
// TeleAgent: its agents are one for each account, so `sessions read` and the
// session list said "teleagent"). Every agent Found can give is looked at.
func TestSessionsReadNamesEveryAgent(t *testing.T) {
	sessionsHome(t)
	src, err := os.ReadFile(filepath.Join("..", "sessions", "access.go"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(src), "\nfunc Found() []string {")
	if !ok {
		t.Fatal("sessions.Found isn't in access.go any more")
	}
	body, _, _ = strings.Cut(body, "\n}\n")
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`\badd\("([a-z-]+)"`).FindAllStringSubmatch(body, -1) {
		ids[m[1]] = true
	}
	// the three this is about, and enough of the others that the pattern
	// still reads the function
	for _, id := range []string{"teleagent", "catpaw", "raft", "claude", "codex"} {
		if !ids[id] {
			t.Fatalf("%s isn't among the agents read from sessions.Found: %v", id, ids)
		}
	}
	names := agentNames()
	for id := range ids {
		if names[id] == "" {
			t.Errorf("%s has no name, so its sessions are listed by the id", id)
		}
	}

	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"teleagent": true}}
	}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := sessionReadsTo(&b, nil); err != nil {
		t.Fatal(err)
	}
	wantAll(t, b.String(), "on   TeleAgent (teleagent)")
	// a client magpie only knows by name has no sessions to read
	if err := sessionReadsTo(&b, []string{"on", "curl"}); err == nil || !strings.Contains(err.Error(), "usage: magpie sessions read") {
		t.Errorf("read on curl: %v, want the usage", err)
	}
}
