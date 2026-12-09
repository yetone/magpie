package gateway

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/provider"
)

// tuiUnpastedResult is what the interactive mode's helper answers a turn
// whose image Claude Code left as words (ok123now on X: Windows 10 LTSC
// 21H2, a 64x64 PNG). Its path has no backslash: macOS's sh echoes one
// as an escape.
var tuiUnpastedResult = `{"type":"result","subtype":"error_during_execution","is_error":true,"result":"` +
	claudetui.Unpastable + claudetui.ImageNotTaken + `: > C:/Users/me/AppData/Local/Temp/image-1.png"}`

// unpastedHarness is tuiThirdPartyHarness whose interactive Claude Code
// fails every turn as one whose image it didn't take.
func unpastedHarness(t *testing.T) (*resumeHarness, string) {
	t.Helper()
	tuiThirdPartyText = strings.ReplaceAll(tuiUnpastedResult, "'", `'"'"'`)
	t.Cleanup(func() { tuiThirdPartyText = tuiThirdPartyRefusal })
	return tuiThirdPartyHarness(t, "", "")
}

// imageParts is a user message's content: one PNG and a question.
var imageParts = `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` +
	base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nred")) + `"}},{"type":"text","text":"what colour?"}]`

// askImage asks h's Claude subscription a first turn with one PNG, or
// with text alone.
func askImage(t *testing.T, h *resumeHarness, image, stream bool) (int, string, string, Usage) {
	t.Helper()
	content := `"what is it?"`
	if image {
		content = imageParts
	}
	s := ""
	if stream {
		s = `"stream":true,`
	}
	body := `{"model":"claude-sonnet-5","max_tokens":100,` + s + `"messages":[{"role":"user","content":` + content + `}]}`
	rec := httptest.NewRecorder()
	var u Usage
	code, msg := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u)
	return code, msg, rec.Body.String(), u
}

// An image turn the interactive mode didn't take, nothing of its reply
// said, is asked again once as claude -p, which is sent the image, and the
// client has its answer (ok123now on X). Before, it had a 502, asked
// again, and had it again, and the conversation went no further.
func TestClaudeTUIUnpastedImageRedoneAsPrint(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "whole", true: "stream"}[stream], func(t *testing.T) {
			h, started := unpastedHarness(t)
			code, msg, body, u := askImage(t, h, true, stream)
			if code != 200 || !strings.Contains(body, "ok") || strings.Contains(body, claudetui.Unpastable) || u.ErrType != "" {
				t.Fatalf("%d %.300s %.400s %q", code, msg, body, u.ErrType)
			}
			if n := helperStarts(started); n != 1 {
				t.Fatalf("the interactive mode started %d times, want once", n)
			}
			runs := h.runs()
			if len(runs) != 2 {
				t.Fatalf("%d runs, want two: the interactive mode's, then claude -p", len(runs))
			}
			sent := 0
			for _, log := range runs {
				if strings.Contains(log, `"type":"image"`) {
					sent++
				}
			}
			// the interactive mode's fake logs nothing of what it was told
			if sent != 1 {
				t.Fatalf("the image went to %d runs, want claude -p's: %v", sent, runs)
			}
		})
	}
}

// Once this machine's interactive Claude Code didn't take an image, the
// next turns with images, of any conversation, run as claude -p from the
// start; a turn of text alone is still the interactive mode's.
func TestClaudeTUIUnpastedImagesRunAsPrint(t *testing.T) {
	h, started := unpastedHarness(t)
	if code, msg, body, _ := askImage(t, h, true, false); code != 200 {
		t.Fatalf("%d %.300s %.300s", code, msg, body)
	}
	if code, msg, body, _ := askImage(t, h, true, true); code != 200 || !strings.Contains(body, "ok") {
		t.Fatalf("%d %.300s %.300s", code, msg, body)
	}
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the interactive mode started %d times, want once: images run as -p here now", n)
	}
	if runs := len(h.runs()); runs != 3 {
		t.Fatalf("%d runs, want 3", runs)
	}
	askImage(t, h, false, false)
	if n := helperStarts(started); n != 2 {
		t.Fatalf("the interactive mode started %d times, want twice: text is still tried there", n)
	}
}

// askRules asks h's Claude subscription msgs, a conversation under the
// system prompt h.ask gives "rules", and fails t on anything but its "ok".
func askRules(t *testing.T, h *resumeHarness, msgs string) {
	t.Helper()
	body := `{"model":"claude-sonnet-5","max_tokens":100,"system":"rules","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[` + msgs + `]}`
	rec := httptest.NewRecorder()
	var u Usage
	code, msg := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u)
	if code != 200 || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("%d %.300s %.300s", code, msg, rec.Body.String())
	}
}

