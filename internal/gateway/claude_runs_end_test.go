package gateway

import (
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// What the bridge starts for a test ends with that test. A Claude Code run
// goes on beside the request that started it: a goroutine waits for its
// process, others read what it writes, a one-off ask's waits up to cutWait
// for the reply's line and then lets the run go. Left going, they read the
// package variables the next tests set (cutWait on CI, #11327), log into
// their logs and look for sessions in their homes.
//
// The runs end from here, for every test, whatever harness it has: the test
// that put the stand-in for Claude Code in place is known (testenv.Program),
// and each start of a run has it end what the bridges started, as the first
// thing it cleans up, so before it puts back a variable it set by then.
var standingIn struct {
	sync.Mutex
	tests []testing.TB              // the tests going on with a stand-in, a subtest after its parent
	runs  map[*subscriptionRun]bool // the runs of theirs seen, to end with them
}

// see keeps the runs the bridges have now, and those they had that ended.
func see() {
	standingIn.Lock()
	defer standingIn.Unlock()
	bridges.Range(func(k, _ any) bool {
		b := k.(*subscriptionBridge)
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, run := range b.runs {
			standingIn.runs[run] = true
		}
		for run := range b.ended {
			standingIn.runs[run] = true
		}
		return true
	})
}

// runsEndWithTheirTests has it so, from TestMain.
func runsEndWithTheirTests() {
	standingIn.runs = map[*subscriptionRun]bool{}
	afterSubscriptionStart = see
	testenv.OnProgram = func(t testing.TB, path string) {
		if filepath.Base(path) != "claude" {
			return
		}
		standingIn.Lock()
		defer standingIn.Unlock()
		if slices.Contains(standingIn.tests, t) {
			return
		}
		standingIn.tests = append(standingIn.tests, t)
		t.Cleanup(func() {
			standingIn.Lock()
			defer standingIn.Unlock()
			standingIn.tests = slices.DeleteFunc(standingIn.tests, func(o testing.TB) bool { return o == t })
		})
	}
	find := claudeFind
	claudeFind = func() string {
		// asked as each run starts
		standingIn.Lock()
		if n := len(standingIn.tests); n > 0 {
			t := standingIn.tests[n-1]
			t.Cleanup(func() { endRuns(t) })
		}
		standingIn.Unlock()
		return find()
	}
}

// endRuns ends every bridge's runs, and waits for all that went on beside
// them to be over.
func endRuns(t testing.TB) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if r := readingsNow; r != nil {
			r.wait() // lets go the readings a test holds
		}
		see()
		bridges.Range(func(k, _ any) bool {
			k.(*subscriptionBridge).endRunsForTest()
			return true
		})
		left := bridgesGoing()
		if len(left) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("still going after the test's runs were ended:\n\n%s", strings.Join(left, "\n\n"))
			return
		}
	}
	// They are over by their stacks, which the race detector doesn't go by:
	// the last each did was under its run's lock, and what they read of the
	// variables before it.
	standingIn.Lock()
	defer standingIn.Unlock()
	for run := range standingIn.runs {
		run.mu.Lock()
		run.mu.Unlock()
	}
	clear(standingIn.runs)
}

// endRunsForTest ends the bridge's runs with none of them kept for a next
// turn, and has nothing it kept come back by a timer. Nothing is written for
// a next gateway, as abortAll would: the test's home is about to go.
func (b *subscriptionBridge) endRunsForTest() {
	b.mu.Lock()
	stopping := b.stopping
	b.stopping = true
	runs := slices.Collect(maps.Values(b.runs))
	for _, s := range b.shelf {
		if s.timer != nil {
			s.timer.Stop()
		}
	}
	b.mu.Unlock()
	for _, run := range runs {
		<-run.abort()
	}
	b.dropAllEnded()
	// the server may be a parent test's, asked again by the next subtest
	b.mu.Lock()
	b.stopping = stopping
	b.mu.Unlock()
}

// bridgeFrame is a goroutine at work for a bridge or a run of one, by its
// stack: what it runs, or what started it.
var bridgeFrame = regexp.MustCompile(`gateway\.\(\*(subscriptionBridge|subscriptionRun|savedSession)\)\.|gateway\.\(\*Server\)\.(serveSubscriptionAs|keepBridgeHeard)`)

// bridgesGoing is the stacks of the goroutines at work for a bridge, this
// one left out.
func bridgesGoing() []string {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	var going []string
	for _, g := range strings.Split(string(buf), "\n\n")[1:] {
		if bridgeFrame.MatchString(g) {
			going = append(going, g)
		}
	}
	return going
}

// runsLeftAfter fails a run of the tests that left a Claude Code run, or
// what goes on beside one, behind: a test whose runs aren't ended with it
// (standingIn) leaves one that waits for its next turn here.
func runsLeftAfter(code int) int {
	var left []string
	bridges.Range(func(k, _ any) bool {
		b := k.(*subscriptionBridge)
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, run := range b.runs {
			if run.cmd != nil {
				// its folder is named after its test
				left = append(left, fmt.Sprintf("a run of %s, on %s", run.cmd.Path, run.model))
			}
		}
		return true
	})
	if len(left) == 0 {
		return code
	}
	fmt.Fprintf(os.Stderr, "Claude Code runs the tests left behind (claude_runs_end_test.go):\n%s\n", strings.Join(left, "\n"))
	return 1
}

// A one-off ask is answered before Claude Code has written the reply's line
// to its session, and its run is let go once the line is there, or cutWait
// has passed: a test that asked one ends with that wait over, with no word
// of it in the test. This stand-in never writes the line, so the wait is
// still going as the test's own code is over.
func TestWhatARunStartsEndsWithItsTest(t *testing.T) {
	cutWaits(t, time.Minute)
	var h *resumeHarness
	t.Run("asks", func(t *testing.T) {
		h = newResumeHarness(t)
		body := `{"model":"claude-sonnet-5","max_tokens":100,"messages":[{"role":"user","content":"title this"}]}`
		var u Usage
		if code, msg := h.s.serveClaudeSubscription(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		// the wait is a goroutine's, which may not have begun as the ask is
		// answered (#11344)
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			going := strings.Join(bridgesGoing(), "\n\n")
			if strings.Contains(going, "replyWritten") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the ask's run isn't waiting for the reply's line:\n%s", going)
			}
		}
	})
	if h == nil {
		t.Skip("the harness's Claude Code is a shell script")
	}
	if going := bridgesGoing(); len(going) > 0 {
		t.Fatalf("still going after the test that asked:\n\n%s", strings.Join(going, "\n\n"))
	}
	h.s.subscription.mu.Lock()
	defer h.s.subscription.mu.Unlock()
	if n := len(h.s.subscription.runs); n > 0 {
		t.Fatalf("%d run(s) left after the test that asked", n)
	}
}
