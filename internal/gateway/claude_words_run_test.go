package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/testenv"
)

// A run is told the caller's words as text in its first message, in a later
// one and in one queued beside tool results: in -p by its settings where
// its Claude Code keeps to them, else by the words, and one that begins with
// a slash after a space. The interactive mode never has the rule, which would
// refuse the images it pastes, nor the space.
func TestClaudeRunToldTextOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	there := filepath.Join(wordsDir(t), "notes.txt")
	for _, c := range []struct {
		name, version string
		tui, rule     bool
	}{
		{"print", textRuleFrom, false, true},
		{"print, an older one", "2.1.200", false, false},
		{"print, version unknown", "", false, false},
		{"interactive", textRuleFrom, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "said")
			testenv.Program(t, filepath.Join(dir, "claude"), `#!/bin/sh
printf '%s\n' "$@" > '`+dir+`/args'
while read -r line; do
  case "$line" in
  *control_request*)
    id=$(printf '%s' "$line" | sed 's/.*"request_id":"\([^"]*\)".*/\1/')
    echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$id'"}}'
    continue;;
  esac
  printf '%s\n' "$line" >> '`+log+`'
  echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}}'
  echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
  echo '{"type":"stream_event","event":{"type":"message_stop"}}'
  echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
done
`)
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			runsEndWithTest(t, dir)
			version := claudeCodeVersion
			t.Cleanup(func() { claudeCodeVersion = version })
			claudeCodeVersion = func(string) string { return c.version }
			if c.tui {
				claudeTUIRuns = true
				t.Cleanup(func() { claudeTUIRuns = false })
				claudeTUIHelper = filepath.Join(t.TempDir(), "magpie")
				t.Cleanup(func() { claudeTUIHelper = "" })
				testenv.Program(t, claudeTUIHelper, "#!/bin/sh\n[ \"$1\" = \""+claudetui.Command+"\" ] || exit 9\nshift; claude=$1; shift\nexec \"$claude\" \"$@\"\n")
			}
			s := New()
			t.Cleanup(s.subscription.abortAll)
			p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}
			ask := func(msgs ...any) {
				t.Helper()
				body, _ := json.Marshal(map[string]any{"model": "claude-sonnet-5", "max_tokens": 100, "system": "be brief",
					"tools":    []any{map[string]any{"name": "read", "input_schema": map[string]any{"type": "object"}}},
					"messages": msgs})
				rec := httptest.NewRecorder()
				var u Usage
				if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(string(body))), provider.Anthropic, p, "claude-sonnet-5", body, &u); code != 200 {
					t.Fatalf("%d %s", code, msg)
				}
			}
			msg := func(role, text string) any { return map[string]any{"role": role, "content": text} }
			first := "/first @" + there + " with @types/node, @\"text\", a@b.example and @agent-Plan"
			later := "/later @" + there + ", @agent-Plan and @Component()"
			ask(msg("user", first))
			ask(msg("user", first), msg("assistant", "pong"), msg("user", later))

			want := func(s string) string {
				s = strings.ReplaceAll(s, "@agent-", "@ agent-")
				if !c.tui {
					s = " " + s
				}
				if c.rule {
					return s
				}
				if c.version != textRuleFrom {
					s = strings.ReplaceAll(s, `@"`, `@ "`)
				}
				return strings.ReplaceAll(s, "@"+there, "@ "+there)
			}
			said, _ := os.ReadFile(log)
			lines := strings.Split(strings.TrimSpace(string(said)), "\n")
			if len(lines) != 2 {
				t.Fatalf("told %d messages, not one for each turn:\n%s", len(lines), said)
			}
			for i, w := range []string{want(first), want(later)} {
				b, _ := json.Marshal(w)
				if !strings.Contains(lines[i], `"text":`+strings.TrimSuffix(string(b), `"`)) {
					t.Errorf("message %d is %s\nwant in it %q", i+1, lines[i], w)
				}
			}
			args, _ := os.ReadFile(filepath.Join(dir, "args"))
			if got := strings.Contains(string(args), `"deny":["`+textOnlyRule+`"]`); got != c.rule {
				t.Errorf("the rule in the settings: %v\n%s", got, args)
			}
			if got := slices.Contains(strings.Split(string(args), "\n"), wordsOnlyFlag); got != (c.version == textRuleFrom) {
				t.Errorf("started with %s: %v\n%s", wordsOnlyFlag, got, args)
			}

			// the words sent beside tool results
			var run *subscriptionRun
			s.subscription.mu.Lock()
			for _, r := range s.subscription.runs {
				run = r
			}
			s.subscription.mu.Unlock()
			if run == nil {
				t.Fatal("the conversation's run wasn't kept")
			}
			r, w := io.Pipe()
			beside := &subscriptionRun{stdin: w, words: run.words}
			got := make(chan string, 1)
			go func() {
				b := make([]byte, 64<<10)
				n, _ := r.Read(b)
				got <- string(b[:n])
				r.Close()
				// Claude Code says it queued them
				beside.mu.Lock()
				defer beside.mu.Unlock()
				for id, in := range beside.queued {
					in <- ""
					delete(beside.queued, id)
				}
			}()
			if err := beside.queue(t.Context(), "/beside @agent-Plan and @"+there, nil); err != nil {
				t.Fatal(err)
			}
			words := want("/beside @agent-Plan and @" + there)
			if !c.tui {
				words = "[user message]\n" + words[1:] // it would keep one for the next turn
			}
			b, _ := json.Marshal(words)
			if line := <-got; !strings.Contains(line, string(b)) {
				t.Errorf("queued %s\nwant in it %s", line, b)
			}
		})
	}
}

