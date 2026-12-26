package gateway

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

type capacityRT func(*http.Request) (*http.Response, error)

func (f capacityRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Wolf-L (#10946): when magpie's local plugin host cannot admit a call
// (plugin.ErrTooManyCalls), a non-streaming POST /v1/responses request must
// return HTTP 503 identifying local plugin host capacity, record
// failLocalCapacity in the route log with no rest, and NEVER trigger a
// provider overload cooldown — so the very next request reaches the provider
// and succeeds with HTTP 200 instead of failing in 1ms with
// "(overloaded: not asked again before ...)".
func TestPluginCapacityReturns503AndNeverCoolsDownProvider(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{
		ID: "plugcap", Name: "PlugCap", Key: "k",
		Responses: "https://plugcap.example/v1",
		Models:    []string{"m1"},
	}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	s := New()
	s.client = &http.Client{Transport: capacityRT(func(r *http.Request) (*http.Response, error) {
		n := calls.Add(1)
		if n == 1 {
			return nil, plugin.ErrTooManyCalls
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"id":"resp_ok","object":"response","status":"completed","model":"m1","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"echo-ok"}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}`)),
		}, nil
	})}
	h := s.Handler()
	reqBody := `{"model":"plugcap/m1","stream":false,"input":"echo-ok"}`

	// First request hits local plugin host capacity saturation.
	w1 := httptest.NewRecorder()
	h.ServeHTTP(w1, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody)))
	if w1.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body: %s)", w1.Code, w1.Body.String())
	}
	if !strings.Contains(w1.Body.String(), plugin.ErrTooManyCalls.Error()) {
		t.Fatalf("body does not identify local capacity: %s", w1.Body.String())
	}
	if strings.Contains(w1.Body.String(), "overloaded: not asked again before") {
		t.Fatalf("local capacity error falsely triggered cooldown message: %s", w1.Body.String())
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls = %d, want 1 (must not retry saturated host in place)", got)
	}

	// Route log must record local_capacity with no Rest.
	s.trace.mu.Lock()
	routes := append([]*Route(nil), s.trace.routes...)
	s.trace.mu.Unlock()
	if len(routes) == 0 {
		t.Fatal("expected route log entry")
	}
	rt := routes[len(routes)-1]
	if len(rt.Tries) != 1 || rt.Tries[0].Status != http.StatusServiceUnavailable || rt.Tries[0].Fail != failLocalCapacity || rt.Tries[0].Rest != nil {
		t.Fatalf("route try = %+v, want status=503 fail=%q rest=nil", rt.Tries, failLocalCapacity)
	}
	if rt.Fail != "" && rt.Fail != failLocalCapacity {
		t.Fatalf("route fail = %q, want %q or empty", rt.Fail, failLocalCapacity)
	}

	// Provider must NOT be resting or held as overloaded.
	p, err := provider.Find("plugcap")
	if err != nil {
		t.Fatalf("provider missing: %v", err)
	}
	c := candidate{p: *p, model: "m1", rest: p.ID}
	if r, resting := restingOf(c); resting {
		t.Fatalf("provider rested after local capacity refusal: %+v", r)
	}
	if _, _, over := overloadHeld([]candidate{c}); over {
		t.Fatal("provider marked overloadHeld after local capacity refusal")
	}

	// Next request immediately succeeds — no cooldown.
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody)))
	if w2.Code != http.StatusOK {
		t.Fatalf("follow-up status = %d, want 200 (body: %s)", w2.Code, w2.Body.String())
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("follow-up calls = %d, want 2", got)
	}
}

// Non-streaming Responses through a streaming-only plugin account (gathered
// path) also reports HTTP 503 with failLocalCapacity and never matches
// vendorOverloaded or restAfterMarked (#10946).
func TestPluginCapacityGatheredNonStreamResponses(t *testing.T) {
	fresh(t)
	s := New()
	s.client = &http.Client{Transport: capacityRT(func(r *http.Request) (*http.Response, error) {
		return nil, plugin.ErrTooManyCalls
	})}
	p := provider.PluginForTest("plug-resp", "plug-resp")
	p.Responses = "https://plug-resp.example/v1"
	p.Account.Stream = true
	reqBody := []byte(`{"model":"plug-resp/m1","stream":false,"input":"hi"}`)
	if !gathers(p, provider.Responses, reqBody) {
		t.Fatal("expected gathers() to be true for streaming plugin account on non-streaming Responses")
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	call := &Call{From: provider.Responses, Model: "plug-resp/m1"}
	status, msg := s.attempt(rec, req, provider.Responses, p, "m1", reqBody, call)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("gathered status = %d, want 503 (msg: %s)", status, msg)
	}
	body := rec.Body.Bytes()
	if !pluginHostNoRoom(status, body) {
		t.Fatalf("pluginHostNoRoom false for %d %s", status, body)
	}
	if vendorOverloaded(status, body) {
		t.Fatalf("vendorOverloaded matched local capacity refusal: %s", body)
	}
	c := candidate{p: p, model: "m1", rest: p.ID}
	if overloadedFailure(&c, status, rec.Header(), body) {
		t.Fatalf("overloadedFailure matched local capacity refusal: %s", body)
	}
	if got := failure(status, body); got != failLocalCapacity {
		t.Fatalf("failure() = %q, want %q", got, failLocalCapacity)
	}
	if got := toldFail(&Try{Status: status, Error: msg}); got != failLocalCapacity {
		t.Fatalf("toldFail() = %q, want %q", got, failLocalCapacity)
	}
	rest := s.restAfter(&c, status, rec.Header(), body)
	if rest.By != "off" {
		t.Fatalf("restAfter = %+v, want By=off", rest)
	}
	if r, resting := restingOf(c); resting {
		t.Fatalf("candidate rested despite By=off: %+v", r)
	}
}

// nonPluginCandidates filters out other plugin candidates when the shared
// local plugin host is saturated, while preserving non-plugin fallbacks.
func TestPluginCapacitySkipsOtherPluginsKeepsDirect(t *testing.T) {
	p1 := candidate{p: provider.PluginForTest("plug-a", "plug-a"), model: "m1"}
	p2 := candidate{p: provider.PluginForTest("plug-b", "plug-b"), model: "m1"}
	direct := candidate{p: provider.Provider{ID: "direct", Name: "Direct", Responses: "https://direct.example/v1"}, model: "m1"}
	got := nonPluginCandidates([]candidate{p1, p2, direct})
	if len(got) != 1 || got[0].p.ID != "direct" {
		t.Fatalf("nonPluginCandidates = %+v, want only direct", got)
	}
}

// count_tokens hitting plugin.ErrTooManyCalls returns 503 without resting the
// provider (#10946).
func TestPluginCapacityCountTokensNoCooldown(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{
		ID: "plugct", Name: "PlugCT", Key: "k",
		Anthropic: "https://plugct.example",
		Models:    []string{"m1"},
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: capacityRT(func(r *http.Request) (*http.Response, error) {
		return nil, plugin.ErrTooManyCalls
	})}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/messages/count_tokens", strings.NewReader(`{"model":"plugct/m1","messages":[{"role":"user","content":"hi"}]}`)))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("count_tokens status = %d, want 503 (body: %s)", w.Code, w.Body.String())
	}
	p, _ := provider.Find("plugct")
	if r, resting := restingOf(candidate{p: *p, model: "m1", rest: p.ID}); resting {
		t.Fatalf("count_tokens rested provider on local capacity refusal: %+v", r)
	}
}
