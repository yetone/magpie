package gateway

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

type usageEvent struct {
	name, id string
	page     usageapi.FeedResult
	raw      string
}

// usageEvents reads a usage stream's events, heartbeats too, until it ends.
func usageEvents(t *testing.T, body io.Reader) <-chan usageEvent {
	t.Helper()
	c := make(chan usageEvent, 64)
	go func() {
		defer close(c)
		scan := bufio.NewScanner(body)
		scan.Buffer(nil, 1<<20)
		var ev usageEvent
		for scan.Scan() {
			line := scan.Text()
			switch {
			case strings.HasPrefix(line, "id: "):
				ev.id = line[4:]
			case strings.HasPrefix(line, "event: "):
				ev.name = line[7:]
			case strings.HasPrefix(line, "data: "):
				ev.raw = line[6:]
				if ev.name == "rows" {
					json.Unmarshal([]byte(ev.raw), &ev.page)
				}
			case line == "":
				c <- ev
				ev = usageEvent{}
			}
		}
	}()
	return c
}

func openUsageStream(t *testing.T, url, lastID string, hdr ...string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// nextRows is the stream's next event, which must be rows and come before
// any heartbeat: a row is told once it is written, not when the stream
// next looks (#6060).
func nextRows(t *testing.T, events <-chan usageEvent, what string) usageEvent {
	t.Helper()
	select {
	case ev, ok := <-events:
		if !ok {
			t.Fatalf("%s: the stream ended", what)
		}
		if ev.name != "rows" {
			t.Fatalf("%s: %s came first (%s), not the row", what, ev.name, ev.raw)
		}
		if ev.id == "" || ev.id != ev.page.NextCursor {
			t.Fatalf("%s: the event's id %q is not its next_cursor %q", what, ev.id, ev.page.NextCursor)
		}
		return ev
	case <-time.After(routeEventsBeat - 3*time.Second):
		t.Fatalf("%s: nothing told before a heartbeat would be", what)
	}
	panic("unreached")
}

// LoneFireBlossom's dashboard (#6060) is told each request as a stream:
// a request magpie turns away itself (a 404 for a model it doesn't know,
// which no vendor was asked) arrives at once, as does a served one, with
// the feed's next cursor as the event's id; a reader that reconnects with
// Last-Event-ID is told exactly what it missed; a cursor the feed refuses
// is answered before the stream starts; another machine is refused it
// while magpie isn't shared, as the usage API is.
func TestUsageStreamTellsEachRowOnceWritten(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	usage.ResetFeedForTest()
	t.Cleanup(usage.ResetFeedForTest)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "k", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close) // after each stream's body is closed
	feedURL := srv.URL + "/v1/magpie/usage/requests"
	chat := func(model string, want int) {
		t.Helper()
		res, err := http.Post(srv.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s: %d %s, want %d", model, res.StatusCode, b, want)
		}
	}

	res := openUsageStream(t, feedURL+"?cursor=now", "", "Accept", "text/event-stream")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(res.Status, res.Header)
	}
	events := usageEvents(t, res.Body)

	chat("nobody/unknown-model", http.StatusNotFound)
	ev := nextRows(t, events, "a request turned away")
	if len(ev.page.Rows) != 1 || ev.page.Rows[0].Status != http.StatusNotFound || !ev.page.Rows[0].IsRejected() {
		t.Fatalf("the turned-away row: %s", ev.raw)
	}
	chat("plan/m1", 200)
	ev = nextRows(t, events, "a served request")
	if len(ev.page.Rows) != 1 || ev.page.Rows[0].Status != 200 || ev.page.Rows[0].Input != 30 || strings.Contains(ev.raw, `"client_ip"`) {
		t.Fatalf("the served row: %s", ev.raw)
	}
	last := ev.id
	res.Body.Close()

	// away for one call, back with the last id: that call alone
	chat("plan/m1", 200)
	again := openUsageStream(t, feedURL+"?stream=1", last)
	if again.StatusCode != 200 {
		t.Fatal(again.Status)
	}
	ev = nextRows(t, usageEvents(t, again.Body), "the call missed")
	if len(ev.page.Rows) != 1 || ev.page.Rows[0].Status != 200 || ev.page.Rows[0].ID == "" {
		t.Fatalf("on reconnecting: %s", ev.raw)
	}
	again.Body.Close()

	// a cursor the feed refuses, before any event
	bad := openUsageStream(t, feedURL, "not-a-cursor", "Accept", "text/event-stream")
	if b, _ := io.ReadAll(bad.Body); bad.StatusCode != 400 || !strings.Contains(string(b), "cursor_invalid") {
		t.Fatalf("a bad cursor: %d %s", bad.StatusCode, b)
	}

	// another machine, magpie not shared: refused, as the usage API is
	r := httptest.NewRequest("GET", "/v1/magpie/usage/requests?cursor=now&stream=1", nil)
	r.RemoteAddr = "192.168.1.20:5000"
	w := httptest.NewRecorder()
	lanGuard(s.Handler()).ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || strings.Contains(w.Header().Get("Content-Type"), "event-stream") {
		t.Fatalf("another machine: %d %s", w.Code, w.Body.String())
	}
}

// A stream ends when the gateway stops serving, as the route events do.
func TestUsageStreamEndsWithTheGateway(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	usage.ResetFeedForTest()
	t.Cleanup(usage.ResetFeedForTest)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	res := openUsageStream(t, srv.URL+"/v1/magpie/usage/requests?cursor=now", "", "Accept", "text/event-stream")
	if res.StatusCode != 200 {
		t.Fatal(res.Status)
	}
	events := usageEvents(t, res.Body)
	s.endStreams()
	select {
	case ev, ok := <-events:
		if ok {
			t.Fatalf("told %s after the gateway stopped", ev.name)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the stream outlived the gateway")
	}
}
