package gateway

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/sessions"
)

// sentRun is how a comment's agent was started.
type sentRun struct {
	dir         string
	args        []string
	allow, deny []string // agy's rules
}

func (r sentRun) after(flag string) []string {
	if i := slices.Index(r.args, flag); i >= 0 && i+1 < len(r.args) {
		return strings.Split(r.args[i+1], ",")
	}
	return nil
}

// sentRunTo sends a comment to agent on a page published in dir.
func sentRunTo(t *testing.T, agent, publisher, dir string) sentRun {
	t.Helper()
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	defer func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start }()
	SendStart = nil
	at := time.Now()
	sendLook = func(string) string { return filepath.Join(dir, "bin", agent) }
	sendSessions = func() []sessions.Session { return stdinSessions(t, agent, dir, at) }
	var got sentRun
	sendRun = func(_ context.Context, cwd, _ string, _ []string, _ string, args ...string) ([]byte, []byte, error) {
		got = sentRun{dir: cwd, args: args}
		if agent == "claude" {
			return []byte(`{"type":"result","result":"Done.","is_error":false}`), nil, nil
		}
		b, err := os.ReadFile(got.after("--settings")[0])
		var s struct {
			Permissions struct{ Allow, Deny []string }
		}
		if err != nil || json.Unmarshal(b, &s) != nil {
			t.Fatalf("agy's settings: %v %s", err, b)
		}
		got.allow, got.deny = s.Permissions.Allow, s.Permissions.Deny
		return []byte(`{"event":"result","result":{"status":"SUCCESS","response":"Done."}}` + "\n"), nil, nil
	}
	if _, err := sendAgent(context.Background(), stdinArtifact(publisher, dir, at), stdinThread, agent); err != nil {
		t.Fatal(err)
	}
	return got
}

// The agent a comment goes to reads the page's own words, which may be
// someone else's, and nobody is there to ask: it writes in the folder the
// page was made in, and has no say from magpie over any other. Before,
// Claude Code was allowed Read, Edit and Write and agy write_file(*), each
// of which holds for the whole disk: ~/.ssh, a login item.
func TestSendStaysInTheFolder(t *testing.T) {
	helpSays(t, allFlags)
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	proj := filepath.Join(home, "proj")
	for _, f := range []string{"proj/x", ".ssh/id", ".zshrc", "docs/x", ".gemini/oauth.json", ".gemini/antigravity-cli/settings.json", ".gemini/antigravity-cli/brain/c1/plan.md"} {
		putFile(t, filepath.Join(home, filepath.FromSlash(f)), "{}")
	}
	for _, n := range appHomes() {
		putFile(t, filepath.Join(home, n, "x"), "x")
	}

	t.Run("claude", func(t *testing.T) {
		r := sentRunTo(t, "claude", "claude-cli/2.1.0", proj)
		if r.dir != proj || r.after("--resume") == nil || !slices.Equal(r.after("--permission-mode"), []string{"acceptEdits"}) {
			t.Errorf("run in %s with %q", r.dir, r.args)
		}
		for _, a := range r.after("--allowedTools") {
			if !strings.HasPrefix(a, "mcp__") {
				t.Errorf("%s is allowed everywhere on the disk", a)
			}
		}
		if slices.Contains(r.args, "--disallowedTools") {
			t.Errorf("a project's run is kept from tools: %q", r.args)
		}
		// the home is its own folder: its keys and startup files aren't
		r = sentRunTo(t, "claude", "claude-cli/2.1.0", home)
		off := r.after("--disallowedTools")
		want := []string{"Bash", "PowerShell", "Read(~/.*)", "Edit(~/.*)"}
		for _, n := range appHomes() {
			want = append(want, "Read(~/"+n+"/**)", "Edit(~/"+n+"/**)")
		}
		if r.dir != home || r.after("--resume") == nil || !slices.Equal(off, want) {
			t.Errorf("run in %s, kept from %q, want %q", r.dir, off, want)
		}
	})
	t.Run("agy", func(t *testing.T) {
		r := sentRunTo(t, "agy", "antigravity-client", proj)
		for _, a := range r.allow {
			if strings.HasPrefix(a, "mcp(") {
				continue
			}
			if p, ok := strings.CutPrefix(a, "write_file("); !ok || !strings.EqualFold(filepath.Base(filepath.FromSlash(strings.TrimSuffix(p, ")"))), "proj") {
				t.Errorf("agy may %s", a)
			}
		}
		if !slices.Contains(r.allow, "write_file("+proj+")") {
			t.Errorf("agy can't write in its folder: %q", r.allow)
		}
		if real, err := filepath.EvalSymlinks(proj); err == nil && !slices.Contains(r.allow, "write_file("+real+")") {
			t.Errorf("agy can't write in its folder, %s: %q", real, r.allow)
		}
		for _, n := range []string{".git", ".vscode", ".mcp.json"} {
			if !slices.Contains(r.deny, "write_file("+filepath.Join(proj, n)+")") {
				t.Errorf("agy may write %s: %q", n, r.deny)
			}
		}
		r = sentRunTo(t, "agy", "antigravity-client", home)
		for _, a := range r.allow {
			if !strings.HasPrefix(a, "mcp(") {
				t.Errorf("in the home agy may %s", a)
			}
		}
		for _, n := range append([]string{".ssh", ".zshrc", ".gemini/oauth.json", ".gemini/antigravity-cli/settings.json"}, appHomes()...) {
			p := filepath.Join(home, filepath.FromSlash(n))
			if !slices.Contains(r.deny, "read_file("+p+")") || !slices.Contains(r.deny, "write_file("+p+")") {
				t.Errorf("in the home agy isn't kept from %s: %q", n, r.deny)
			}
		}
		for _, d := range r.deny {
			if strings.Contains(d, "docs") || strings.HasSuffix(d, "brain)") || strings.HasSuffix(d, ".gemini)") || strings.HasSuffix(d, "antigravity-cli)") {
				t.Errorf("in the home agy is kept from its own or the user's files: %s", d)
			}
		}
	})
	// a folder the home is in is no project's: an app's servers start in /
	for agent, pub := range map[string]string{"claude": "claude-cli/2.1.0", "agy": "antigravity-client"} {
		r := sentRunTo(t, agent, pub, filepath.Dir(home))
		if r.dir != artifact.RunsDir("01HZZZZZZZZZZZZZZZZZZZZZZZ") || slices.Contains(r.args, "--resume") || slices.Contains(r.args, "--conversation") {
			t.Errorf("%s run in %s with %q", agent, r.dir, r.args)
		}
	}
}
