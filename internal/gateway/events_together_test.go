package gateway

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// flushCounter counts the flushes of the reply written through it, what was
// written since the last one, and the keepalive comments written behind an
// event that hadn't been sent on yet.
type flushCounter struct {
	http.ResponseWriter
	n, unsent, behind atomic.Int32
}

func (f *flushCounter) Write(b []byte) (int, error) {
	if f.unsent.Load() > 0 && bytes.HasPrefix(b, []byte(": ")) {
		f.behind.Add(1)
	}
	f.unsent.Add(int32(len(b)))
	return f.ResponseWriter.Write(b)
}

func (f *flushCounter) Flush() {
	f.n.Add(1)
	f.unsent.Store(0)
	f.ResponseWriter.(http.Flusher).Flush()
}

// togetherRoutes are replies the gateway translates, both ways the vendor
// may speak, with how the client's stream ends.
var togetherRoutes = []struct {
	name, path, body, done string
	upChat                 bool
}{
	{"chat_to_responses", "/v1/responses", `{"model":"fake/m1","stream":true,"input":"hi"}`,
		`"type":"response.completed"`, true},
	{"chat_to_anthropic", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`,
		`"type":"message_stop"`, true},
	{"responses_to_anthropic", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`,
		`"type":"message_stop"`, false},
	{"responses_to_chat", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
		"data: [DONE]", false},
}

// togetherWord is one event of a vendor's reply with word in it, and
// togetherStart and togetherEnd what goes before the first and after the
// last.
func togetherWord(chat bool, word string) string {
	if chat {
		return `data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{"content":"` + word + `"},"finish_reason":null}]}` + "\n\n"
	}
	return `event: response.output_text.delta` + "\n" + `data: {"type":"response.output_text.delta","item_id":"i1","output_index":0,"content_index":0,"delta":"` + word + `"}` + "\n\n"
}

func togetherStart(chat bool) string {
	if chat {
		return ""
	}
	return `event: response.created` + "\n" + `data: {"type":"response.created","response":{"id":"r1","model":"m1","status":"in_progress"}}` + "\n\n"
}

