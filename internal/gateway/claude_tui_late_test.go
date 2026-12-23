package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/provider"
)

// slowPrompt is a gateway with a Claude Code run waiting on call-1, whose
// input takes the words sent with its result in late: takes after they are
// written. It does what Claude Code 2.1.357 did against a fake model: words
// that come while a tool runs go to the model with the tool's result, and
// words that come after it get a turn of their own, whose reply is written
// like any other's.
type slowPrompt struct {
	t     *testing.T
	s     *Server
	takes time.Duration
	// fails is what the helper says of the words instead of taking them,
	// ending after it; ends ends it with nothing said
	fails string
	ends  bool

	mu        sync.Mutex
	runs      []*slowPromptRun
	unpasted  int           // runs started as one whose message wasn't taken
	late, end chan struct{} // closed as the reply to late words begins, and ends
}

// slowPromptRun is one of its runs: results is how many tool results it was
// handed, and asked what each request to its model ended with.
type slowPromptRun struct {
	run     *subscriptionRun
	results int
	asked   []string
}

func newSlowPrompt(t *testing.T, takes, bound time.Duration) *slowPrompt {
	t.Helper()
	print, tui := queuedWait, tuiQueuedWait
	queuedWait, tuiQueuedWait = 20*time.Millisecond, bound
	claudeTUIRuns = true
	h := &slowPrompt{t: t, s: New(), takes: takes, late: make(chan struct{}), end: make(chan struct{})}
	t.Cleanup(func() {
		h.s.subscription.abortAll()
		claudeTUIRuns = false
		queuedWait, tuiQueuedWait = print, tui
	})
	return h
}

