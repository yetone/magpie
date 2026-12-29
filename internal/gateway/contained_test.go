package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A panic in a goroutine the gateway starts ended magpie, every request in
// flight with it. Each of these broke the test program itself (#11727).

func TestPagesWorkPanicEndsThatWork(t *testing.T) {
	said := keepLog(t)
	var w pageWork
	w.Go("a page's send", func() { panic("broken at once") })
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	if still := w.wait(ctx); len(still) != 0 {
		t.Fatalf("still going: %q", still)
	}
	if s := said.String(); !strings.Contains(s, "a page's send panicked: broken at once") {
		t.Fatalf("the log doesn't say what broke: %q", s)
	}
}

func TestLoopPanicEndsThatLoop(t *testing.T) {
	keepLog(t)
	var l loops
	ran := make(chan struct{})
	l.Go("a loop", func() { panic("broken at once") })
	l.Go("another", func() { close(ran) })
	select {
	case <-ran:
	case <-time.After(20 * time.Second):
		t.Fatal("the other loop never ran")
	}
	if still := l.end(); len(still) != 0 {
		t.Fatalf("still running: %q", still)
	}
}

func TestLookAtReplyPanicLetsItEnd(t *testing.T) {
	keepLog(t)
	began := make(chan struct{})
	end := onceIn(0, func(<-chan struct{}) { close(began); panic("broken at once") })
	<-began
	over := make(chan struct{})
	go func() { end(); close(over) }()
	select {
	case <-over:
	case <-time.After(20 * time.Second):
		t.Fatal("the reply waits for a look that broke")
	}
}

func TestKeepThroughSilencePanicLetsItEnd(t *testing.T) {
	keepLog(t)
	var mu sync.Mutex
	began := make(chan struct{})
	_, stop := keepThroughSilence(time.Millisecond, &mu, func() { close(began); panic("broken at once") })
	<-began
	over := make(chan struct{})
	go func() { stop(); mu.Lock(); mu.Unlock(); close(over) }()
	select {
	case <-over:
	case <-time.After(20 * time.Second):
		t.Fatal("the reply waits for its keeping alive, which broke")
	}
}

func TestDrawingPanicIsAFailedCall(t *testing.T) {
	keepLog(t)
	s := &Server{}
	j := s.imageMCPStart("k", nil, func() map[string]any { panic("broken at once") })
	select {
	case <-j.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the drawing never ended")
	}
	b, _ := json.Marshal(j.result)
	if j.result["isError"] != true || !strings.Contains(string(b), errBroke.Error()) {
		t.Fatalf("the call was told %s", b)
	}
}

func TestImageRefitPanicLeavesThatImage(t *testing.T) {
	keepLog(t)
	jobs := []fitJob{
		{url: "data:image/png;base64,AAAA", key: [32]byte{1}, refit: func(string, imageLimits) fitEntry { panic("broken at once") }},
		{url: "data:image/png;base64,BBBB", key: [32]byte{2}, refit: func(string, imageLimits) fitEntry { return fitEntry{data: []byte("made")} }},
	}
	made := map[[32]byte]*fitEntry{{1}: {}, {2}: {}}
	over := make(chan struct{})
	go func() { fitBatch(t.Context(), jobs, []int{0, 1}, made); close(over) }()
	select {
	case <-over:
	case <-time.After(20 * time.Second):
		t.Fatal("the request waits for an image that broke")
	}
	if made[[32]byte{1}].data != nil || string(made[[32]byte{2}].data) != "made" {
		t.Fatalf("made %q and %q", made[[32]byte{1}].data, made[[32]byte{2}].data)
	}
}

// searchesOnce answers a request with one web_fetch call, then with what
// the fetch gave it.
func searchesOnce(seen *string, second func()) round {
	n := 0
	return func(_ context.Context, req *Request) (<-chan Event, int, string) {
		n++
		out := make(chan Event, 8)
		defer close(out)
		if n == 1 {
			name := req.Tools[len(req.Tools)-1].Name
			out <- Event{Kind: KToolStart, ID: "c1", Name: name}
			out <- Event{Kind: KToolArgs, Text: `{"url":"https://example.com/"}`}
			out <- Event{Kind: KStop, Stop: "tool_use"}
			return out, 200, ""
		}
		if second != nil {
			second()
		}
		for _, m := range req.Messages {
			for _, p := range m.Parts {
				if p.Kind == ToolResult {
					*seen = p.Text
				}
			}
		}
		out <- Event{Kind: KText, Text: "all the same"}
		out <- Event{Kind: KStop, Stop: "end_turn"}
		return out, 200, ""
	}
}

