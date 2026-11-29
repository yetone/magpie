package claudetui

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/tuidrive"
)

// typed is a terminal that keeps what the helper types into it.
type typed struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (k *typed) Read([]byte) (int, error) { return 0, io.EOF }

func (k *typed) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.b.Write(p)
}

func (k *typed) keys() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.b.String()
}

// drawnShim is a helper whose Claude Code has drawn nothing yet.
func drawnShim() (*shim, *typed) {
	k := &typed{}
	term := tuidrive.New()
	term.Attach(k)
	return &shim{Term: term}, k
}

// drawOn has s's Claude Code draw d, as read takes it in.
func drawOn(s *shim, d []byte) {
	s.Feed(d)
}

// resumedScreen is what Claude Code 2.1.311 drew as it resumed a
// conversation whose last reply quotes the trust question's Yes, 2,338
// bytes, in the two parts a helper that read its terminal 5ms apart looked
// at: the first 1,081, which end in the reply and the start of the rule
// over the input, and the rest, the input in it.
func resumedScreen(t *testing.T) (first, rest []byte) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "resumed-trust-quoted-2.1.311.bin"))
	if err != nil {
		t.Fatal(err)
	}
	return b[:1081], b[1081:]
}

// inputDrawn is the input as Claude Code 2.1.311 draws it under a resumed
// conversation: a rule, the arrow and a no-break space, a rule, the mode.
var inputDrawn = strings.Repeat("─", 200) + "\r\n❯\u00a0\r\n" + strings.Repeat("─", 200) + "\r\n  ⏸ manual mode on · ? for shortcuts · ← for agents\r\n"

// quoted holds, for each screen ready knows by its words, a reply of a
// resumed conversation that quotes it.
var quoted = []struct{ screen, reply string }{
	{"the trust question", "Choose `1. Yes, I trust this folder` and press Enter."},
	{"the trust question's Yes, chosen", "It shows:\r\n ❯ Yes, I trust this folder\r\n   No, exit"},
	{"the Bypass Permissions disclaimer", "It said: WARNING: Claude Code running in Bypass Permissions mode"},
	{"the sign-in", "Under Select login method: take the first."},
	{"the security notes", "Security notes: Claude can make mistakes. Press Enter to continue"},
	{"the terminal setup", "Use Claude Code's terminal setup? Enter to confirm · Esc to skip"},
	{"the Claude in Chrome offer", "Take `No, keep browser tools off` there."},
	{"the text style", "Choose the text style that looks best with your terminal"},
}

// hold sets *v to to until the test ends.
func hold(t *testing.T, v *time.Duration, to time.Duration) {
	before := *v
	*v = to
	t.Cleanup(func() { *v = before })
}

func TestReadyTreatsResumedTrustTextAsHistory(t *testing.T) {
	first, rest := resumedScreen(t)
	hold(t, &readyWait, 100*time.Millisecond)
	for _, trust := range []string{"", "1"} {
		t.Run("trust="+trust, func(t *testing.T) {
			t.Setenv(TrustEnv, trust)
			for _, pendingTools := range []bool{false, true} {
				s, k := drawnShim()
				drawOn(s, first)
				drawOn(s, rest)
				if pendingTools {
					s.listed = filepath.Join(t.TempDir(), "listed")
				}
				err := s.ready()
				if pendingTools {
					if err == nil || !strings.Contains(err.Error(), "hadn't listed the tools") {
						t.Fatalf("the input prompt must still wait for the tools: %v", err)
					}
				} else if err != nil {
					t.Fatalf("the input prompt is ready; the restored reply is not a trust question: %v", err)
				}
				if got := k.keys(); got != "" {
					t.Fatalf("%q was typed into the input for a question nobody asked", got)
				}
			}
		})
	}
}

// Every screen ready knows by its words is the conversation's once the
// input is drawn under it, and no key goes into the input for it: on
// the old reading the security notes, the text style, a chosen Yes (told
// to trust) took an Enter, and the terminal setup and the Chrome offer
// an Esc.
func TestReadyTakesQuotedScreensAsHistory(t *testing.T) {
	hold(t, &readyWait, 2*time.Second)
	for _, told := range []string{"", "1"} {
		for _, q := range quoted {
			t.Run(q.screen+", told="+told, func(t *testing.T) {
				t.Setenv(TrustEnv, told)
				t.Setenv(BypassEnv, told)
				s, k := drawnShim()
				drawOn(s, []byte(q.reply+"\r\n"+inputDrawn))
				if err := s.ready(); err != nil {
					t.Fatalf("the input is drawn under a reply that quotes %s: %v", q.screen, err)
				}
				if got := k.keys(); got != "" {
					t.Fatalf("%q was typed into the input for %s, which a reply only quotes", got, q.screen)
				}
			})
		}
	}
}