func togetherEnd(chat bool) string {
	if chat {
		return `data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	}
	return `event: response.completed` + "\n" + `data: {"type":"response.completed","response":{"id":"r1","model":"m1","status":"completed","output":[{"type":"message","id":"i1","role":"assistant","content":[{"type":"output_text","text":"x"}]}],"usage":{"input_tokens":3,"output_tokens":3}}}` + "\n\n"
}

// togetherStream asks the gateway for one streamed reply of vendor and
// hands each line the client gets to line. It gives how often the client
// was flushed to.
func togetherStream(t *testing.T, chat bool, path, body string, vendor func(w io.Writer, flush func(), done <-chan struct{}), line func(string)) int {
	t.Helper()
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		vendor(w, w.(http.Flusher).Flush, r.Context().Done())
	}))
	defer up.Close()
	p := provider.Provider{ID: "fake", Name: "Fake", Key: "fixture", Models: []string{"m1"}}
	if chat {
		p.Chat = up.URL + "/v1"
	} else {
		p.Responses = up.URL + "/v1"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	var to flushCounter
	var left atomic.Int32
	h := New().Handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to.ResponseWriter = w
		h.ServeHTTP(&to, r)
		left.Store(to.unsent.Load())
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", server.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line(sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("the client's stream: %v", err)
	}
	// once the vendor's stream has ended nothing is read that would send
	// what is written after it: a retry's keepalive, the reply's last event
	if n := left.Load(); n > 0 {
		t.Errorf("%d bytes of the reply were written and never sent on", n)
	}
	if n := to.behind.Load(); n > 0 {
		t.Errorf("%d comments were written behind an event still held", n)
	}
	return int(to.n.Load())
}

// The events a vendor sent in one write reach the client in one: each was
// a write of its own, which woke the client for each of them.
func TestEventsSentAtOnceGoOnAtOnce(t *testing.T) {
	const words = 40
	for _, c := range togetherRoutes {
		t.Run(c.name, func(t *testing.T) {
			var all strings.Builder
			n := togetherStream(t, c.upChat, c.path, c.body, func(w io.Writer, flush func(), _ <-chan struct{}) {
				var b strings.Builder
				b.WriteString(togetherStart(c.upChat))
				for i := range words {
					b.WriteString(togetherWord(c.upChat, fmt.Sprintf("word%02d ", i)))
				}
				b.WriteString(togetherEnd(c.upChat))
				io.WriteString(w, b.String())
				flush()
			}, func(l string) { all.WriteString(l + "\n") })
			at := 0
			for i := range words {
				w := fmt.Sprintf("word%02d ", i)
				j := strings.Index(all.String()[at:], w)
				if j < 0 {
					t.Fatalf("the client never got %q, or out of order:\n%s", w, all.String())
				}
				at += j
			}
			if !strings.Contains(all.String()[at:], c.done) {
				t.Fatalf("no %s after the last word:\n%s", c.done, all.String())
			}
			// the start's own, one a read of the vendor's stream (its ~6 KB
			// may come in a few), and the end's
			if n > 12 {
				t.Errorf("the client was flushed to %d times for %d events sent at once", n, words)
			}
		})
	}
}

// An event that comes by itself is sent on by itself: the vendor here says
// the next word only once the client has the one before.
func TestAnEventByItselfIsNotHeld(t *testing.T) {
	const words = 12
	for _, c := range togetherRoutes {
		t.Run(c.name, func(t *testing.T) {
			got := make(chan string, words+1)
			next := 0
			var late atomic.Bool
			togetherStream(t, c.upChat, c.path, c.body, func(w io.Writer, flush func(), done <-chan struct{}) {
				io.WriteString(w, togetherStart(c.upChat))
				for i := range words {
					word := fmt.Sprintf("word%02d ", i)
					io.WriteString(w, togetherWord(c.upChat, word))
					flush()
					if late.Load() {
						continue // it failed: end the reply at once
					}
					select {
					case <-got:
					case <-done:
						return
					case <-time.After(20 * time.Second):
						late.Store(true)
					}
				}
				io.WriteString(w, togetherEnd(c.upChat))
				flush()
			}, func(l string) {
				if !late.Load() && next < words && strings.Contains(l, fmt.Sprintf("word%02d ", next)) {
					next++
					got <- l
				}
			})
			if late.Load() || next != words {
				t.Fatalf("the client had %d of %d words, one of them held until more came", next, words)
			}
		})
	}
}

// A keepalive goes to the client as it is written, while the vendor says
// nothing whose reading would send it on: the vendor here ends its reply only
// once the client has one. One held would go out behind the next comment, a
// keepalive's wait too late, which is what togetherStream looks for.
func TestKeepaliveReachesTheClientOfASilentVendor(t *testing.T) {
	keepFast(t, keepaliveGap, 200*time.Millisecond, keepaliveLongest)
	for _, c := range togetherRoutes {
		t.Run(c.name, func(t *testing.T) {
			kept := make(chan struct{})
			var late atomic.Bool
			said, alive := false, false
			togetherStream(t, c.upChat, c.path, c.body, func(w io.Writer, flush func(), done <-chan struct{}) {
				io.WriteString(w, togetherStart(c.upChat))
				io.WriteString(w, togetherWord(c.upChat, "word "))
				flush()
				select {
				case <-kept:
				case <-done:
					return
				case <-time.After(20 * time.Second):
					late.Store(true)
				}
				io.WriteString(w, togetherEnd(c.upChat))
				flush()
			}, func(l string) {
				said = said || strings.Contains(l, "word ")
				if said && !alive && (strings.HasPrefix(l, ": keepalive") ||
					strings.Contains(l, `"type":"ping"`) || strings.Contains(l, `"type":"response.in_progress"`)) {
					alive = true
					close(kept)
				}
			})
			if late.Load() || !alive {
				t.Fatal("the client heard nothing in 20s of the vendor's silence")
			}
		})
	}
}

// gatedReader hands on parts one a read, and asks what the client has had
// before each.
type gatedReader struct {
	parts  []string
	before func()
}

func (g *gatedReader) Read(p []byte) (int, error) {
	g.before()
	if len(g.parts) == 0 {
		return 0, io.EOF
	}
	n := copy(p, g.parts[0])
	g.parts = g.parts[1:]
	return n, nil
}

// Nothing written is still held when the stream is waited on, a line the
// upstream stopped inside of included, nor once it is over.
func TestSettledBeforeEveryWait(t *testing.T) {
	to := &flushCounter{ResponseWriter: httptest.NewRecorder()}
	sw := newSSEWriter(to)
	var mu sync.Mutex
	var waits []bool
	rd := bareErrors(&gatedReader{parts: []string{
		"data: 1\n\ndata: 2\n\ndata: 3\n\n", "data: 4\n\ndata: {\"a", "\":5}\n\n", ": ping\n\n", "data: 6\n\n",
	}, before: func() { waits = append(waits, sw.owed) }})
	apart := sw.settled(rd, &mu)
	var got []string
	if err := readSSEAlive(rd, func(_, data string) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, data)
		sw.raw([]byte("data: " + data + "\n\n"))
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	apart()
	if s := strings.Join(got, "|"); s != `1|2|3|4|{"a":5}|6` {
		t.Fatalf("read %s", s)
	}
	for i, owed := range waits {
		if owed {
			t.Errorf("read %d waited with an event held back", i)
		}
	}
	if len(waits) != 6 {
		t.Errorf("%d reads, not 6", len(waits))
	}
	// the stream's start, then the reads that brought an event's end: 3,
	// 1, 1 and 1
	if f := to.n.Load(); f != 5 {
		t.Errorf("flushed %d times, not 5", f)
	}
	// and after it each event goes as it is written
	sw.raw([]byte("data: 7\n\n"))
	sw.raw([]byte("data: 8\n\n"))
	if f := to.n.Load(); f != 7 || sw.owed {
		t.Errorf("after the stream: flushed %d times, not 7; held %v", f, sw.owed)
	}
}

// What the last events wrote goes on when the reading ends inside a read:
// the upstream said its end, and nothing reads on.
func TestApartSendsWhatWasHeld(t *testing.T) {
	to := &flushCounter{ResponseWriter: httptest.NewRecorder()}
	sw := newSSEWriter(to)
	var mu sync.Mutex
	rd := bareErrors(strings.NewReader("data: 1\n\ndata: 2\n\ndata: 3\n\n"))
	apart := sw.settled(rd, &mu)
	readSSEAlive(rd, func(_, data string) error {
		sw.raw([]byte("data: " + data + "\n\n"))
		if data == "2" {
			return errDoneSaid
		}
		return nil
	}, nil)
	if !sw.owed {
		t.Fatal("nothing was held: the test proves nothing")
	}
	apart()
	if f := to.n.Load(); f != 2 || sw.owed {
		t.Errorf("flushed %d times, not 2; held %v", f, sw.owed)
	}
	// a retry writes on under a lock of its own: what still reads the old
	// stream to its end has no hand in that
	sw.settled(bareErrors(strings.NewReader("data: 4\n\n")), new(sync.Mutex))
	sw.raw([]byte("data: 4\n\n"))
	io.Copy(io.Discard, rd)
	if f := to.n.Load(); f != 2 || !sw.owed {
		t.Errorf("the old stream's reader flushed the new one's event")
	}
}
