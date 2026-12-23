package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
)

// sessionPage is a page that declares session, the way it posts to the
// session API, and a model whose turns wait for free.
func sessionPage(t *testing.T) (id string, post func(map[string]any) (int, map[string]any), up *heldTurns) {
	t.Helper()
	fresh(t)
	up = &heldTurns{free: make(chan struct{})}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	t.Cleanup(up.release)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Anthropic: srv.URL, Models: []string{"claude-sonnet-4"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	art, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Chat</title><p>chat</p>"),
		Capabilities: artifact.Capabilities{"session": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	tok := pageToken(t, h, ArtifactPagePath+art.ID+"/")
	return art.ID, func(body map[string]any) (int, map[string]any) {
		body["t"] = tok
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, ArtifactPagePath+art.ID+"/_api/session", strings.NewReader(string(raw)))
		r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
		r.Header.Set("Origin", "null")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}, up
}

// heldTurns answers a turn once released, and counts those out at once.
type heldTurns struct {
	free chan struct{}
	once sync.Once

	sync.Mutex
	out, most int
	bodies    []map[string]any
}

func (m *heldTurns) release() { m.once.Do(func() { close(m.free) }) }

func (m *heldTurns) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	m.Lock()
	m.out++
	m.most = max(m.most, m.out)
	m.bodies = append(m.bodies, body)
	m.Unlock()
	defer func() {
		m.Lock()
		m.out--
		m.Unlock()
	}()
	select {
	case <-m.free:
	case <-r.Context().Done():
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, ev := range [][2]string{
		{"message_start", `{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","content":[],"model":"m1","usage":{"input_tokens":5,"output_tokens":0}}}`},
		{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}`},
		{"content_block_stop", `{"type":"content_block_stop","index":0}`},
		{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`},
		{"message_stop", `{"type":"message_stop"}`},
	} {
		io.WriteString(w, "event: "+ev[0]+"\ndata: "+ev[1]+"\n\n")
	}
}

