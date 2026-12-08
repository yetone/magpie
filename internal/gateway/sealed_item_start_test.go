package gateway

// The speed a reply is timed from when its reasoning item opens with a
// vendor's stand-in encrypted_content (sealed, started, unseenReasoning)
// Not the sealed_*_test.go files' sealed subagent tasks

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// atMs is a vendor that streams a capture's events at the times they came,
// at_ms from the request, as testdata records them
type atMs struct{ events []atMsEvent }

type atMsEvent struct {
	At   int64           `json:"at_ms"`
	Data json.RawMessage `json:"data"`
}

func (a *atMs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flush := func() { w.(http.Flusher).Flush() }
	flush()
	start := time.Now()
	for _, e := range a.events {
		if d := time.Until(start.Add(time.Duration(e.At) * time.Millisecond)); d > 0 {
			time.Sleep(d)
		}
		w.Write([]byte("data: "))
		w.Write(e.Data)
		w.Write([]byte("\n\n"))
		flush()
	}
}

// A reasoning item's start carries the vendor's opaque encrypted_content,
// and its summary then streams: the item still showed when the reasoning
// began. Read as sealed, the start was thrown away and the reply timed from
// its request going out (unseenReasoning), which counts the vendor's whole
// wait — WorkBuddy's DeepSeek, from 12-01, read 215 tok/s as 100. The
// stream is a real one, testdata/workbuddy-responses-item-start.json
func TestReasoningItemStartWithEncryptedContentIsASign(t *testing.T) {
	raw, err := os.ReadFile("testdata/workbuddy-responses-item-start.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Source string `json:"source"`
		Record struct {
			Out       int `json:"out"`
			Reasoning int `json:"reasoning"`
		} `json:"record"`
		Events []atMsEvent `json:"events"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Events) < 2 || fixture.Events[0].At <= 0 {
		t.Fatalf("the fixture of %q has no timed events", fixture.Source)
	}
	fresh(t)
	up := httptest.NewServer(&atMs{events: fixture.Events})
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Responses: up.URL + "/v1", Key: "k", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":"hi"}`)))
	u := lastUsage(t)
	if rec.Code != 200 || u.Output != fixture.Record.Out || u.Reasoning != fixture.Record.Reasoning {
		t.Fatalf("%d %+v %s", rec.Code, u, rec.Body)
	}
	// the vendor's first event is the earliest the reply could have begun to
	// reason; its item's start cannot come before it, nor after its content
	lead := fixture.Events[0].At
	if u.FirstReasoning < lead || u.FirstReasoning > u.TTFT {
		t.Fatalf("a reasoning item's start timed from %d ms, its request at 0, the vendor's first event at %d, its first content at %d: %+v", u.FirstReasoning, lead, u.TTFT, u)
	}
	if n, w := u.Decode(); n != fixture.Record.Out || w != u.Millis-u.FirstReasoning {
		t.Fatalf("speed %d/%d; want all %d over the %d ms from the item's start: %+v", n, w, fixture.Record.Out, u.Millis-u.FirstReasoning, u)
	}
	r := lastRoute(s)
	if r.FirstReasoning != u.FirstReasoning || len(r.Tries) != 1 {
		t.Fatalf("the trace's first reasoning %d, the record's %d: %+v", r.FirstReasoning, u.FirstReasoning, r)
	}
}

// A reply translated for a Chat client is still timed from its request,
// whatever its item's start said: there the marks are the translator's
// (`translated`), a separate rule this doesn't touch (reasoningMs)
func TestTranslatedReplyStaysTimedFromItsRequest(t *testing.T) {
	raw, err := os.ReadFile("testdata/workbuddy-responses-item-start.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Source string      `json:"source"`
		Events []atMsEvent `json:"events"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	fresh(t)
	up := httptest.NewServer(&atMs{events: fixture.Events})
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Responses: up.URL + "/v1", Key: "k", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`)))
	u := lastUsage(t)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if u.FirstReasoning >= fixture.Events[0].At {
		t.Fatalf("a translated reply timed from its item's start, %d ms, the vendor's first event at %d: %+v", u.FirstReasoning, fixture.Events[0].At, u)
	}
}

// Which starts tell when a sealed reply began (started, unseenReasoning): a
// start that then streamed its reasoning does, one that showed nothing of it
// does not, and a sealed item's encrypted content that happens to spell an
// event's name is still no start
func TestSealedItemStartTellsWhen(t *testing.T) {
	sealed := `data: {"type":"response.output_item.added","item":{"id":"rs_1","type":"reasoning","status":"in_progress","summary":[],"encrypted_content":"9cbf873a-6a3f-4144-af27-338b6214348e-0"}}`
	for _, c := range []struct {
		name    string
		events  []string
		counted int
		unseen  bool
	}{
		{"a start, then its summary", []string{
			sealed,
			`data: {"type":"response.reasoning_summary_text.delta","delta":"We need answer."}`,
		}, 400, false},
		{"a start that showed nothing after it", []string{
			sealed,
			`data: {"type":"response.output_text.delta","delta":"ok"}`,
		}, 400, true},
		{"a seal whose bytes spell a start", []string{
			`data: {"type":"response.output_item.done","item":{"id":"rs_2","type":"reasoning","status":"completed","summary":[],"encrypted_content":"opaque-output_item.added-opaque"}}`,
		}, 400, true},
		{"a start after the first content", []string{
			`data: {"type":"response.output_text.delta","delta":"Let me check"}`,
			sealed,
			`data: {"type":"response.reasoning_summary_text.delta","delta":"We need answer."}`,
		}, 400, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := firstToken{start: time.Now().Add(-time.Second)}
			for i, ev := range c.events {
				f.start = time.Now().Add(-time.Second - time.Duration(i)*150*time.Millisecond)
				f.see([]byte(ev + "\n\n"))
			}
			if got := f.unseenReasoning(c.counted); got != c.unseen {
				t.Fatalf("unseen=%v; want %v (shown %d bytes, counted %d, sign %d, marked %v, sealed %v)", got, c.unseen, f.shown, c.counted, f.reasoningMs(), f.marked, f.sealed)
			}
		})
	}
}
