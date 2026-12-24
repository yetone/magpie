package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// tuiHelperHarness is a script harness whose runs in Claude Code's
// interactive mode start a stand-in for magpie's claude-tui-helper: it
// notes each start in started, waits as hold says (a shell command), and
// runs the stand-in Claude Code it was handed.
func tuiHelperHarness(t *testing.T, hold string) (*resumeHarness, string) {
	t.Helper()
	h := newReplyHarness(t, "ok")
	claudeTUIRuns = true
	t.Cleanup(func() { claudeTUIRuns = false })
	started := filepath.Join(t.TempDir(), "started")
	helper := filepath.Join(t.TempDir(), "magpie")
	testenv.Program(t, helper, `#!/bin/sh
[ "$1" = "`+claudetui.Command+`" ] || exit 9
echo start >> '`+started+`'
`+hold+`
shift; claude=$1; shift
exec "$claude" "$@"
`)
	claudeTUIHelper = helper
	t.Cleanup(func() { claudeTUIHelper = "" })
	return h, started
}

func helperStarts(path string) int {
	b, _ := os.ReadFile(path)
	return strings.Count(string(b), "start")
}

// An interactive Claude Code that takes longer than a control request's
// 10s to show its prompt is waited for: the bridge gave the helper 10s to
// answer initialize and ended it as it waited, before it became -p on its
// own (claudetui.ReadyWait, 45s), and every try was answered 502 "Claude
// Code has not answered magpie's initialize request in 10s" (#4504,
// derrors: 2 vCPU, Claude Code in Docker).
func TestClaudeTUISlowStartAnswered(t *testing.T) {
	h, started := tuiHelperHarness(t, "sleep 12")
	h.ask("rules", "hi") // fails the test on anything but 200
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the helper started %d times, want once", n)
	}
}

// A helper that never answers initialize is let go, and the turn fails
// saying the interactive mode didn't start: it is never answered by -p,
// which the plan counts as another client's and which has none of the
// interactive mode's cache (the owner, 11-01). Nothing is marked: the next
// turn tries the interactive mode again.
func TestClaudeTUIHungHelperNeverPrint(t *testing.T) {
	was := tuiInitWait
	tuiInitWait = time.Second
	t.Cleanup(func() { tuiInitWait = was })
	h, started := tuiHelperHarness(t, "exec sleep 600")
	code, msg := h.askCode("rules", "hi")
	if code == 200 || !strings.Contains(msg, "interactive mode didn't start") || !strings.Contains(msg, "never runs it as claude -p") {
		t.Fatalf("%d %s", code, msg)
	}
	if runs := h.runs(); len(runs) != 0 {
		t.Fatalf("a -p Claude Code ran: %v", runs)
	}
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the helper started %d times, want once", n)
	}
	h.askCode("other rules", "hello")
	if n := helperStarts(started); n != 2 {
		t.Fatalf("the helper started %d times, want twice: the next turn didn't try the interactive mode", n)
	}
}

// A caller's folder the user hasn't trusted in their own Claude Code is
// one only they answer for: the interactive mode asked and ended there,
// and the turn was a 502, which a Claude Code client (paseo) asked again
// and again, so the turn hung (lwjef on X). The turn goes in magpie's own
// folder, told the caller's, and that folder is passed over for the
// conversation's next turns rather than asked about again.
//
// The user's answers say the folder is trusted here, so the run goes
// there first (untrustedHere); Claude Code asking all the same is the case
// this test is about.
func TestClaudeTUIUntrustedFolderAnswered(t *testing.T) {
	caller := t.TempDir()
	cwds := filepath.Join(t.TempDir(), "cwds")
	h, started := tuiHelperHarness(t, `if [ "$`+claudetui.TrustEnv+`" != 1 ]; then
  echo "claude-tui: `+claudetui.Untrusted+`, which only its user answers" >&2
  exit 1
fi
pwd >> '`+cwds+`'`)
	h.from = "127.0.0.1:51000"
	trustInProfile(t, h, caller)
	h.ask("Primary working directory: "+caller, "hi") // fails the test on anything but 200
	b, _ := os.ReadFile(cwds)
	ran := strings.Fields(string(b))
	if len(ran) != 1 || evalSymlinks(ran[0]) == evalSymlinks(caller) {
		t.Fatalf("the answered run ran in %q, the caller's folder %s", ran, caller)
	}
	if n := helperStarts(started); n != 2 {
		t.Fatalf("the helper started %d times, want twice: in the caller's folder, then magpie's", n)
	}
	h.ask("Primary working directory: "+caller, "another")
	if n := helperStarts(started); n != 3 {
		t.Fatalf("the helper started %d times, want three: the caller's folder was asked about again", n)
	}
}