// start adds a run, waiting on call-1 when waits.
func (h *slowPrompt) start(tui, waits bool) *slowPromptRun {
	b := h.s.subscription
	input, stdin := io.Pipe()
	stdout, output := io.Pipe()
	r := &slowPromptRun{run: &subscriptionRun{bridge: b, token: newUUID(), model: "claude-sonnet-5", stdin: stdin, tui: tui,
		pending: map[string]chan mcpToolResult{}, exited: make(chan struct{}), timer: time.AfterFunc(time.Hour, func() {})}}
	result := make(chan mcpToolResult, 1)
	b.mu.Lock()
	b.runs[r.run.token] = r.run
	if waits {
		r.run.pending["call-1"] = result
		b.calls["call-1"] = r.run
	}
	b.mu.Unlock()
	h.mu.Lock()
	h.runs = append(h.runs, r)
	h.mu.Unlock()
	h.t.Cleanup(func() { stdin.Close(); input.Close(); output.Close(); stdout.Close() })
	read := make(chan struct{})
	go func() { defer close(read); r.run.readOutput(stdout) }()

	in := make(chan string, 8) // what Claude Code has been told
	go func() {                // the helper: a message at a time
		defer close(in)
		sc := bufio.NewScanner(input)
		for slow := waits; sc.Scan(); slow = false {
			var m struct {
				UUID    string `json:"uuid"`
				Message struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			var text strings.Builder
			for _, c := range m.Message.Content {
				text.WriteString(c.Text)
			}
			if slow {
				time.Sleep(h.takes)
			}
			if slow && (h.fails != "" || h.ends) {
				if h.fails != "" {
					fmt.Fprintf(output, `{"type":"result","subtype":"error_during_execution","is_error":true,"result":%s}`+"\n", strconv.Quote(h.fails))
				}
				output.Close()
				<-read
				close(r.run.exited)
				return
			}
			in <- text.String()
			fmt.Fprintf(output, `{"type":"command_lifecycle","command_uuid":%q,"state":"queued"}`+"\n", m.UUID)
		}
	}()
	go func() { // Claude Code and its model
		answer := func(told string, late bool) {
			to := lateAsked(told)
			h.mu.Lock()
			r.asked = append(r.asked, to)
			h.mu.Unlock()
			fmt.Fprintln(output, `{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5"}}}`)
			if late {
				close(h.late)
				time.Sleep(200 * time.Millisecond) // for the client's next message to come in it
			}
			said, _ := json.Marshal("answer to " + to)
			fmt.Fprintf(output, `{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%s}}}`+"\n", said)
			fmt.Fprintln(output, `{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"}}}`)
			fmt.Fprintln(output, `{"type":"stream_event","event":{"type":"message_stop"}}`)
			fmt.Fprintln(output, `{"type":"result","subtype":"success","is_error":false,"result":""}`)
			if late {
				close(h.end)
			}
		}
		late := false
		if waits {
			got, ok := <-result
			if !ok {
				return // the run was let go
			}
			h.mu.Lock()
			r.results++
			h.mu.Unlock()
			select {
			case words := <-in:
				answer(words, false)
			default:
				late = true
				answer(resultText(got), false)
			}
		}
		for words := range in {
			answer(words, late)
			late = false
		}
	}()
	return r
}

// ask answers the client's request of these messages.
func (h *slowPrompt) ask(ctx context.Context, msgs ...string) (int, string) {
	h.t.Helper()
	body := `{"model":"claude-sonnet-5","max_tokens":64,"tools":[{"name":"Bash","input_schema":{"type":"object"}}],"messages":[` + strings.Join(msgs, ",") + `]}`
	type reply struct {
		code int
		text string
	}
	done := make(chan reply, 1)
	go func() {
		rec := httptest.NewRecorder()
		code, msg := h.s.serveSubscription(rec, httptest.NewRequestWithContext(ctx, "POST", "/v1/messages", nil), provider.Anthropic, "Claude Code", "claude-sonnet-5", "", []byte(body), &Usage{},
			func(_ context.Context, req *Request) (*subscriptionRun, <-chan Event, error) {
				if run, events := h.s.subscription.resume(req, ""); run != nil {
					return run, events, nil
				}
				blocks, err := renderClaudePrompt(req)
				if err != nil {
					return nil, nil, err
				}
				if req.unpasted {
					h.mu.Lock()
					h.unpasted++
					h.mu.Unlock()
				}
				run := h.start(!req.unpasted, false).run
				events := run.attach()
				line, _ := json.Marshal(map[string]any{"type": "user", "uuid": newUUID(), "message": map[string]any{"role": "user", "content": blocks}})
				return run, events, run.tell(line)
			})
		var got struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		for _, c := range got.Content {
			msg += c.Text
		}
		done <- reply{code, msg}
	}()
	select {
	case r := <-done:
		return r.code, r.text
	case <-time.After(20 * time.Second):
		h.t.Fatal("the request was never answered")
		return 0, ""
	}
}

// told is how many requests the runs' models had, and what the first run
// was handed.
func (h *slowPrompt) told() (runs, requests, results, unpasted int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.runs {
		requests += len(r.asked)
	}
	return len(h.runs), requests, h.runs[0].results, h.unpasted
}

const (
	lateResult = "SOURCE_LAST_LINE"
	lateWords  = "and what does the last line mean?"
	lateNext   = "now the second file"
)

// lateAsked is what the model answers in what it was told: the last of them.
func lateAsked(told string) string {
	last, at := "", -1
	for _, s := range []string{lateResult, lateWords, lateNext} {
		if i := strings.LastIndex(told, s); i > at {
			last, at = s, i
		}
	}
	return last
}

func lateTurn(words string) []string {
	text := ""
	if words != "" {
		text = `,{"type":"text","text":` + strconv.Quote(words) + `}`
	}
	return []string{`{"role":"user","content":"start the task"}`,
		`{"role":"assistant","content":[{"type":"tool_use","id":"call-1","name":"Bash","input":{"command":"tail -1 src"}}]}`,
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-1","content":"` + lateResult + `"}` + text + `]}`}
}

// Words sent with a tool's result that the interactive mode takes in after
// a while are answered in the turn they were sent in, and the client's next
// message gets its own answer, whenever it comes. The results were handed
// over after two seconds: the late words were then a turn nothing had asked
// for, whose reply the client was given as the one to its next message,
// that message's own going to no one. Past the bound the run is let go
// unasked and another is told the conversation, once.
func TestClaudeTUILateWordsAnsweredInTheirTurn(t *testing.T) {
	for name, c := range map[string]struct {
		takes, bound time.Duration
		runs         int
		results      int
	}{
		"taken within the bound": {150 * time.Millisecond, 20 * time.Second, 1, 1},
		"past the bound":         {600 * time.Millisecond, 50 * time.Millisecond, 2, 0},
	} {
		for _, when := range []string{"at once", "during the late reply", "after it"} {
			t.Run(name+", the next message "+when, func(t *testing.T) {
				h := newSlowPrompt(t, c.takes, c.bound)
				h.start(true, true)
				msgs := lateTurn(lateWords)
				code, said := h.ask(t.Context(), msgs...)
				if code != 200 || said != "answer to "+lateWords {
					t.Errorf("the turn the words were sent in was answered %d %q", code, said)
				}
				// where there is a late reply, the next message comes then
				late := h.late
				if when == "after it" {
					late = h.end
				}
				if when != "at once" {
					select {
					case <-late:
					case <-time.After(c.takes + 200*time.Millisecond):
					}
				}
				quoted, _ := json.Marshal(said)
				msgs = append(msgs, `{"role":"assistant","content":`+string(quoted)+`}`, `{"role":"user","content":"`+lateNext+`"}`)
				if code, said = h.ask(t.Context(), msgs...); code != 200 || said != "answer to "+lateNext {
					t.Errorf("the next message was answered %d %q", code, said)
				}
				time.Sleep(c.takes) // for a turn nothing asked for
				if runs, requests, results, unpasted := h.told(); runs != c.runs || requests != 2 || results != c.results || unpasted != 0 {
					t.Errorf("%d runs, %d requests to the model, the first run handed %d results, %d told to claude -p; want %d, 2, %d and 0",
						runs, requests, results, unpasted, c.runs, c.results)
				}
			})
		}
	}
}

// A run that fails or ends with the words on their way in was handed no
// result: the conversation is told to another at once, one of claude -p
// where the interactive mode didn't take the words.
func TestClaudeTUIUntakenWordsToldToAnotherRun(t *testing.T) {
	for name, c := range map[string]struct {
		fails    string
		unpasted int
		images   bool
	}{
		"not taken":       {claudetui.Unpastable + "Claude Code did not take the message", 1, false},
		"image not taken": {claudetui.Unpastable + claudetui.ImageNotTaken + ": ", 1, true},
		"another failure": {"API Error: overloaded", 0, false},
		"ended":           {"", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newSlowPrompt(t, 50*time.Millisecond, time.Hour)
			h.fails, h.ends = c.fails, c.fails == ""
			h.start(true, true)
			if code, said := h.ask(t.Context(), lateTurn(lateWords)...); code != 200 || said != "answer to "+lateWords {
				t.Errorf("answered %d %q", code, said)
			}
			if runs, requests, results, unpasted := h.told(); runs != 2 || requests != 1 || results != 0 || unpasted != c.unpasted {
				t.Errorf("%d runs, %d requests to the model, the first run handed %d results, %d told to claude -p; want 2, 1, 0 and %d",
					runs, requests, results, unpasted, c.unpasted)
			}
			if got := h.s.subscription.imagesUnpasted(); got != c.images {
				t.Errorf("images are taken not to paste: %v, want %v", got, c.images)
			}
		})
	}
}

// A client that goes away with its words on their way in is asked nothing
// for: the run is let go before it is handed the results.
func TestClaudeTUIClientGoneBeforeItsWordsAreIn(t *testing.T) {
	h := newSlowPrompt(t, time.Second, time.Hour)
	h.start(true, true)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	if code, said := h.ask(ctx, lateTurn(lateWords)...); code != 499 {
		t.Errorf("answered %d %q", code, said)
	}
	time.Sleep(h.takes)
	if runs, requests, results, _ := h.told(); runs != 1 || requests != 0 || results != 0 {
		t.Errorf("%d runs, %d requests to the model, %d results handed over; want 1, 0 and 0", runs, requests, results)
	}
}

// A result with no words beside it waits for nothing, and claude -p, which
// may not say it has the words, is handed the results after queuedWait.
func TestClaudeResultsNotHeldForWords(t *testing.T) {
	for name, c := range map[string]struct {
		tui   bool
		words string
	}{"no words": {true, ""}, "claude -p": {false, lateWords}} {
		t.Run(name, func(t *testing.T) {
			h := newSlowPrompt(t, 5*time.Second, time.Hour)
			h.start(c.tui, true)
			began := time.Now()
			code, said := h.ask(t.Context(), lateTurn(c.words)...)
			if code != 200 || said != "answer to "+lateResult {
				t.Errorf("answered %d %q", code, said)
			}
			if took := time.Since(began); took > h.takes/2 {
				t.Errorf("answered after %s", took)
			}
		})
	}
}