// A -p run that goes on from its session is told a message that begins with
// a slash as the turns before it were, after one space, and the session has
// those as they were told: the conversation the model reads stays the same.
func TestClaudeRunToldSlashFirst(t *testing.T) {
	h := newResumeHarness(t)
	h.ask("rules", "/a one")
	h.ask("rules", "/a one", "/b two")
	h.ask("rules", "/a one", "/b two", "no /c")
	runs := h.runs()
	if len(runs) != 1 {
		t.Fatalf("%d runs, not the conversation's one", len(runs))
	}
	in := func(what, lines string, want ...string) {
		t.Helper()
		if n := strings.Count(lines, "\n"); n != len(want) {
			t.Fatalf("%s: told %d messages, want %d:\n%s", what, n, len(want), lines)
		}
		i := 0
		for l := range strings.Lines(lines) {
			if !strings.Contains(l, `"text":"`+want[i]) {
				t.Errorf("%s: told %swant in it %q", what, l, want[i])
			}
			i++
		}
	}
	var sid string
	for pid := range runs {
		sid = "s" + pid
	}
	// the session's file has each message as the run was told it
	session := func() string {
		t.Helper()
		kept, _ := filepath.Glob(filepath.Join(h.config, "projects", "*", sid+".jsonl"))
		if len(kept) != 1 {
			t.Fatalf("sessions %v", kept)
		}
		b, _ := os.ReadFile(kept[0])
		return string(b)
	}
	in("the run", session(), " /a one", " /b two", "no /c")

	for i := range idleMost {
		h.ask(fmt.Sprintf("rules %d", i), "x")
	}
	eventually(t, "the run still going", func() bool { return len(h.s.subscription.idle) == idleMost })
	before := h.runs()
	h.ask("rules", "/a one", "/b two", "no /c", "/d four")
	for pid, log := range h.runs() {
		if _, ok := before[pid]; !ok && !strings.Contains(log, "--resume "+sid) {
			t.Errorf("a new run, not on its session:\n%s", log)
		}
	}
	in("the resumed run", session(), " /a one", " /b two", "no /c", " /d four")
}

// A run in the folder its caller named: a name of that folder's is text,
// and a name it hasn't is as the caller wrote it. A caller on another
// computer is told its own folder, and its words are as it wrote them.
func TestClaudeRunTextInTheCallersFolder(t *testing.T) {
	for from, want := range map[string]string{
		"127.0.0.1:9": "see @ .git, @types/node, @Component and @ /gone, not a@b.example",
		"192.0.2.7:9": "see @.git, @types/node, @Component and @ /gone, not a@b.example",
	} {
		dirs, own, _, _, told := claudeWorkDirsBody(t, from, nil, func(home string) string {
			rules, _ := json.Marshal("Working directory: " + home)
			return `{"model":"claude-sonnet-5","max_tokens":100,"system":` + string(rules) + `,"messages":[{"role":"user","content":"see @.git, @types/node, @Component and @/gone, not a@b.example"}]}`
		})
		if here := from == "127.0.0.1:9"; len(dirs) == 0 || (dirs[0] != own) != here {
			t.Fatalf("%q: ran in %v, magpie's folder %s, want the caller's: %v", from, dirs, own, here)
		}
		if !strings.Contains(told, want) {
			t.Errorf("%q: told %s\nwant in it %q", from, told, want)
		}
	}
}

// A comment's words, and the page's own, are text to whichever agent the
// comment is sent to.
func TestSentCommentIsText(t *testing.T) {
	helpSays(t, allFlags)
	featuresSay(t, codexOff)
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start })
	SendStart = nil
	dir := wordsDir(t)
	sendLook = func(string) string { return filepath.Join(dir, "bin", "agent") }
	sendSessions = func() []sessions.Session { return nil }
	for _, agent := range sendAgents {
		t.Run(agent, func(t *testing.T) {
			var got string
			sendRun = func(_ context.Context, _, stdin string, _ []string, _ string, _ ...string) ([]byte, []byte, error) {
				got = stdin
				return nil, nil, fmt.Errorf("enough")
			}
			a := &artifact.Artifact{ID: "01HZZZZZZZZZZZZZZZZZZZZZZZ", Title: "Page"}
			runs := filepath.Join(artifact.Dir(), ".runs", a.ID) // where it runs
			if err := os.MkdirAll(runs, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(runs, "notes.txt"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			th := artifact.Thread{ID: "t1", Comments: []artifact.Comment{{Text: "as in @" + filepath.Join(dir, "notes.txt") + ", @notes.txt, @gone.txt, not a@b.example"}}}
			_, _ = sendAgent(context.Background(), a, th, agent)
			var line struct{ Message struct{ Content string } } // agy's is a JSON line
			if json.Unmarshal([]byte(got), &line) == nil {
				got = line.Message.Content
			}
			if !strings.Contains(got, "as in @ "+dir) || !strings.Contains(got, ", @ notes.txt, @gone.txt, not a@b.example") {
				t.Errorf("sent %q", got)
			}
		})
	}
}
