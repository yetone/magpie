package usage

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gitrepo"
	"github.com/yetone/magpie/internal/gitrepo/repotest"
	"github.com/yetone/magpie/internal/sessions"
)

// claudeIn writes a Claude Code session of one call, made in the folder cwd.
func claudeIn(t *testing.T, id, cwd string, at time.Time, input int) {
	t.Helper()
	dir, _ := json.Marshal(cwd)
	stamp := at.UTC().Format(time.RFC3339Nano)
	p := filepath.Join(sessions.ClaudeDir(), "projects", "p", id+".jsonl")
	repotest.Put(t, p, fmt.Sprintf(`{"type":"user","sessionId":%[1]q,"cwd":%[2]s,"timestamp":%[3]q,"uuid":"u-%[4]s","message":{"role":"user","content":"hello"}}
{"type":"assistant","sessionId":%[1]q,"cwd":%[2]s,"timestamp":%[3]q,"uuid":"a-%[4]s","message":{"id":"msg_%[4]s","role":"assistant","model":"claude-opus-5-5","usage":{"input_tokens":%[5]d,"output_tokens":9},"content":[{"type":"text","text":"hi"}]}}
`, id, dir, stamp, id, input))
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// reposOf are the repositories of days' calls, by input tokens.
func reposOf(days map[string][]SharedCall) map[int]string {
	got := map[int]string{}
	for _, calls := range days {
		for _, c := range calls {
			got[c.Input] = c.Repo
		}
	}
	return got
}

// forgetFolders is a restart, as far as the sessions' folders go.
func forgetFolders() {
	ran.Lock()
	defer ran.Unlock()
	ran.in, ran.asked = nil, nil
}

// What goes to the other computers of where a call was made is its
// repository's host/owner/name alone (cheez_ai on X): one for a clone, a
// second clone and a worktree, and nothing of the folder, the user or the
// token in the remote's address.
func TestSharedCallsNameTheRepositoryAlone(t *testing.T) {
	reportedHome(t)
	forgetFolders()
	home, _ := os.UserHomeDir()
	src := filepath.Join(home, "very-private")
	repotest.Clone(t, filepath.Join(src, "app"), "https://alice:ghp_secretsecret@github.com/Acme/app.git")
	repotest.Clone(t, filepath.Join(src, "again"), "git@github.com:Acme/app")
	repotest.Worktree(t, filepath.Join(src, "app"), filepath.Join(src, "tree"))
	repotest.Clone(t, filepath.Join(src, "bare"), "")
	repotest.Clone(t, filepath.Join(src, "path"), "/Users/alice/repos/app.git")
	repotest.Put(t, filepath.Join(src, "plain", "x"), "x")
	unread := filepath.Join(src, "unread")
	repotest.Unreadable(t, unread)

	at := time.Now().Add(-time.Hour)
	if y := at.Add(30 * time.Minute); y.Day() != at.Day() {
		at = at.Add(-time.Hour)
	}
	claudeIn(t, "repo-s1", filepath.Join(src, "app"), at, 1)
	claudeIn(t, "repo-s2", filepath.Join(src, "again", "sub"), at.Add(time.Minute), 2)
	repotest.Put(t, filepath.Join(src, "again", "sub", "x"), "x")
	claudeIn(t, "repo-s3", filepath.Join(src, "tree"), at.Add(2*time.Minute), 3)
	claudeIn(t, "repo-s4", filepath.Join(src, "bare"), at.Add(3*time.Minute), 4)
	claudeIn(t, "repo-s5", filepath.Join(src, "path"), at.Add(4*time.Minute), 5)
	claudeIn(t, "repo-s6", filepath.Join(src, "plain"), at.Add(5*time.Minute), 6)
	claudeIn(t, "repo-s7", unread, at.Add(6*time.Minute), 7)
	// Grok's calls say no folder; its session does
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))
	cwd, _ := json.Marshal(filepath.Join(src, "app"))
	grok := filepath.Join(home, ".grok", "sessions", "g", "0190aaaa-0000-7000-8000-0000000000aa")
	repotest.Put(t, filepath.Join(grok, "summary.json"), fmt.Sprintf(`{"info":{"id":"0190aaaa-0000-7000-8000-0000000000aa","cwd":%s},"created_at":%q,"updated_at":%q,"current_model_id":"grok-4.7","generated_title":"x"}`, cwd, at.UTC().Format(time.RFC3339), at.UTC().Format(time.RFC3339)))
	repotest.Put(t, filepath.Join(grok, "updates.jsonl"), "")
	Append(Record{Time: at.Add(10 * time.Minute), Agent: "grok", Session: "0190aaaa-0000-7000-8000-0000000000aa", Provider: "xai", Model: "grok-4.7", Input: 8, Output: 1, Status: 200})
	// a call through magpie of a session no file here knows, and of none
	Append(Record{Time: at.Add(11 * time.Minute), Agent: "claude", Session: "elsewhere", Provider: "anthropic", Model: "claude-opus-5-5", Input: 9, Output: 1, Status: 200})
	Append(Record{Time: at.Add(12 * time.Minute), Agent: "curl", Provider: "anthropic", Model: "claude-opus-5-5", Input: 10, Output: 1, Status: 200})

	since := at.Add(-time.Minute)
	const app = "github.com/Acme/app"
	want := map[int]string{1: app, 2: app, 3: app, 4: "", 5: "", 6: "", 7: "", 8: app, 9: "", 10: ""}
	days, unsure := OwnDays(since)
	if got := reposOf(days); !maps.Equal(got, want) {
		t.Fatalf("repositories: %v\nwant %v", got, want)
	}
	day := at.Local().Format(time.DateOnly)
	if want := map[string][]string{day: {unread}}; !maps.EqualFunc(unsure, want, slices.Equal) {
		t.Fatalf("unsure %v, want %v", unsure, want)
	}
	b, err := json.Marshal(days)
	if err != nil {
		t.Fatal(err)
	}
	for _, no := range []string{home, "very-private", "alice", "ghp_", "dir:", "repos/app", "cwd", ".git"} {
		if strings.Contains(string(b), no) {
			t.Errorf("a shared row holds %q", no)
		}
	}

	// the same a moment later, though the agents' own files say nothing more
	os.RemoveAll(filepath.Join(sessions.ClaudeDir(), "projects"))
	os.RemoveAll(grok)
	Append(Record{Time: at.Add(13 * time.Minute), Agent: "claude", Session: "repo-s1", Provider: "anthropic", Model: "claude-opus-5-5", Input: 11, Output: 1, Status: 200})
	days, _ = OwnDays(since)
	if got := reposOf(days); got[8] != app || got[11] != app {
		t.Fatalf("a session's repository was let go: %v", got)
	}
}

