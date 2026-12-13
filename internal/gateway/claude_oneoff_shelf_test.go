package gateway

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// connect_kai on X (#10046): a conversation through the Claude
// subscription whose first reply called no tool, its client offering
// none, had its first follow-up written to the cache whole (0 read, 10,930
// written of about 11k), on the Anthropic and the OpenAI-compatible routes
// alike, where a reply that called a tool went on with its result reading
// all of it (11,304 read, 92 written). The first request was a one-off
// ask to the bridge — a lone message and no tools, as an agent's title is
// asked — and its Claude Code was let go after the reply with its
// session, so the follow-up's run was told the conversation anew: as one
// message (claude -p), or from a transcript magpie wrote of it (the
// interactive mode), neither of them what the first run had sent. Its
// session is kept now, and the follow-up resumes it: what Claude Code
// sends Anthropic begins with the very lines the first run wrote, the
// prefix the cache has, and the run is told the new message alone.
func TestClaudeFollowUpOfAOneOffFirstTurnGoesOnFromItsSession(t *testing.T) {
	for _, mode := range []string{"print", "interactive"} {
		for _, route := range []string{"/v1/messages", "/v1/chat/completions"} {
			t.Run(mode+route, func(t *testing.T) {
				h := newPrefixHarness(t)
				if mode == "interactive" {
					h.interactive()
				}
				post := func(messages string) string {
					t.Helper()
					body := `{"model":"group/orchestrator","max_tokens":1000,"stream":true,"system":"be brief","messages":` + messages + `}`
					if route == "/v1/chat/completions" {
						body = `{"model":"group/orchestrator","max_tokens":1000,"stream":true,"messages":[` + rmsg("system", "be brief") + `,` + strings.TrimPrefix(messages, "[") + `}`
					}
					res, err := http.Post(h.srv.URL+route, "application/json", strings.NewReader(body))
					if err != nil {
						t.Fatal(err)
					}
					defer res.Body.Close()
					b, _ := io.ReadAll(res.Body)
					if res.StatusCode != 200 {
						t.Fatalf("%d %.600s", res.StatusCode, b)
					}
					answer := prefixAnswer.FindString(string(b))
					if answer == "" {
						t.Fatalf("no answer: %.600s", b)
					}
					return answer
				}
				long := strings.Repeat("the conversation's long first prompt. ", 300)
				first := post(`[` + rmsg("user", long) + `]`)
				pid := prefixAnswer.FindStringSubmatch(first)[1]
				// the lines the first run wrote, as Claude Code sends them
				// on: what the cache has of the conversation. The
				// interactive mode's reply ends with the stream, before
				// Claude Code has written the reply's line, so the lines
				// are read once it is there (CI's race job read the
				// session with the user's line alone)
				cached := h.sessionBytes("s" + pid)
				for wait := time.Now().Add(30 * time.Second); !strings.Contains(cached, `"uuid":"a`+pid+`-1"`) && time.Now().Before(wait); {
					time.Sleep(10 * time.Millisecond)
					cached = h.sessionBytes("s" + pid)
				}
				if !strings.Contains(cached, `"uuid":"a`+pid+`-1"`) {
					t.Fatalf("the first run's session was let go with its run (%q): its next turn can only be told the conversation anew, a prefix the cache has never seen", cached)
				}

				second := post(`[` + rmsg("user", long) + `,` + rmsg("assistant", first) + `,` + rmsg("user", "and now?") + `]`)
				m := prefixAnswer.FindStringSubmatch(second)
				log := h.log(m[1])
				resumed := regexp.MustCompile(`--resume (\S+)`).FindStringSubmatch(log)
				if resumed == nil {
					t.Fatalf("the follow-up's Claude Code was told the conversation anew, its prefix one the cache has never seen (answered %q):\n%s", second, log)
				}
				got := h.sessionBytes(resumed[1])
				if !strings.HasPrefix(got, cached) {
					t.Fatalf("the follow-up went on from a session that doesn't begin with the first run's lines, so Claude Code sent a prefix the cache has never seen:\nfirst run's %d bytes:\n%s\nresumed %s:\n%s", len(cached), cached, resumed[1], got)
				}
				if had, _ := strconv.Atoi(m[2]); had != strings.Count(cached, "\n") {
					t.Errorf("the follow-up's run had %d lines as it started, want the first run's %d", had, strings.Count(cached, "\n"))
				}
				told := log[strings.Index(log, "\ntold "):]
				if !strings.Contains(told, "and now?") || strings.Contains(told, "long first prompt") {
					t.Fatalf("the follow-up's run was told more than the new message:\n%s", told)
				}
			})
		}
	}
}

// A run's first message alone, with no tools, may be a one-off ask that
// is never followed (an agent's title, Claude Code's auto mode
// classifier): each one's session kept for a follow-up holds a place on
// the shelf, so they hold oneOffShelfMost at most, and never push out a
// conversation's saved session.
func TestClaudeOneOffSessionsKeepConversationsOnTheShelf(t *testing.T) {
	b := &subscriptionBridge{shelf: map[string]*savedSession{}}
	dir, base, n := t.TempDir(), time.Now(), 0
	add := func(key string, oneOff bool) {
		n++
		s := &savedSession{session: key, sessions: []string{dir}, key: key, oneOff: oneOff, at: base.Add(time.Duration(n) * time.Millisecond)}
		b.mu.Lock()
		b.shelf[key] = s
		b.shelfTimer(s)
		b.trimShelf()
		b.mu.Unlock()
	}
	for i := range shelfMost - 1 {
		add("conv"+strconv.Itoa(i), false)
	}
	for i := range 3 * oneOffShelfMost {
		add("title"+strconv.Itoa(i), true)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	convs, oneOffs := 0, 0
	for k, s := range b.shelf {
		if s.oneOff {
			oneOffs++
			if n, _ := strconv.Atoi(strings.TrimPrefix(k, "title")); n < 2*oneOffShelfMost {
				t.Errorf("an older one-off ask's session %s was kept over a newer one", k)
			}
		} else {
			convs++
		}
	}
	if convs != shelfMost-1 {
		t.Errorf("one-off asks pushed out conversations' sessions: %d of %d left", convs, shelfMost-1)
	}
	if oneOffs > oneOffShelfMost || len(b.shelf) > shelfMost {
		t.Errorf("the shelf holds %d one-off sessions and %d in all, want %d and %d at most", oneOffs, len(b.shelf), oneOffShelfMost, shelfMost)
	}
	for _, s := range b.shelf {
		s.timer.Stop()
	}
}

// sessionBytes is the session file sid, wherever the runs' Claude Code
// keeps it; "" when there is none.
func (h *prefixHarness) sessionBytes(sid string) string {
	h.t.Helper()
	var got string
	filepath.WalkDir(filepath.Join(h.config, "projects"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == sid+".jsonl" {
			b, _ := os.ReadFile(path)
			got = string(b)
		}
		return nil
	})
	return got
}
