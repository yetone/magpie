package gateway

import (
	"strings"
	"testing"
)

// toldIn is what a run's log says it was told: not its arguments, and not
// the control requests, whose random ids can spell a short word ("a1").
func toldIn(log string) string {
	if i := strings.Index(log, "\ntold "); i >= 0 {
		return log[i:]
	}
	return ""
}

// startedAnew checks that the run started since before is a new Claude
// Code, on no saved session, given the system prompt and told every one of
// wants.
func (h *resumeHarness) startedAnew(before map[string]string, system string, wants ...string) {
	h.t.Helper()
	log := h.runStartedSince(before)
	args, _, _ := strings.Cut(log, "\n")
	if strings.Contains(args, "--resume ") {
		h.t.Fatalf("it went on from a copy of another conversation's session:\n%s", log)
	}
	if !strings.Contains(log, system) {
		h.t.Fatalf("the new run wasn't given %q:\n%s", system, log)
	}
	for _, want := range wants {
		if !strings.Contains(toldIn(log), want) {
			h.t.Fatalf("the new run wasn't told %q:\n%s", want, log)
		}
	}
}

// connect-kai (#11896): a client that leaves its finished tool calls out of
// the history sends the last reply right after the message that began the
// turn, as a side request does whose reply still waits on its calls. The
// session was cut before the reply's first call and told the new message
// alone, so the model never read its last reply; and one of two
// conversations that begin with the same message went on in the other's
// session, under its system prompt. Each goes on told what was sent, from a
// run that is waiting, one that ended and one saved by a restart.
func TestClaudeHistoryWithoutItsFinishedCalls(t *testing.T) {
	read := []string{"read"}
	left := map[string]func(h *resumeHarness){
		"the run waits": func(*resumeHarness) {},
		"after a restart": func(h *resumeHarness) {
			h.s.subscription.abortAll()
			h.s = New()
			h.t.Cleanup(h.s.subscription.abortAll)
		},
	}
	for name, leave := range left {
		t.Run(name, func(t *testing.T) {
			t.Run("keeps its last reply", func(t *testing.T) {
				h := newResumeHarness(t)
				h.ask("rules A", "a1")
				h.calledRead()
				leave(h)
				before := h.runs()
				h.send("rules A", read, user("a1"), assistant("The file says 42."), user("and then"))
				h.startedAnew(before, "rules A", "a1", "The file says 42.", "and then")
			})
			// the other conversation's reply has the very same words
			t.Run("keeps its system prompt", func(t *testing.T) {
				h := newResumeHarness(t)
				h.ask("rules A", "a1")
				h.calledRead()
				leave(h)
				before := h.runs()
				h.send("rules B", read, user("a1"), assistant("ok"), user("and then"))
				h.startedAnew(before, "rules B", "a1", "and then")
			})
			// and a side request, which has the reply's words as far as its
			// call and the same system prompt, still goes on in a copy of the
			// session, told the ask alone (#6128); the run here is idle, so
			// while it lives such a request is its next turn (one that waits
			// on its calls is TestClaudeBranchForSummaryWithoutThePendingCall's)
			t.Run("a side request keeps the session", func(t *testing.T) {
				if name == "the run waits" {
					t.Skip("its next turn")
				}
				h := newResumeHarness(t)
				h.ask("rules A", "a1")
				sid := h.calledRead()
				leave(h)
				before := h.runs()
				h.send("rules A", read, user("a1"), assistant("ok"), user("Describe your progress"))
				log := h.runStartedSince(before)
				args, _, _ := strings.Cut(log, "\n")
				if !strings.Contains(args, "--resume ") || strings.Contains(args, "--resume "+sid+" ") {
					t.Fatalf("the side request didn't go on from a copy of the session:\n%s", log)
				}
				if told := toldIn(log); !strings.Contains(told, "Describe your progress") || strings.Contains(told, "a1") {
					t.Fatalf("the side request was told more than its ask:\n%s", log)
				}
			})
		})
	}
}

// A reply's words are one key however they were cut up or spaced, and the
// call that follows says where they end; another system prompt is another.
func TestClaudeReplyKey(t *testing.T) {
	text := func(s ...string) (ms []Message) {
		for _, p := range s {
			ms = append(ms, Message{Role: "assistant", Parts: []Part{{Kind: Text, Text: p}}})
		}
		return ms
	}
	run := &subscriptionRun{tui: true}
	run.heard(&Request{System: "rules A", Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "a1"}}}}})
	run.attach()
	run.emit(Event{Kind: KStart})
	run.emit(Event{Kind: KText, Text: "I will "})
	run.emit(Event{Kind: KText, Text: "look.\n\nFirst the file."})
	run.emit(Event{Kind: KToolStart, ID: "toolu_1", Name: "read"})
	run.emit(Event{Kind: KToolStart, ID: "toolu_2", Name: "read"})
	run.mu.Lock()
	first, second := run.lines["toolu_1"].reply, run.lines["toolu_2"].reply
	run.mu.Unlock()
	a := &Request{System: "rules A\n"}
	for _, same := range [][]Message{text("I will look.\n\nFirst the file."), text("I will look.", "First the file."), text("I will look. First the file.")} {
		if got := replyKey(a, same); got != first {
			t.Errorf("%v is another reply than the one streamed", same)
		}
	}
	for name, other := range map[string]string{
		"another system prompt": replyKey(&Request{System: "rules B"}, text("I will look.\n\nFirst the file.")),
		"fewer words":           replyKey(a, text("I will look.")),
		"no words":              replyKey(a, nil),
		"the second call":       second,
	} {
		if other == first {
			t.Errorf("%s: the same reply", name)
		}
	}
}
