package gateway

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// m4Refusal is MiniMax-M4's answer to thinking disabled or effort none,
// as MiniMax's text generation guide gives it (Limitations: "Sending
// thinking: {"type": "disabled"} or effort: "none" returns 400"), in the
// Messages error envelope MiniMax's #1141 refusal came in.
const m4Refusal = `{"type":"error","error":{"type":"invalid_request_error","message":"model \"MiniMax-M4\" requires adaptive thinking"}}`

// restCount is how many rests the package has recorded.
func restCount() int {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	return len(restingUntil.m)
}

// The refusals of thinking off that were read as some other 400: MiniMax-M4
// names no "disabled" (xMopf7RF on X), and a relay says only "unsupported
// thinking.type" (#9833). A 400 about something else, or MiniMax's own
// refusal of a budget (adaptiveNeededRefusal's), is not one.
func TestThinkingOffRefusalWords(t *testing.T) {
	for _, c := range []struct {
		body string
		want bool
	}{
		{m4Refusal, true},
		{`{"error":{"message":"model \"MiniMax-M4\" requires adaptive thinking","type":"invalid_request_error"}}`, true},
		{`{"type":"error","error":{"type":"invalid_request_error","message":"unsupported thinking.type"}}`, true},
		{`{"type":"error","error":{"type":"invalid_request_error","message":"invalid params, max_tokens must be less than 8192 (2013)"}}`, false},
		{`{"type":"error","error":{"type":"invalid_request_error","message":"unsupported tool_choice.type"}}`, false},
	} {
		if got := refusesThinkingOff([]byte(c.body)); got != c.want {
			t.Errorf("refusesThinkingOff(%s) = %v", c.body, got)
		}
		if got := needsReasoning("none", []byte(c.body)); got != (c.want && !strings.Contains(c.body, "thinking.type")) {
			t.Errorf("needsReasoning(none, %s) = %v", c.body, got)
		}
	}
	// asked thinking on, the same words are about the budget, not off
	if needsReasoning("high", []byte(m4Refusal)) {
		t.Error("an effort high read as reasoning off refused")
	}
}

// Claude Code turns thinking off for a title or an auto mode check, and
// magpie turns it off for a vendor's model that thinks unless told not
// to. MiniMax-M4 and GLM-5.4 can't: they turn it away, and left to
// themselves think at their highest (max). The request is asked again once
// with the lowest level the model thinks at in output_config.effort, and so
// from then on, with no 400 first; nobody rests, as the refusal is of the
// model and the request (xMopf7RF on X).
func TestAnthropicPassthroughCantTurnOffThinksAtItsLeast(t *testing.T) {
	for _, c := range []struct {
		name   string
		levels []string
		want   string
	}{
		{"MiniMax-M4's levels", []string{"low", "medium", "high", "xhigh", "max"}, "low"},
		{"none low", []string{"medium", "high", "max"}, "medium"},
		{"unknown", nil, "low"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var sent []string
			f := &fake{t: t, ctype: "application/json", reply: `{"id":"msg","type":"message","content":[]}`}
			f.refuse = func(b []byte) (int, string) {
				sent = append(sent, string(b))
				if bytes.Contains(b, []byte(`"disabled"`)) {
					return 400, m4Refusal
				}
				return 0, ""
			}
			setup(t, provider.Anthropic, f)
			if c.levels != nil {
				if err := provider.SetModelEfforts("fake/m1", c.levels); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			title := `{"model":"m1","max_tokens":64,"output_config":{"effort":"high"},"messages":[{"role":"user","content":"title?"}]}`
			for turn, calls := range []int{2, 1} {
				sent = nil
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(title)))
				if rec.Code != 200 || len(sent) != calls {
					t.Fatalf("turn %d: %d %s after %d calls", turn+1, rec.Code, rec.Body, len(sent))
				}
				last := sent[len(sent)-1]
				var v struct {
					Thinking     json.RawMessage `json:"thinking"`
					OutputConfig struct {
						Effort string `json:"effort"`
					} `json:"output_config"`
				}
				json.Unmarshal([]byte(last), &v)
				if v.Thinking != nil || v.OutputConfig.Effort != c.want || !strings.Contains(last, `"title?"`) {
					t.Errorf("turn %d: sent %s, want no thinking and effort %s", turn+1, last, c.want)
				}
			}
			if n := restCount(); n != 0 {
				t.Errorf("%d rests after a refusal of the model's thinking off", n)
			}
		})
	}
}

