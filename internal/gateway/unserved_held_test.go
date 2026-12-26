package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const kiroInvalidModel404 = `{"type":"error","error":{"type":"not_found_error","message":"Invalid model ID: claude-opus-4.7 (INVALID_MODEL_ID)"}}`

// AlanOpsLab (plugins#2780): a lone provider answering 404 INVALID_MODEL_ID
// never rested and was never held, so a retrying client hit the vendor 29
// times in a minute against the same dead model. Now the last candidate rests
// for that model alone, asks once more to confirm (preserving single-channel
// relay resilience and TestClaudeModelNotFoundSaysWhyNotPassedOn), and then
// answers locally with Retry-After until the backoff rest ends.
func TestUnservedModelHeldAfterConfirmation(t *testing.T) {
	fresh(t)
	var badAsks, goodAsks atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model == "claude-sonnet-5" {
			goodAsks.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(chatOK))
			return
		}
		badAsks.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(kiroInvalidModel404))
	}))
	t.Cleanup(srv.Close)

	if err := provider.Save(provider.Provider{
		ID: "kiro-mock", Name: "Kiro", Chat: srv.URL + "/v1", Key: "k",
		Models: []string{"claude-opus-4.7", "claude-sonnet-5"},
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	post := func(model string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		body := `{"model":"` + model + `","messages":[{"role":"user","content":"hi"}]}`
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)))
		return rec
	}

	// Simulate the 29 retries in ~1 minute from plugins#2780.
	for i := range 29 {
		rec := post("kiro-mock/claude-opus-4.7")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("ask %d: status %d, want 404 (%s)", i+1, rec.Code, rec.Body)
		}
		if i == 0 {
			if ra := rec.Header().Get("Retry-After"); ra != "" {
				t.Errorf("ask 1: unexpected Retry-After %q before confirmation", ra)
			}
		} else {
			ra, err := strconv.Atoi(rec.Header().Get("Retry-After"))
			if err != nil || ra <= 0 {
				t.Errorf("ask %d: Retry-After %q, want positive seconds", i+1, rec.Header().Get("Retry-After"))
			}
		}
		if i >= 2 {
			body := rec.Body.String()
			if !strings.Contains(body, "Invalid model ID: claude-opus-4.7 (INVALID_MODEL_ID)") ||
				!strings.Contains(body, "(model not served: not asked again before ") {
				t.Errorf("ask %d: held body = %s", i+1, body)
			}
			// call.Error must not double the provider prefix.
			r := s.trace.routes[len(s.trace.routes)-1]
			if strings.Contains(r.Tries[0].Error, "Kiro: Kiro:") {
				t.Errorf("ask %d: doubled provider prefix in trace error: %q", i+1, r.Tries[0].Error)
			}
		}
	}
	if got := badAsks.Load(); got != 2 {
		t.Fatalf("upstream asked %d times across 29 calls, want 2 (initial + 1 confirmation)", got)
	}

	// Sibling model on the same provider is unaffected.
	if rec := post("kiro-mock/claude-sonnet-5"); rec.Code != http.StatusOK || goodAsks.Load() != 1 {
		t.Fatalf("sibling model: status %d, goodAsks %d, body %s", rec.Code, goodAsks.Load(), rec.Body)
	}

	// Once the 1-minute rest expires, 1 probe goes through; if it still
	// answers 404, Failures climbs to 2 and it holds immediately (no extra
	// confirmation ask).
	restingUntil.Lock()
	restingUntil.m["kiro-mock/claude-opus-4.7"] = time.Now().Add(-time.Second)
	restingUntil.Unlock()

	if rec := post("kiro-mock/claude-opus-4.7"); rec.Code != http.StatusNotFound {
		t.Fatalf("probe after expiry: status %d (%s)", rec.Code, rec.Body)
	}
	if got := badAsks.Load(); got != 3 {
		t.Fatalf("after 1m expiry probe: upstream asked %d times, want 3", got)
	}
	if rec := post("kiro-mock/claude-opus-4.7"); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "(model not served: not asked again before ") {
		t.Fatalf("follow-up after 2nd-rung 404: status %d (%s)", rec.Code, rec.Body)
	}
	if got := badAsks.Load(); got != 3 {
		t.Fatalf("second rung did not hold immediately: upstream asked %d times, want 3", got)
	}

	// "Try now" (Unrest) lifts the hold and probes immediately.
	if !s.Unrest("kiro-mock/claude-opus-4.7") {
		t.Fatalf("Unrest returned false for resting model")
	}
	if rec := post("kiro-mock/claude-opus-4.7"); rec.Code != http.StatusNotFound {
		t.Fatalf("after Unrest: status %d (%s)", rec.Code, rec.Body)
	}
	if got := badAsks.Load(); got != 4 {
		t.Fatalf("after Unrest: upstream asked %d times, want 4", got)
	}
}

