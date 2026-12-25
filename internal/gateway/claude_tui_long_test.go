package gateway

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// longCut is how the interactive mode's helper ends a turn whose long
// message Claude Code recorded short, in the reporter's numbers (ccdcn on
// X, v0.1.6651).
const longCut = claudetui.Unpastable + "Claude Code recorded 372707 of the message's 372795 characters"

// longHarness is a gateway with one Claude account signed in, whose
// interactive Claude Code holds a message with "long" in it for hold (a
// shell command) and then says it was cut short, and answers any other
// "pong", as claude -p does all but one that says "overloaded" (a 529) and,
// after two seconds, one that says "slow". log holds a line for each
// message either was told: "paste" or "print".
func longHarness(t *testing.T, hold string) (s *Server, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	noRests()
	t.Cleanup(noRests)
	quickRetries(t)
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(home, ".claude", ".credentials.json"), mustJSON(map[string]any{"claudeAiOauth": map[string]any{
		"accessToken": "tok", "refreshToken": "r", "expiresAt": time.Now().Add(24 * time.Hour).UnixMilli(), "subscriptionType": "max"}}), 0o600)
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	cut := filepath.Join(dir, "cut")
	os.WriteFile(cut, append(mustJSON(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": longCut}), '\n'), 0o600)
	testenv.Program(t, filepath.Join(dir, "claude"), `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"oauth_token","apiProvider":"firstParty"}'; exit 0; fi
echo '{"type":"system","subtype":"init","session_id":"s'$$'"}'
while read -r line; do
  case $line in *'"type":"control_request"'*)
    id=$(printf '%s' "$line" | sed 's/.*"request_id":"\([^"]*\)".*/\1/')
    echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$id'"}}'
    continue ;;
  esac
  if [ -n "$MG_TEST_TUI" ]; then
    echo paste >> '`+log+`'
    case $line in *long*)
      `+hold+`
      cat '`+cut+`'
      exit 1 ;;
    esac
  else
    echo print >> '`+log+`'
    case $line in *slow*) sleep 2 ;; esac
    case $line in *overloaded*)
      echo '{"type":"result","subtype":"success","is_error":true,"api_error_status":529,"result":"API Error: 529 overloaded"}'
      exit 1 ;;
    esac
  fi
  echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}}'
  echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}'
  echo '{"type":"stream_event","event":{"type":"message_stop"}}'
  echo '{"type":"result","subtype":"success","is_error":false,"result":"pong"}'
done
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	claudeTUIRuns = true
	t.Cleanup(func() { claudeTUIRuns = false })
	helper := filepath.Join(t.TempDir(), "magpie")
	testenv.Program(t, helper, `#!/bin/sh
[ "$1" = "`+claudetui.Command+`" ] || exit 9
shift; claude=$1; shift
MG_TEST_TUI=1 exec "$claude" "$@"
`)
	claudeTUIHelper = helper
	t.Cleanup(func() { claudeTUIHelper = "" })
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	t.Cleanup(readingsOwned(t))
	s = New()
	t.Cleanup(s.subscription.abortAll)
	return s, log
}

// longTold is what the harness's Claude Codes were told since it was last
// asked, in order.
func longTold(log string) string {
	b, _ := os.ReadFile(log)
	os.Remove(log)
	return strings.Join(strings.Fields(string(b)), ",")
}

// earlyKeepalives has magpie tell a waiting client the reply is on its way
// at once, not after a minute.
func earlyKeepalives(t *testing.T) {
	t.Helper()
	heard, every := bridgeHeardAfter, keepaliveEvery
	bridgeHeardAfter, keepaliveEvery = 50*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { bridgeHeardAfter, keepaliveEvery = heard, every })
}

// longAsks are a conversation's first turn, its message one the interactive
// mode doesn't take, as each API's client streams it, and the event its
// reply starts with.
func longAsks(model, said string) []struct{ name, path, body, start string } {
	return []struct{ name, path, body, start string }{
		{"messages", "/v1/messages", `{"model":"` + model + `","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"` + said + `"}]}`, `"type":"message_start"`},
		{"chat", "/v1/chat/completions", `{"model":"` + model + `","stream":true,"messages":[{"role":"user","content":"` + said + `"}]}`, ""},
		{"responses", "/v1/responses", `{"model":"` + model + `","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"` + said + `"}]}]}`, `"type":"response.created"`},
	}
}

// answeredLong fails t on anything but one whole reply, "pong", with
// nothing of the interactive mode's refusal in it.
func answeredLong(t *testing.T, code int, body, start string) {
	t.Helper()
	if code != 200 || !strings.Contains(body, "pong") || strings.Contains(body, claudetui.Unpastable) || strings.Contains(body, "error") && !strings.Contains(body, `"error":null`) {
		t.Fatalf("%d %.800s", code, body)
	}
	if start != "" && strings.Count(body, start) != 1 {
		t.Fatalf("the reply starts %d times, want once: %.800s", strings.Count(body, start), body)
	}
}

// A long message the interactive mode doesn't take is pasted once and told
// to claude -p once, in the stream its client has open: magpie had sent
// that the reply's start and keepalives while Claude Code was still at the
// paste (keepBridgeHeard), so the refusal went out in the stream, read as a
// 502 that passes, and the same account was asked again, the message pasted
// again each time: four times, 374 seconds, its client gone at 300 (ccdcn
// on X). Sent again, it isn't pasted at all.
func TestLongMessageIsPastedOnce(t *testing.T) {
	for _, ask := range longAsks("claude/claude-sonnet-5", "a long one") {
		t.Run(ask.name, func(t *testing.T) {
			earlyKeepalives(t)
			logs := keepLog(t)
			s, log := longHarness(t, "sleep 0.4")
			code, body := sendTo(s, ask.path, ask.body)
			told := longTold(log)
			if told != "paste,print" {
				t.Fatalf("Claude Code was told %q, want one paste, then claude -p once: %d %.500s", told, code, body)
			}
			answeredLong(t, code, body, ask.start)
			if r := lastRoute(s); len(r.Tries) != 1 || r.Tries[0].Status != 200 {
				t.Fatalf("tries: %+v", r.Tries)
			}
			if l := logs.String(); strings.Count(l, "asked again as claude -p, which the plan counts") != 1 || !strings.Contains(l, "372707 of the message's 372795") {
				t.Fatalf("the log doesn't say why claude -p answered:\n%s", l)
			}
			code, body = sendTo(s, ask.path, ask.body)
			if told := longTold(log); told != "print" {
				t.Fatalf("sent again, Claude Code was told %q, want claude -p alone", told)
			}
			answeredLong(t, code, body, ask.start)
			if l := logs.String(); !strings.Contains(l, "Claude Code's interactive mode here didn't take this message") {
				t.Fatalf("the log doesn't say why it ran as claude -p:\n%s", l)
			}
		})
	}
	// before the client has heard anything, and for one that isn't
	// streamed, it is as it was: one paste, then claude -p
	stream := longAsks("claude/claude-sonnet-5", "a long one")[0]
	for name, body := range map[string]string{"stream": stream.body, "whole": strings.Replace(stream.body, `"stream":true,`, "", 1)} {
		t.Run("at once/"+name, func(t *testing.T) {
			s, log := longHarness(t, ":")
			code, body := sendTo(s, stream.path, body)
			if told := longTold(log); told != "paste,print" {
				t.Fatalf("Claude Code was told %q: %d %.500s", told, code, body)
			}
			answeredLong(t, code, body, "")
		})
	}
}

// claude -p failing too, in the stream the client has open, is that
// request's end on the account: its failure is told once, and the 529 it
// says isn't one the same account is asked again for. Another member of
// the group still answers in the same stream.
func TestLongMessageClaudePrintFailsToo(t *testing.T) {
	for _, ask := range longAsks("claude/claude-sonnet-5", "a long one, overloaded") {
		t.Run(ask.name, func(t *testing.T) {
			earlyKeepalives(t)
			s, log := longHarness(t, "sleep 0.4")
			code, body := sendTo(s, ask.path, ask.body)
			if told := longTold(log); told != "paste,print" {
				t.Fatalf("Claude Code was told %q, want one paste, then claude -p once: %d %.500s", told, code, body)
			}
			if n := strings.Count(body, "529 overloaded"); n < 1 || strings.Contains(body, claudetui.Unpastable) || ask.start != "" && strings.Count(body, ask.start) != 1 {
				t.Fatalf("%d %.800s", code, body)
			}
			if ask.name == "messages" && strings.Count(body, "event: error") != 1 {
				t.Fatalf("the failure isn't told once: %.800s", body)
			}
			r := lastRoute(s)
			if len(r.Tries) != 1 || r.Tries[0].Status == 200 {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
	t.Run("group", func(t *testing.T) {
		earlyKeepalives(t)
		s, log := longHarness(t, "sleep 0.4")
		asked := 0
		serveOn(t, "b", "kb", []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			asked++
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, `data: {"id":"x","choices":[{"index":0,"delta":{"role":"assistant","content":"pong from b"}}]}`+"\n\n"+
				`data: {"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		}))
		if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"claude/claude-sonnet-5", "b/m"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
		ask := longAsks("group/g", "a long one, overloaded")[0]
		code, body := sendTo(s, ask.path, ask.body)
		if told := longTold(log); told != "paste,print" || asked != 1 {
			t.Fatalf("Claude Code was told %q, the other member asked %d times: %d %.500s", told, asked, code, body)
		}
		if code != 200 || !strings.Contains(body, "pong from b") || strings.Contains(body, "overloaded") {
			t.Fatalf("%d %.800s", code, body)
		}
	})
}

// A conversation whose message the interactive mode didn't take isn't
// pasted it again: not on its next turn, with the claude -p run that
// answered it gone, and not when its client left while claude -p was
// answering. An edited or shortened message, another conversation, another
// Claude Code and one refused long ago are pasted.
func TestLongMessageRemembered(t *testing.T) {
	const ask = `{"role":"user","content":"a long  one"}`
	next := func(msgs string) string {
		return `{"model":"claude/claude-sonnet-5","max_tokens":50,"messages":[` + msgs + `]}`
	}
	s, log := longHarness(t, ":")
	refuse := func(t *testing.T) {
		t.Helper()
		s.subscription.abortAll()
		s.subscription.refused = refusedMessages{}
		if code, body := sendTo(s, "/v1/messages", next(ask)); code != 200 || !strings.Contains(body, "pong") {
			t.Fatalf("%d %.500s", code, body)
		}
		if told := longTold(log); told != "paste,print" {
			t.Fatalf("Claude Code was told %q", told)
		}
		s.subscription.abortAll()
	}
	kept := func(change func(*refusedText)) {
		for k, v := range s.subscription.refused.m {
			change(&v)
			s.subscription.refused.m[k] = v
		}
	}
	const pong = `,{"role":"assistant","content":"pong"},`
	for _, c := range []struct {
		name, msgs, told string
		first            func()
	}{
		{"sent again", ask, "print", nil},
		{"next turn", ask + pong + `{"role":"user","content":"go on"}`, "print", nil},
		{"go on, with no reply between", ask + `,{"role":"user","content":"go on"}`, "print", nil},
		{"edited", `{"role":"user","content":"a long  one!"}`, "paste,print", nil},
		{"shortened", `{"role":"user","content":"a long"}`, "paste,print", nil},
		{"spaced otherwise", `{"role":"user","content":"a long one"}`, "paste,print", nil},
		{"after another turn", `{"role":"user","content":"hi"}` + pong + ask, "paste,print", nil},
		{"another conversation", `{"role":"user","content":"a short one"}`, "paste", nil},
		{"refused long ago", ask, "paste,print", func() {
			kept(func(m *refusedText) { m.at = time.Now().Add(-unpastedFor) })
		}},
		{"by another Claude Code", ask, "paste,print", func() {
			kept(func(m *refusedText) { m.by = "/another/claude" })
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			refuse(t)
			if c.first != nil {
				c.first()
			}
			code, body := sendTo(s, "/v1/messages", next(c.msgs))
			if told := longTold(log); told != c.told {
				t.Fatalf("Claude Code was told %q, want %q", told, c.told)
			}
			answeredLong(t, code, body, "")
		})
	}
	// Responses joins what the user says in a row into one message
	// (mergeTurns): the one refused is still in it
	t.Run("go on, joined to it", func(t *testing.T) {
		refuse(t)
		code, body := sendTo(s, "/v1/responses", `{"model":"claude/claude-sonnet-5","input":[`+ask+`,{"role":"user","content":"go on"}]}`)
		if told := longTold(log); told != "print" {
			t.Fatalf("Claude Code was told %q, want claude -p alone", told)
		}
		answeredLong(t, code, body, "")
	})
	t.Run("client gone", func(t *testing.T) {
		s.subscription.abortAll()
		s.subscription.refused = refusedMessages{}
		slow := next(`{"role":"user","content":"a long one, slow"}`)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			for ctx.Err() == nil {
				if b, _ := os.ReadFile(log); strings.Contains(string(b), "print") {
					cancel()
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		s.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", strings.NewReader(slow)).WithContext(ctx))
		if told := longTold(log); told != "paste,print" {
			t.Fatalf("Claude Code was told %q", told)
		}
		code, body := sendTo(s, "/v1/messages", slow)
		if told := longTold(log); strings.Contains(told, "paste") {
			t.Fatalf("Claude Code was told %q, want claude -p alone", told)
		}
		answeredLong(t, code, body, "")
	})
}

// A long message in a conversation that already has its interactive run is
// pasted into that once and told to claude -p, whatever the request was
// marked for before it: an image earlier in the conversation, on a machine
// whose interactive mode didn't take one since.
func TestLongMessageInARunThatWaits(t *testing.T) {
	for _, image := range []bool{false, true} {
		t.Run(fmt.Sprint("image ", image), func(t *testing.T) {
			s, log := longHarness(t, ":")
			first := `{"role":"user","content":"hi"}`
			if image {
				first = `{"role":"user","content":` + imageParts + `}`
			}
			ask := func(msgs string) (int, string) {
				// a one-shot request's run isn't kept waiting
				return sendTo(s, "/v1/messages", `{"model":"claude/claude-sonnet-5","max_tokens":50,"system":"rules","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[`+msgs+`]}`)
			}
			code, body := ask(first)
			answeredLong(t, code, body, "")
			if told := longTold(log); told != "paste" {
				t.Fatalf("Claude Code was told %q", told)
			}
			if image {
				s.subscription.unpasted.Store(time.Now().UnixNano())
			}
			code, body = ask(first + `,{"role":"assistant","content":"pong"},{"role":"user","content":"a long one"}`)
			if told := longTold(log); told != "paste,print" {
				t.Fatalf("Claude Code was told %q, want one paste, then claude -p: %d %.500s", told, code, body)
			}
			answeredLong(t, code, body, "")
			if image {
				return
			}
			// another run of the same start, waiting, isn't told it
			ask(first)
			code, body = ask(first + `,{"role":"assistant","content":"pong"},{"role":"user","content":"a long one"}`)
			if told := longTold(log); told != "paste,print" {
				t.Fatalf("Claude Code was told %q, want the first turn's paste, then claude -p alone", told)
			}
			answeredLong(t, code, body, "")
		})
	}
}

// Once anything of the reply, or of what its agent did, went into the
// stream, the turn isn't asked again; the refusal is told once, as the 400
// it is, not a 502 the account is asked again for.
func TestLongMessageNotAskedAgainOnceSpoken(t *testing.T) {
	claudeTUIRuns = true
	t.Cleanup(func() { claudeTUIRuns = false })
	for name, said := range map[string]*Event{
		"nothing":   nil,
		"usage":     {Kind: KUsage, Usage: Usage{Input: 1}},
		"text":      {Kind: KText, Text: "words"},
		"thinking":  {Kind: KThink, Text: "words"},
		"tool call": {Kind: KToolStart, ID: "t1", Name: "read"},
	} {
		t.Run(name, func(t *testing.T) {
			events := make(chan Event, 4)
			events <- Event{Kind: KStart}
			events <- Event{Kind: KAlive}
			if said != nil {
				events <- *said
			}
			events <- Event{Kind: KError, Text: longCut}
			close(events)
			rec := httptest.NewRecorder()
			var u Usage
			hw := newHoldWriter(rec, false)
			req := &Request{Model: "claude-sonnet-5", Stream: true, interactive: true}
			code, msg := relayFailing(hw, httptest.NewRequest("POST", "/v1/messages", nil), provider.Anthropic, "Claude Code",
				req, events, &u, func(int, string) {}, nil, func(string, string, bool) {})
			hw.release()
			body := rec.Body.String()
			if again := said == nil || said.Kind == KUsage; again {
				if code != redoAsPrint || req.begun == nil || strings.Contains(body, claudetui.Unpastable) || !askedInFull(hw.header) {
					t.Fatalf("not asked again in its stream: %d %.300s %.500s", code, msg, body)
				}
				return
			}
			if code == redoAsPrint || strings.Count(body, claudetui.Unpastable) != 1 {
				t.Fatalf("%d %.300s %.500s", code, msg, body)
			}
			if n := failedNamed(hw.header, namedStatus([]byte(msg))); n != 400 || retryable(n, []byte(msg)) {
				t.Fatalf("status %d of %q", n, msg)
			}
		})
	}
}

// What is kept of a refused message is let go after unpastedFor, and there
// are never more than refusedMost.
func TestRefusedMessagesAreBounded(t *testing.T) {
	var r refusedMessages
	mark := func(i int) (m messageMark) {
		m.all = sha256.Sum256([]byte(fmt.Sprint(i)))
		return m
	}
	for i := range refusedMost {
		r.add(mark(i), "claude")
		if i < 3 {
			v := r.m[mark(i).all]
			v.at = time.Now().Add(-time.Hour * time.Duration(3-i))
			r.m[mark(i).all] = v
		}
	}
	r.add(mark(refusedMost), "claude")
	if _, oldest := r.m[mark(0).all]; oldest || len(r.m) != refusedMost {
		t.Fatalf("%d kept, the oldest among them: %v", len(r.m), oldest)
	}
	for k, v := range r.m {
		v.at = time.Now().Add(-unpastedFor)
		r.m[k] = v
	}
	r.add(mark(0), "claude")
	if len(r.m) != 1 {
		t.Fatalf("%d kept, want the new one alone", len(r.m))
	}
}