// textOnlyHarness is tuiThirdPartyHarness whose interactive Claude Code
// answers a turn of text and fails a turn with an image as one whose
// image it didn't take, as a console that doesn't pass pasting through.
func textOnlyHarness(t *testing.T) (*resumeHarness, string) {
	t.Helper()
	tuiThirdPartyText = strings.ReplaceAll(tuiUnpastedResult, "'", `'"'"'`)
	t.Cleanup(func() { tuiThirdPartyText = tuiThirdPartyRefusal })
	return tuiThirdPartyHarness(t, `case $line in *'"type":"image"'*) ;; *)
      echo "told $line" >> $log
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      continue ;;
    esac`, "")
}

// Once this machine's interactive Claude Code didn't take an image, an
// image turn of a conversation whose interactive run waits goes straight
// to claude -p and is answered. Before, it went to that run, the paste
// failed there, and, the request already marked unpasted, redoable never
// asked it again as -p: the client had a 400 (#6814).
func TestClaudeTUIUnpastedImageTurnSkipsTheWaitingRun(t *testing.T) {
	h, started := textOnlyHarness(t)
	h.ask("rules", "first turn")
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the interactive mode started %d times, want once", n)
	}
	h.s.subscription.unpasted.Store(time.Now().UnixNano())
	msgs := `{"role":"user","content":"first turn"},{"role":"assistant","content":"ok"},{"role":"user","content":` + imageParts + `}`
	body := `{"model":"claude-sonnet-5","max_tokens":100,"system":"rules","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[` + msgs + `]}`
	rec := httptest.NewRecorder()
	var u Usage
	code, msg := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u)
	if code != 200 || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("the image turn wasn't answered: %d %.300s %.300s", code, msg, rec.Body.String())
	}
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the interactive mode started %d times, want once", n)
	}
	runs := h.runs()
	if len(runs) != 2 {
		t.Fatalf("%d runs, want two: the interactive one, then claude -p for the image: %v", len(runs), runs)
	}
	sent := 0
	for _, log := range runs {
		if strings.Contains(log, `"type":"image"`) {
			sent++
			if strings.Count(log, "\ntold ") != 1 {
				t.Fatalf("the image went to a run told more than its turn:\n%s", log)
			}
		}
	}
	if sent != 1 {
		t.Fatalf("the image went to %d runs, want claude -p's alone: %v", sent, runs)
	}
}

// A turn of text alone still goes on in the waiting interactive run, its
// conversation's earlier image there already.
func TestClaudeTUIUnpastedTextTurnKeepsTheWaitingRun(t *testing.T) {
	h, started := tuiHelperHarness(t, "")
	first := `{"role":"user","content":` + imageParts + `}`
	askRules(t, h, first)
	h.s.subscription.unpasted.Store(time.Now().UnixNano())
	askRules(t, h, first+`,{"role":"assistant","content":"ok"},{"role":"user","content":"second turn"}`)
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the interactive mode started %d times, want once", n)
	}
	runs := h.runs()
	if len(runs) != 1 {
		t.Fatalf("%d runs, want the interactive one alone: %v", len(runs), runs)
	}
	for _, log := range runs {
		if n := strings.Count(log, "\ntold "); n != 2 {
			t.Fatalf("the interactive run was told %d turns, want both:\n%s", n, log)
		}
	}
}

// A failure to paste the message that does reach the client is a 400 no
// account rests for and the client doesn't ask again, never a 502: the
// same message fails the same way every try.
func TestClaudeUnpastableIsNoRetried502(t *testing.T) {
	code, _ := bridgeFailed("Claude Code", claudetui.Unpastable+claudetui.ImageNotTaken+": >", 0)
	if code != 400 {
		t.Fatalf("%d, want 400", code)
	}
	body := []byte(`{"type":"error","error":{"type":"invalid_request_error","message":"Claude Code: ` + claudetui.ImageNotTaken + `"}}`)
	if retryable(code, body) {
		t.Fatal("asked of the next account")
	}
	switch f := failure(code, body); f {
	case failCredit, failQuota, failRate, failAuth:
		t.Fatalf("reads as the account's (%s)", f)
	}
	if code, _ := bridgeFailed("Claude Code", "Claude Code ended without an answer", 0); code != 502 {
		t.Fatalf("%d: another failure is still a 502", code)
	}
}