// A reply that quotes a question only its user answers is read before the
// input under it is, where the terminal hands the screen over in parts:
// the run doesn't end on it. The rest comes a moment later here, and the
// question would have to stay far longer to be one.
func TestReadyWaitsForTheInputUnderAQuotedQuestion(t *testing.T) {
	first, rest := resumedScreen(t)
	hold(t, &endSettle, 30*time.Second)
	t.Setenv(TrustEnv, "")
	t.Setenv(BypassEnv, "")
	for _, c := range []struct {
		screen      string
		first, rest []byte
	}{
		{"the trust question, as 2.1.311's resumed screen came", first, rest},
		{"the Bypass Permissions disclaimer", []byte(quoted[2].reply + "\r\n"), []byte(inputDrawn)},
		{"the sign-in", []byte(quoted[3].reply + "\r\n"), []byte(inputDrawn)},
	} {
		t.Run(c.screen, func(t *testing.T) {
			s, _ := drawnShim()
			drawOn(s, c.first)
			drawn := make(chan struct{})
			later := time.AfterFunc(20*time.Millisecond, func() {
				defer close(drawn)
				drawOn(s, c.rest)
			})
			t.Cleanup(func() {
				if !later.Stop() {
					<-drawn
				}
			})
			if err := s.ready(); err != nil {
				t.Fatalf("a reply that quotes %s was read before the input under it was drawn, and the run ended on it: %v", c.screen, err)
			}
		})
	}
}

// A question read alone again, after the input was seen, waits from then:
// Claude Code draws its screen again while magpie's tools are still to be
// listed, and what it stayed alone before the input came doesn't count.
func TestReadyQuestionReadAgainWaitsAgain(t *testing.T) {
	first, rest := resumedScreen(t)
	hold(t, &endSettle, 2*time.Second)
	hold(t, &readyWait, time.Minute)
	t.Setenv(TrustEnv, "")
	s, _ := drawnShim()
	s.listed = filepath.Join(t.TempDir(), "listed")
	drawOn(s, first)
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(20 * time.Millisecond)
		drawOn(s, rest)
		// past endSettle since the reply was first read alone; first
		// clears the screen as it starts
		time.Sleep(endSettle + 500*time.Millisecond)
		drawOn(s, first)
		time.Sleep(20 * time.Millisecond)
		drawOn(s, rest)
		_ = os.WriteFile(s.listed, nil, 0o600)
	}()
	err := s.ready()
	<-done
	if err != nil {
		t.Fatalf("drawn again under the same reply, the input was not waited for: %v", err)
	}
}

// A question that stays, no input drawn under it, is still its user's.
func TestReadyLeavesAQuestionThatStaysToItsUser(t *testing.T) {
	hold(t, &endSettle, 20*time.Millisecond)
	hold(t, &readyWait, 30*time.Second)
	t.Setenv(TrustEnv, "")
	t.Setenv(BypassEnv, "")
	for _, c := range []struct{ screen, drawn, says string }{
		{"the trust question", "\r\n Do you trust this folder?\r\n ❯ No, exit\r\n   Yes, I trust this folder\r\n", Untrusted},
		// as #5042 shows it
		{"the Bypass Permissions disclaimer", strings.Repeat("─", 200) + "\r\n WARNING: Claude Code running in Bypass Permissions mode\r\n\r\n In Bypass Permissions mode, Claude Code will not ask for your approval before running\r\n potentially dangerous commands.\r\n\r\n ❯ No, exit\r\n   Yes, I accept\r\n\r\n Enter to confirm · Esc to cancel\r\n", "asks to accept it"},
		{"the sign-in", "\r\nSelect login method:\r\n\r\n ❯ 1. Claude account with subscription\r\n   2. Anthropic Console account\r\n", "asks to sign in"},
	} {
		t.Run(c.screen, func(t *testing.T) {
			s, k := drawnShim()
			drawOn(s, []byte(c.drawn))
			err := s.ready()
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("%s stayed, and the run didn't end saying %q: %v", c.screen, c.says, err)
			}
			if got := k.keys(); got != "" {
				t.Fatalf("%q was typed at %s, which only its user answers", got, c.screen)
			}
		})
	}
}

// The real 2.1.329 trust dialog has rules too. It must reach the unanswered
// dialog check rather than being mistaken for the input between two rules.
func TestReadyLeavesCurrentTrustScreenToItsUser(t *testing.T) {
	hold(t, &endSettle, 20*time.Millisecond)
	hold(t, &readyWait, 30*time.Second)
	t.Setenv(TrustEnv, "")
	s, k := drawnShim()
	drawOn(s, trustScreen)
	if err := s.ready(); err != errUntrusted {
		t.Fatalf("the current trust dialog must stay its user's to answer: %v", err)
	}
	if got := k.keys(); got != "" {
		t.Fatalf("%q was typed at the current trust dialog without permission", got)
	}
}