// A model that takes thinking off still has it off, beside one on the same
// provider that turned it away: what is learned is the model's.
func TestAnthropicPassthroughThinkingOffKeptWhereTaken(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"msg","type":"message","content":[]}`}
	f.refuse = func(b []byte) (int, string) {
		if bytes.Contains(b, []byte(`"model":"m1"`)) && bytes.Contains(b, []byte(`"disabled"`)) {
			return 400, m4Refusal
		}
		return 0, ""
	}
	up := setup(t, provider.Anthropic, f)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1", "m2"}, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	s := New()
	ask := func(model string) {
		t.Helper()
		f.calls = 0
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"`+model+`","max_tokens":64,"output_config":{"effort":"high"},"messages":[{"role":"user","content":"title?"}]}`)))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", model, rec.Code, rec.Body)
		}
	}
	ask("m1")
	if f.calls != 2 {
		t.Fatalf("m1 asked %d times", f.calls)
	}
	for range 2 {
		ask("m2")
		if f.calls != 1 || !bytes.Contains(f.got, []byte(`"thinking":{"type":"disabled"}`)) || !bytes.Contains(f.got, []byte(`"effort":"high"`)) {
			t.Fatalf("m2 after %d calls sent %s", f.calls, f.got)
		}
	}
}

// The same refusal on the other routes: a Responses client's effort none
// translated to Messages (thinking turned back on at the least), and a
// Chat client's reasoning_effort none relayed, asked again at the model's
// lowest (MiniMax's Chat API says the same words, its guide's Limitations:
// thinking disabled "or effort none").
func TestCantTurnOffOnEveryRoute(t *testing.T) {
	t.Run("translated to Messages", func(t *testing.T) {
		translatedThinkingOffRefused(t, `model \"MiniMax-M4\" requires adaptive thinking`)
	})
	const refusal = `{"error":{"message":"model \"MiniMax-M4\" requires adaptive thinking","type":"invalid_request_error"}}`
	// Translated, a Responses client's none goes to Chat as low where the
	// model's levels don't say it stops (effortOf), so it is never refused.
	for _, c := range []struct {
		name, path, body string
		turns            []string
	}{
		{"relayed Chat", "/v1/chat/completions", `{"model":"m1","stream":true,"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"none"}`, []string{"none,low", "low"}},
		{"translated to Chat", "/v1/responses", `{"model":"m1","stream":true,"input":"hi","reasoning":{"effort":"none"}}`, []string{"low", "low"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var sent []string
			f := &fake{t: t, reply: chatHi}
			f.refuse = func(b []byte) (int, string) {
				var v struct {
					Effort string `json:"reasoning_effort"`
				}
				json.Unmarshal(b, &v)
				sent = append(sent, v.Effort)
				if v.Effort == "none" {
					return 400, refusal
				}
				return 0, ""
			}
			setup(t, provider.Chat, f)
			s := New()
			for turn, want := range c.turns {
				sent = nil
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(c.body)))
				if rec.Code != 200 {
					t.Fatalf("turn %d: %d %s", turn+1, rec.Code, rec.Body)
				}
				if strings.Join(sent, ",") != want {
					t.Errorf("turn %d: reasoning_effort sent %v, want %s", turn+1, sent, want)
				}
			}
			if n := restCount(); n != 0 {
				t.Errorf("%d rests", n)
			}
		})
	}
}

// A Chat model that takes reasoning off still gets none.
func TestChatReasoningOffKeptWhereTaken(t *testing.T) {
	var sent []string
	f := &fake{t: t, reply: chatHi}
	f.refuse = func(b []byte) (int, string) {
		var v struct {
			Effort string `json:"reasoning_effort"`
		}
		json.Unmarshal(b, &v)
		sent = append(sent, v.Effort)
		return 0, ""
	}
	setup(t, provider.Chat, f)
	if err := provider.SetModelEfforts("fake/m1", []string{"none", "low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m1","stream":true,"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"none"}`)))
	if rec.Code != 200 || strings.Join(sent, ",") != "none" {
		t.Fatalf("%d, reasoning_effort sent %v", rec.Code, sent)
	}
}

// A title Claude Code sends MiniMax-M4 with no effort of its own: refused
// thinking off, it is asked again at its least in output_config.effort,
// where M4 reads it, not left to its default max (xMopf7RF on X).
func TestCantTurnOffAskedLeastWhereNoEffortSent(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"msg","type":"message","content":[]}`}
	f.refuse = func(b []byte) (int, string) {
		if bytes.Contains(b, []byte(`"disabled"`)) {
			return 400, m4Refusal
		}
		return 0, ""
	}
	up := setup(t, provider.Anthropic, f)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"MiniMax-M4"}, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"MiniMax-M4","max_tokens":64,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"title?"}]}`)))
	if rec.Code != 200 || f.calls != 2 {
		t.Fatalf("%d %s after %d calls", rec.Code, rec.Body, f.calls)
	}
	if bytes.Contains(f.got, []byte(`"thinking"`)) || !bytes.Contains(f.got, []byte(`"output_config":{"effort":"low"}`)) {
		t.Errorf("sent %s, want no thinking and output_config.effort low", f.got)
	}
}