// A turn the interactive mode didn't take goes on in the claude -p run
// that answered it: the prompt suggestion asked after it, and the
// conversation's next turn, told only its own message. Before, the
// suggestion let the -p run go for a new interactive run told the whole
// conversation, and the next turn did the same again, each writing the
// whole history to the cache (#7556, lshen1120: 268k and 313k tokens). A
// conversation of its own still starts in the interactive mode.
func TestClaudeUnpastedPrintRunKeepsItsConversation(t *testing.T) {
	h, started := unpastedHarness(t)
	h.ask("rules", "first turn")
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the interactive mode started %d times, want once", n)
	}
	h.ask("rules", "first turn", suggestionMode)
	h.ask("rules", "first turn", "second turn")
	if n := helperStarts(started); n != 1 {
		t.Fatalf("the interactive mode started %d times, want once: the -p run goes on with its conversation", n)
	}
	runs := h.runs()
	if len(runs) != 2 {
		t.Fatalf("%d runs, want two: the interactive mode's, then one claude -p for the rest: %v", len(runs), runs)
	}
	var print string
	for _, log := range runs {
		if strings.Contains(log, "SUGGESTION MODE") || strings.Count(log, "\ntold ") > 1 {
			print = log
		}
	}
	var told []string
	for l := range strings.SplitSeq(print, "\n") {
		if strings.HasPrefix(l, "told ") {
			told = append(told, l)
		}
	}
	if len(told) != 3 || !strings.Contains(told[1], "SUGGESTION MODE") || !strings.Contains(print, "rewind_conversation") {
		t.Fatalf("the -p run wasn't told the suggestion, then taken back from it:\n%s", print)
	}
	if last := told[2]; !strings.Contains(last, "second turn") || strings.Contains(last, "first turn") {
		t.Fatalf("the next turn wasn't told only its own message: %s", last)
	}
	h.ask("other rules", "another conversation")
	if n := helperStarts(started); n != 2 {
		t.Fatalf("the interactive mode started %d times, want twice: a new conversation still tries it", n)
	}
}

// A turn sent again while the claude -p run started for its
// conversation's unpasted message is busy answering it goes on in a branch
// of that run's session, as -p, told only the turn (#7616). Before, the
// branch (retryBranch) took no -p run with the interactive mode on, so the
// retry went to a new interactive run told the whole conversation, which
// pasted the message the interactive mode didn't take once again.
func TestClaudeUnpastedPrintRunsTurnSentAgainBranchesOffIt(t *testing.T) {
	h := newBusyRetryHarness(t, "unpasted")
	logs := keepLog(t)
	first := h.ask(`[` + rmsg("user", "the conversation so far, told at length. fix the bug") + `]`)
	if !strings.Contains(first, "turn 1") {
		t.Fatalf("the first turn: %q\nmagpie log:\n%s", first, logs.String())
	}
	conv := `[` + rmsg("user", "the conversation so far, told at length. fix the bug") + `,` + rmsg("assistant", first) + `,` + rmsg("user", "and run the tests") + `]`
	firstTold := h.heard()
	done := h.send(conv)
	t.Cleanup(func() {
		h.s.subscription.abortAll() // the busy run holds to the end: stop it
		<-done
	})
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(h.read(), "and run the tests") || h.heard() == firstTold {
		if time.Now().After(deadline) {
			t.Fatalf("the -p run was never told the turn:\n%s\nmagpie log:\n%s", h.read(), logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	before := h.toldBy()
	if again := h.ask(conv); !strings.Contains(again, "turn 1") {
		t.Fatalf("the retry was answered %q\nmagpie log:\n%s", again, logs.String())
	}
	interactive, started := 0, 0
	for name, told := range h.toldBy() {
		if strings.Contains(told, "\nmode interactive\n") {
			interactive++
		}
		if _, ok := before[name]; ok {
			continue
		}
		started++
		if !strings.Contains(told, "\nmode print\n") || !strings.Contains(told, "--resume ") ||
			strings.Contains(told, "the conversation so far") || !strings.Contains(told, "and run the tests") {
			t.Errorf("the retry's run %s, want -p resumed from a branch and told only the turn:\n%.600s", name, told)
		}
	}
	if interactive != 1 || started != 1 {
		t.Fatalf("the interactive mode started %d times, want once; the retry started %d runs, want one\nmagpie log:\n%s", interactive, started, logs.String())
	}
}