// An interactive mode that doesn't come up for what Claude Code waits on
// is the same for a new Claude Code told the whole conversation: the turn
// fails once, saying why. It was tried again, waited out another 45s, and
// was answered 502 after twice that (sowhynot). A Claude Code that ended
// itself before its prompt, as one that can't load the session it was
// told to go on with does, is still tried again told the whole
// conversation.
func TestClaudeTUINoPromptNotTriedAgain(t *testing.T) {
	for _, c := range []struct {
		name, said string
		starts     int
	}{
		{"no prompt", "Claude Code showed no prompt in 45s: nothing on its screen (0 bytes read)", 1},
		{"ended itself", claudetui.EndedEarly + " (exit status 1): No conversation found", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, started := tuiHelperHarness(t, `echo "claude-tui: `+c.said+`" >&2
exit 1`)
			// a conversation no run here has had: replayed from a transcript
			code, msg := h.askCode("rules", "hi", "again", "more")
			if code == 200 || !strings.Contains(msg, c.said) {
				t.Fatalf("%d %s", code, msg)
			}
			if n := helperStarts(started); n != c.starts {
				t.Fatalf("the helper started %d times, want %d", n, c.starts)
			}
			if runs := h.runs(); len(runs) != 0 {
				t.Fatalf("a -p Claude Code ran: %v", runs)
			}
		})
	}
}

// A question Claude Code's interactive mode asked and the helper couldn't
// get answered (the trust question, which Claude Code 2.1.329 asked
// where the helper didn't see it) is asked the same under every account:
// the turn is a 400 no account rests for, and the next account isn't
// asked. It was a 502, and every account waited out its 45s in turn
// before the client had it (@ahz2ygnhjmIJ0E0 on X).
func TestClaudeTUIUnansweredQuestionIsNoAccountsFault(t *testing.T) {
	said := "Claude Code asked whether to trust /work" + claudetui.Unanswered + "45s: Quick safety check ❯ No, exit Yes, I trust this folder"
	h, started := tuiHelperHarness(t, `echo "claude-tui: `+said+`" >&2
exit 1`)
	body := `{"model":"claude-sonnet-5","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`
	var u Usage
	rec := httptest.NewRecorder()
	code, msg := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u)
	if code != 400 || !strings.Contains(msg, said) {
		t.Fatalf("%d %.300s", code, msg)
	}
	if retryable(code, rec.Body.Bytes()) {
		t.Fatalf("the unanswered question is asked of the next account: %s", rec.Body.String())
	}
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the helper started %d times, want once", n)
	}
}

// A claudeTUIErr whose quoted TUI screen mentions a usage limit (such as
// Claude Code's cold-resume dialog saying "Resuming it will use about 6%
// of your 5-hour usage limit.") is not an account out of quota: a 400
// tuiRefusal stays non-retryable, a start failure stays 502 instead of
// becoming 429 in bridgeFailed/streamStatus, and failure() classifies it
// as failOther rather than resting the route as failQuota.
func TestClaudeTUIErrNotMisclassifiedAsQuota(t *testing.T) {
	screen := "Resume this conversation? This conversation has been inactive for 12m and is 314.7k tokens long. " +
		"Resuming it will use about 6% of your 5-hour usage limit. ❯ 1. Resume 2. Start a new conversation"
	t.Run("unanswered dialog stays 400 non-retryable", func(t *testing.T) {
		said := "Claude Code asked whether to resume the conversation" + claudetui.Unanswered + "45s: " + screen
		h, started := tuiHelperHarness(t, `echo "claude-tui: `+said+`" >&2
exit 1`)
		body := `{"model":"claude-sonnet-5","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`
		var u Usage
		rec := httptest.NewRecorder()
		code, msg := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u)
		if code != 400 || !strings.Contains(msg, screen) {
			t.Fatalf("%d %.300s", code, msg)
		}
		if retryable(code, rec.Body.Bytes()) {
			t.Fatalf("the tuiRefusal was treated as retryable: %s", rec.Body.String())
		}
		if why := failure(code, rec.Body.Bytes()); why != failOther {
			t.Fatalf("failure(400) = %q, want %q", why, failOther)
		}
		if n := helperStarts(started); n != 1 {
			t.Fatalf("the helper started %d times, want once", n)
		}
	})
	t.Run("startup failure is 502 and failOther, never 429 or failQuota", func(t *testing.T) {
		msg := claudeTUIErr("Claude Code's interactive mode didn't start: exited before it answered magpie's initialize request (exit status 1): " + screen).Error()
		if code, _ := bridgeFailed("Claude Code", msg, 0); code != 502 {
			t.Fatalf("bridgeFailed = %d, want 502", code)
		}
		if code := streamStatus(msg); code != 502 {
			t.Fatalf("streamStatus = %d, want 502", code)
		}
		for _, status := range []int{200, 400, 429, 502} {
			payload := []byte(`{"type":"error","error":{"type":"api_error","message":"` + msg + `"}}`)
			if why := failure(status, payload); why != failOther {
				t.Fatalf("failure(%d) = %q, want %q", status, why, failOther)
			}
		}
	})
}