// A Remote magpie's unserved rest (Rest.there) is never held locally: the
// remote magpie holds its own rests and what it serves under a name can change
// at any moment.
func TestUnservedHeldSkipsRemoteMagpie(t *testing.T) {
	fresh(t)
	c := candidate{
		p:     provider.Provider{ID: "remote", Name: "Remote"},
		model: "kiro/claude-opus-4.7",
		rest:  "remote",
	}
	restingUntil.Lock()
	until := time.Now().Add(time.Minute)
	restingUntil.m[c.restID()] = until
	restingUntil.note[c.restID()] = Rest{
		Why:      failOther,
		Status:   http.StatusNotFound,
		By:       "backoff",
		Until:    until,
		Key:      c.restID(),
		Model:    c.model,
		unserved: true,
		said:     "Invalid model ID: claude-opus-4.7 (INVALID_MODEL_ID)",
		there:    true,
	}
	restingUntil.Unlock()

	if _, _, ok := unservedHeld([]candidate{c}); ok {
		t.Fatalf("unservedHeld held a remote magpie's rest (Rest.there)")
	}
	if unservedResting(&c) {
		t.Fatalf("unservedResting true for a remote magpie's rest (Rest.there)")
	}
}

// In a group where one member is resting on a vendor-timed 429 and another is
// confirmed unserved (404), neither upstream is hammered and the agent gets
// the timed 429 (the member that serves the model), not the dead member's 404.
// When all members of a group are confirmed unserved, retries are held locally.
func TestUnservedHeldInGroupWithTimedRest(t *testing.T) {
	fresh(t)
	a := &scripted{
		limited: http.Header{"Retry-After": {"300"}},
		replies: []reply{
			{http.StatusTooManyRequests, "", `{"error":{"message":"rate limited"}}`},
		},
	}
	b := &scripted{replies: []reply{
		{http.StatusNotFound, "", kiroInvalidModel404},
		{http.StatusNotFound, "", kiroInvalidModel404},
	}}
	scriptedOn(t, "pa", provider.Chat, a)
	scriptedOn(t, "pb", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{
		Name:    "Opus",
		Members: []string{"pa/m", "pb/m"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	s := New()

	// Request 1: pa 429 (Retry-After: 300) -> fails over to pb -> pb 404 (1st unserved, noteLacks(pb)).
	code, _ := postAs(t, s, "", `{"model":"group/opus","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusNotFound || a.n != 1 || b.n != 1 {
		t.Fatalf("req 1: code %d, pa %d, pb %d", code, a.n, b.n)
	}
	// Request 2..5: pb is marked lacking so probeLeft keeps only pa (resting on timed 429);
	// timedHeld answers pa's 429 immediately without asking either pa or pb.
	for i := range 4 {
		code, body := postAs(t, s, "", `{"model":"group/opus","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusTooManyRequests || !strings.Contains(body, "rate limited") {
			t.Fatalf("req %d: code %d, body %s", i+2, code, body)
		}
	}
	if a.n != 1 || b.n != 1 {
		t.Fatalf("group asked upstreams again: pa %d, pb %d (want 1, 1)", a.n, b.n)
	}

	// Now test a 400 invalid_model (e.g., ModelScope/relay) confirming once
	// then holding at 400.
	c := &scripted{replies: []reply{
		{http.StatusBadRequest, "", modelscopeNoProvider400},
		{http.StatusBadRequest, "", modelscopeNoProvider400},
		{http.StatusBadRequest, "", modelscopeNoProvider400},
	}}
	scriptedOn(t, "pc", provider.Chat, c)
	for i := range 5 {
		code, body := postAs(t, s, "", `{"model":"pc/m","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusBadRequest {
			t.Fatalf("400 ask %d: code %d, body %s", i+1, code, body)
		}
		if i >= 2 && !strings.Contains(body, "(model not served: not asked again before ") {
			t.Fatalf("400 ask %d not held: %s", i+1, body)
		}
	}
	if c.n != 2 {
		t.Fatalf("400 unserved asked %d times across 5 calls, want 2", c.n)
	}
}

// When every member of a group answers 404 INVALID_MODEL_ID, each member is
// confirmed once and then subsequent retries are answered locally without
// hitting either upstream.
func TestUnservedHeldAllGroupMembersUnserved(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{
		{http.StatusNotFound, "", kiroInvalidModel404},
		{http.StatusNotFound, "", kiroInvalidModel404},
		{http.StatusNotFound, "", kiroInvalidModel404},
	}}
	b := &scripted{replies: []reply{
		{http.StatusNotFound, "", kiroInvalidModel404},
		{http.StatusNotFound, "", kiroInvalidModel404},
		{http.StatusNotFound, "", kiroInvalidModel404},
	}}
	scriptedOn(t, "ga", provider.Chat, a)
	scriptedOn(t, "gb", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{
		Name:    "AllDead",
		Members: []string{"ga/m", "gb/m"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for i := range 10 {
		code, body := postAs(t, s, "", `{"model":"group/alldead","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusNotFound {
			t.Fatalf("ask %d: status %d (%s)", i+1, code, body)
		}
		if i >= 3 && !strings.Contains(body, "(model not served: not asked again before ") {
			t.Fatalf("ask %d not held: %s", i+1, body)
		}
	}
	if a.n != 2 || b.n != 2 {
		t.Fatalf("group asked upstreams ga=%d gb=%d across 10 calls, want 2 and 2", a.n, b.n)
	}
}