// A day put before gets its calls' repositories written into it; one a call
// has stays, whatever can be found now.
func TestReposAreWrittenIntoADay(t *testing.T) {
	reportedHome(t)
	home, _ := os.UserHomeDir()
	at := time.Now().Add(-time.Hour)
	app, late := filepath.Join(home, "app"), filepath.Join(home, "late")
	repotest.Clone(t, app, "https://github.com/acme/app")
	repotest.Unreadable(t, late)
	claudeIn(t, "fill-1", app, at, 1)
	claudeIn(t, "fill-2", late, at, 2)
	row := func(in int, session, repo string) SharedCall {
		return SharedCall{Record: Record{Time: at, Agent: "claude", Session: session, Input: in}, Repo: repo}
	}
	days := func() map[string][]SharedCall {
		return map[string][]SharedCall{
			"d1": {row(1, "fill-1", ""), row(2, "fill-1", "example.com/was/here"), row(3, "gone", "")},
			"d2": {row(4, "fill-2", ""), row(5, "", "")},
		}
	}
	d := days()
	unsure := FillRepos(d, at.Add(-time.Hour))
	want := map[int]string{1: "github.com/acme/app", 2: "example.com/was/here", 3: "", 4: "", 5: ""}
	if got := reposOf(d); !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if want := map[string][]string{"d2": {late}}; !maps.EqualFunc(unsure, want, slices.Equal) {
		t.Fatalf("unsure %v, want %v", unsure, want)
	}
	if got := ReposKnown(unsure); len(got) != 0 {
		t.Fatalf("known already: %v", got)
	}

	repotest.Clone(t, late, "https://github.com/acme/late")
	gitrepo.Rest() // what couldn't be read is asked for again
	if got := ReposKnown(unsure); !slices.Equal(got, []string{"d2"}) {
		t.Fatalf("known now: %v", got)
	}
	if unsure = FillRepos(d, at.Add(-time.Hour)); len(unsure) != 0 || reposOf(d)[4] != "github.com/acme/late" {
		t.Fatalf("got %v, unsure %v", reposOf(d), unsure)
	}
}