func searchReplyBody(t *testing.T, ask round, fetch fetchRoundFunc) string {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/messages", nil)
	req := &Request{Model: "m", Stream: true, Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "read it"}}}}}
	(&Server{}).searchReplyWith(w, r, provider.Anthropic, provider.Provider{ID: "p"}, req, &Usage{}, ask, false, fetch)
	return w.Body.String()
}

func TestFetchPanicIsAFailedFetch(t *testing.T) {
	keepLog(t)
	var seen string
	got := searchReplyBody(t, searchesOnce(&seen, nil), func(context.Context, fetchArgs) (string, error) { panic("broken at once") })
	if !strings.Contains(seen, errBroke.Error()) || !strings.Contains(got, "all the same") {
		t.Fatalf("the model was told %q, and the client %s", seen, got)
	}
}

func TestSearchRoundPanicEndsThatReply(t *testing.T) {
	keepLog(t)
	var seen string
	got := searchReplyBody(t, searchesOnce(&seen, func() { panic("broken at once") }),
		func(context.Context, fetchArgs) (string, error) { return "a page", nil })
	if !strings.Contains(got, errBroke.Error()) {
		t.Fatalf("the client was told %s", got)
	}
}

func TestBrokenSaysNothingOfAWorkThatHeld(t *testing.T) {
	said := keepLog(t)
	mine := errors.New("mine")
	if err := unbroken("a", func() error { return mine }); err != mine {
		t.Fatalf("got %v", err)
	}
	if err := unbroken("a", func() error { return nil }); err != nil {
		t.Fatalf("got %v", err)
	}
	if err := unbroken("a", func() error { panic("b") }); err != errBroke {
		t.Fatalf("got %v", err)
	}
	if n := strings.Count(said.String(), " panicked: "); n != 1 {
		t.Fatalf("%d panics said, want 1", n)
	}
}

// A schema's "type" may be a list: "string or null" in two branches that
// name one property was compared as a value, which panics on a list.
func TestCopilotShapesTypeListInTwoBranches(t *testing.T) {
	in := `{"type":"object","properties":{"f":{"anyOf":[
		{"type":"object","properties":{"id":{"type":["string","null"],"enum":["a"]}},"required":["id"]},
		{"type":"object","properties":{"id":{"type":["string","null"],"enum":["b"]}},"required":["id"]}]}}}`
	body := `{"model":"gemini-4-neon","tools":[{"type":"function","function":{"name":"t","parameters":` + in + `}}]}`
	got := string(copilotGeminiToolShapes(provider.Provider{Account: &provider.Account{Agent: "copilot"}}, provider.Chat, []byte(body)))
	if !json.Valid([]byte(got)) || !strings.Contains(got, `"a"`) || !strings.Contains(got, `"b"`) {
		t.Fatalf("shaped as %s", got)
	}
}

// Two nested tools whose names are objects were compared as map keys are.
func TestNestedToolsWithAnObjectName(t *testing.T) {
	name := func(n string) map[string]any { return map[string]any{"name": map[string]any{"n": n}} }
	space := func(tools ...any) map[string]any {
		return map[string]any{"type": "namespace", "name": "s", "tools": tools}
	}
	tools := []any{space(name("a"), map[string]any{"name": "a"}, "a", nil)}
	have := toolsByName(tools)
	tools = addTool(tools, have, space(name("a"), name("b"), map[string]any{"name": "a"}, map[string]any{"name": "b"}, "b"))
	got, _ := marshalPlain(tools)
	want := `[{"name":"s","tools":[{"name":{"n":"a"}},{"name":"a"},"a",null,{"name":{"n":"b"}},{"name":"b"}],"type":"namespace"}]`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