// endPageWork stops the runs and turns a test's pages began, and waits for
// them and for their shared links' updates: one still going would write in
// the next test's folder (#11222).
func endPageWork(t *testing.T) {
	t.Helper()
	sends.Lock()
	clear(sends.queue)
	for _, cancel := range sends.cancel {
		cancel()
	}
	sends.Unlock()
	sessionRunsMu.Lock()
	for _, run := range sessionRuns {
		run.cancel()
	}
	sessionRunsMu.Unlock()
	if pageWorkLeft {
		return // the test that left it has said so
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if still := artifactWork.wait(ctx); still != nil {
		pageWorkLeft = true
		t.Errorf("30s after the test, still going: %s", strings.Join(still, ", "))
	}
}

var pageWorkLeft bool

// The wait is for all of it, more begun meanwhile too, and names what
// doesn't end.
func TestPageWorkWait(t *testing.T) {
	var w pageWork
	if still := w.wait(t.Context()); still != nil {
		t.Errorf("nothing began, and %q goes on", still)
	}
	release := make(chan struct{})
	ended := make(chan struct{})
	w.Go("one", func() {
		w.Go("two", func() { <-release; close(ended) })
	})
	over, cancel := context.WithCancel(t.Context())
	cancel()
	soon(t, "two to be all that goes on", func() bool { return slices.Equal(w.wait(over), []string{"two"}) })
	time.AfterFunc(20*time.Millisecond, func() { close(release) })
	if still := w.wait(t.Context()); still != nil {
		t.Errorf("still going: %q", still)
	}
	select {
	case <-ended:
	default:
		t.Error("it was still going")
	}
}

// soon waits for cond, long enough for a busy machine.
func soon(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func sessionStatus(id, thread string) string {
	msgs, _ := artifact.SessionMessages(id, thread)
	if len(msgs) == 0 {
		return ""
	}
	return msgs[len(msgs)-1].Status
}

func sampleQueueNow(id string) (running, waiting int) {
	artifactSampleQueue.Lock()
	defer artifactSampleQueue.Unlock()
	s := artifactSampleQueue.m[id]
	if s == nil {
		return 0, 0
	}
	return len(s.run), s.waiting
}

// A page's session turns are model calls the user pays for, and go on
// after the page is closed: they wait in the queue claude.use("sample")'s
// calls do, however many threads the page opens.
func TestArtifactSessionTurnsWaitInThePagesQueue(t *testing.T) {
	id, post, up := sessionPage(t)
	places := artifactSampleRunning + artifactSampleWaiting
	for i := range places {
		if code, out := post(map[string]any{"op": "send", "thread": fmt.Sprint("t", i), "text": "go"}); code != 200 {
			t.Fatalf("send %d: %d %v", i, code, out)
		}
	}
	code, out := post(map[string]any{"op": "send", "thread": "over", "text": "go"})
	if code != 429 || errCode(out) != "rate_limited" {
		t.Fatalf("a turn past the queue: %d %v, want 429 rate_limited", code, out)
	}
	if msgs, _ := artifact.SessionMessages(id, "over"); len(msgs) != 0 {
		t.Fatalf("a refused turn is kept: %v", msgs)
	}
	if artifactSampleQueue.join(id) != nil {
		t.Fatal("claude.use(\"sample\") has a queue of its own beside the session's")
	}
	soon(t, "the first turns at the model", func() bool { up.Lock(); defer up.Unlock(); return up.out == artifactSampleRunning })

	// a turn stopped while it waits gives its place up
	waiting := fmt.Sprint("t", places-1) // the first two have the model
	soon(t, "the last turn waits", func() bool { _, w := sampleQueueNow(id); return w == artifactSampleWaiting })
	up.Lock()
	asked := len(up.bodies)
	up.Unlock()
	if code, out := post(map[string]any{"op": "stop", "thread": waiting}); code != 200 || out["stopped"] != true {
		t.Fatalf("stop: %d %v", code, out)
	}
	soon(t, "the stopped turn marked", func() bool { return sessionStatus(id, waiting) == "stopped" })
	soon(t, "its place given up", func() bool { _, w := sampleQueueNow(id); return w < artifactSampleWaiting })
	if asked != artifactSampleRunning {
		t.Fatalf("%d turns at the model while the rest wait, want %d", asked, artifactSampleRunning)
	}

	up.release()
	for i := range places - 1 {
		soon(t, "every other turn answered", func() bool { return sessionStatus(id, fmt.Sprint("t", i)) == "done" })
	}
	soon(t, "the queue empty", func() bool { r, w := sampleQueueNow(id); return r == 0 && w == 0 })
	up.Lock()
	defer up.Unlock()
	if up.most > artifactSampleRunning {
		t.Fatalf("%d turns of one page at the model at once, want at most %d", up.most, artifactSampleRunning)
	}
}

// One minute's calls are the page's, whichever way it asks: a page that
// spent them on sample has none left for session.
func TestArtifactSessionSpendsThePagesMinute(t *testing.T) {
	id, post, up := sessionPage(t)
	up.release()
	holdLimitClock(t, artifactSamples)
	for range artifactSampleMost {
		if !artifactSamples.allow(id) {
			t.Fatal("the minute is spent early")
		}
	}
	code, out := post(map[string]any{"op": "send", "thread": "main", "text": "go"})
	if code != 429 || errCode(out) != "rate_limited" {
		t.Fatalf("a turn past the minute's calls: %d %v, want 429 rate_limited", code, out)
	}
	if r, w := sampleQueueNow(id); r != 0 || w != 0 {
		t.Fatalf("a refused turn keeps its place: %d running, %d waiting", r, w)
	}
}

// A long thread sends the model what one sample call may carry, the
// newest first, not every message it ever kept on every turn.
func TestArtifactSessionSendsWhatACallMayCarry(t *testing.T) {
	id, post, up := sessionPage(t)
	up.release()
	for i := range 12 {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		if _, err := artifact.SessionAppend(id, artifact.SessionMessage{Thread: "main", Role: role, Text: fmt.Sprintf("%02d", i) + strings.Repeat("x", 50<<10)}); err != nil {
			t.Fatal(err)
		}
	}
	if code, out := post(map[string]any{"op": "send", "thread": "main", "text": "now"}); code != 200 {
		t.Fatalf("send: %d %v", code, out)
	}
	soon(t, "the turn answered", func() bool { return sessionStatus(id, "main") == "done" })
	up.Lock()
	defer up.Unlock()
	if len(up.bodies) != 1 {
		t.Fatalf("%d calls to the model, want 1", len(up.bodies))
	}
	size, first, last := 0, "", ""
	msgs, _ := up.bodies[0]["messages"].([]any)
	for i, m := range msgs {
		m := m.(map[string]any)
		if i == 0 {
			first, _ = m["role"].(string)
		}
		blocks, _ := m["content"].([]any)
		for _, b := range blocks {
			text, _ := b.(map[string]any)["text"].(string)
			size += len(text)
			last = text
		}
	}
	if size > artifactSampleText || size < artifactSampleText/2 {
		t.Errorf("the turn carries %d KiB of the thread, want its newest, at most %d KiB", size>>10, artifactSampleText>>10)
	}
	if first != "user" || last != "now" {
		t.Errorf("the turn starts with %q's and ends in %.10q, want the viewer's and the new message", first, last)
	}
}
