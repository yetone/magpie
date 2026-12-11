package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// anthropicReasoningSent is the thinking and output_config.effort an Anthropic body
// carries, for a failure message and a check.
func anthropicReasoningSent(t *testing.T, body []byte) (thinking map[string]any, effort any) {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	thinking, _ = v["thinking"].(map[string]any)
	if oc, _ := v["output_config"].(map[string]any); oc != nil {
		effort = oc["effort"]
	}
	return thinking, effort
}

// #6621: output_config.effort sent beside no thinking, or thinking off,
// reaches a Claude that reads it without thinking (4.6 and later) as it
// was sent, when the request is rebuilt (a plugin's @ai-sdk/anthropic,
// a Chat client's). It was dropped, and Opus 5.5, asked thinking off, was
// sent low in place of the client's high. An older Claude and another
// vendor's model are sent no effort without thinking, as before.
func TestOutputEffortWithoutThinkingRebuilt(t *testing.T) {
	for _, c := range []struct {
		name, model, fields string
		thinking, effort    any
	}{
		{"effort alone", "claude-opus-5-5", `"output_config":{"effort":"low"},`, nil, "low"},
		{"thinking off", "claude-opus-5-5", `"thinking":{"type":"disabled"},"output_config":{"effort":"high"},`, "disabled", "high"},
		{"a turn's effort", "claude-sonnet-4-6", `"system":"s",`, nil, "medium"},
		{"xhigh on 4.6", "claude-opus-4-6", `"output_config":{"effort":"xhigh"},`, nil, "max"},
		{"thinking on", "claude-opus-5-5", `"thinking":{"type":"adaptive"},"output_config":{"effort":"high"},`, "adaptive", "high"},
		{"nothing asked", "claude-opus-5-5", ``, nil, nil},
		{"a Claude before 4.6", "claude-sonnet-4-5", `"output_config":{"effort":"low"},`, nil, nil},
		{"Opus 4.5", "claude-opus-4-5", `"output_config":{"effort":"low"},`, nil, nil},
		{"another vendor", "kimi-k2.5", `"output_config":{"effort":"low"},`, nil, nil},
		{"GLM-5.3", "glm-5.3", `"thinking":{"type":"disabled"},"output_config":{"effort":"high"},`, "disabled", nil},
	} {
		msgs := `"messages":[{"role":"user","content":"hi"}]`
		if c.name == "a turn's effort" {
			msgs = `"messages":[{"role":"system","content":"","output_config":{"effort":"medium"}},{"role":"user","content":"hi"}]`
		}
		body := `{"model":"m","max_tokens":8192,` + c.fields + msgs + `}`
		r, err := parseAnthropicRequest([]byte(body), false)
		if err != nil {
			t.Fatal(err)
		}
		th, effort := anthropicReasoningSent(t, anthropicBody(r, c.model, "", false))
		var typ any
		if th != nil {
			typ = th["type"]
		}
		if typ != c.thinking || effort != c.effort {
			t.Errorf("%s (%s): sent thinking %v effort %v, want %v %v", c.name, c.model, th, effort, c.thinking, c.effort)
		}
	}
}

// The reporter's surface: a Claude served by a plugin on the Anthropic
// Messages API (@ai-sdk/anthropic). Its vendor gets the client's effort
// beside no thinking and beside thinking off, which Opus 5.5 can't turn
// off and so goes without thinking at that effort; a model not read as a
// Claude is sent none, as before.
func TestOutputEffortWithoutThinkingReachesPlugin(t *testing.T) {
	var mu sync.Mutex
	var got []byte
	t.Setenv("FAKE_KIRO", "1")
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = b
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, anthropicWholeOK)
	}))
	s := New()
	for _, c := range []struct {
		model, fields    string
		thinking, effort any
	}{
		{"claude-opus-5.5", `"output_config":{"effort":"low"},`, nil, "low"},
		{"claude-opus-5.5", `"thinking":{"type":"disabled"},"output_config":{"effort":"high"},`, nil, "high"},
		{"claude-opus-5.5", `"thinking":{"type":"adaptive"},"output_config":{"effort":"high"},`, "adaptive", "high"},
		{"claude-opus-5.5", ``, nil, nil},
		{"fake-claude", `"output_config":{"effort":"low"},`, nil, nil},
	} {
		mu.Lock()
		got = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"`+pid+"/"+c.model+`","max_tokens":8192,"stream":false,`+c.fields+`"messages":[{"role":"user","content":"hi"}]}`)))
		mu.Lock()
		sent := got
		mu.Unlock()
		if sent == nil {
			t.Fatalf("%s %s: the vendor got nothing (%d %s)", c.model, c.fields, rec.Code, rec.Body)
		}
		th, effort := anthropicReasoningSent(t, sent)
		var typ any
		if th != nil {
			typ = th["type"]
		}
		if typ != c.thinking || effort != c.effort {
			t.Errorf("%s %s: vendor got thinking %v effort %v, want %v %v", c.model, c.fields, th, effort, c.thinking, c.effort)
		}
	}
}

// #7389: a rule's use-effort is what the member is asked for, whatever
// effort the request named beside no thinking: the request's own
// output_config.effort and a turn's are both the rule's level, read before
// the budget, and a budget cut to fit max_tokens goes with the level it
// stands for. Before, a side request's high went on at high for a rule's
// low, and xhigh under max_tokens 8192 went on as medium.
func TestRuleEffortOverEffortWithoutThinking(t *testing.T) {
	s, a, _ := ruled(t)
	if err := provider.SetModelEfforts("a/small", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	up := &adaptiveVendor{}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: srv.URL, Models: []string{"claude-opus-5-5", "claude-sonnet-4-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("relay/claude-opus-5-5", []string{"low", "medium", "high", "xhigh", "max"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("relay/claude-sonnet-4-5", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	post := func(fields string) {
		t.Helper()
		body := `{"model":"group/r","max_tokens":8192,` + fields + `"messages":[{"role":"user","content":` + quote(long(2000)) + `}]}`
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", fields, rec.Code, rec.Body)
		}
	}

	// a Chat member (the reporter's rule 9, GLM at low)
	setMembers(t, []string{"b/big", "a/small"}, provider.Rule{Use: "a/small", Tokens: 1000, UseEffort: "low"})
	for _, fields := range []string{`"output_config":{"effort":"high"},`, ``} {
		post(fields)
		if sent := sentBody(t, a); sent["reasoning_effort"] != "low" {
			t.Errorf("Chat member, %q: sent reasoning_effort %v, want low", fields, sent["reasoning_effort"])
		}
	}

	// a Claude that thinks adaptively (rule 4, Opus 5.5 at xhigh)
	setMembers(t, []string{"b/big", "relay/claude-opus-5-5"}, provider.Rule{Use: "relay/claude-opus-5-5", Tokens: 1000, UseEffort: "xhigh"})
	for _, fields := range []string{``, `"output_config":{"effort":"high"},`} {
		post(fields)
		sent := up.last()
		th, _ := sent["thinking"].(map[string]any)
		oc, _ := sent["output_config"].(map[string]any)
		if th["type"] != "adaptive" || oc["effort"] != "xhigh" {
			t.Errorf("Opus 5.5, %q: sent thinking %v output_config %v, want adaptive at xhigh", fields, th, oc)
		}
		if r := lastRoute(s); r.Tries[len(r.Tries)-1].Effort != "xhigh" {
			t.Errorf("Opus 5.5, %q: traced effort %q", fields, r.Tries[len(r.Tries)-1].Effort)
		}
	}

	// an older Claude, whose own effort is rewritten, and none added
	setMembers(t, []string{"b/big", "relay/claude-sonnet-4-5"}, provider.Rule{Use: "relay/claude-sonnet-4-5", Tokens: 1000, UseEffort: "low"})
	for _, c := range []struct {
		fields string
		effort any
	}{
		{`"output_config":{"effort":"high"},`, "low"},
		{``, nil},
	} {
		post(c.fields)
		sent := up.last()
		th, _ := sent["thinking"].(map[string]any)
		oc, _ := sent["output_config"].(map[string]any)
		if th["type"] != "enabled" || th["budget_tokens"] != float64(budgetOf("low")) || oc["effort"] != c.effort {
			t.Errorf("Sonnet 4.5, %q: sent thinking %v output_config %v", c.fields, th, oc)
		}
	}
}

// withFixedEffort sets every effort an Anthropic request names, its
// turns' included, and with no room to think still asks the level of a
// Claude that reads it without thinking; another model with no room is
// left as it was.
func TestFixedEffortRewritesEveryEffort(t *testing.T) {
	turn := `"messages":[{"role":"system","content":"","output_config":{"effort":"high"}},{"role":"user","content":"hi"}]`
	out := withFixedEffort(provider.Anthropic, []byte(`{"model":"glm-5.3","max_tokens":8192,"output_config":{"effort":"high"},`+turn+`}`), "low")
	if requestEffort(provider.Anthropic, out) != "low" || turnEffort(out) != "low" || outputConfigEffort(out) != "low" {
		t.Fatalf("efforts not all low: %s", out)
	}
	if th, _ := anthropicReasoningSent(t, out); th["type"] != "enabled" {
		t.Fatalf("thinking not asked: %s", out)
	}
	out = withFixedEffort(provider.Anthropic, []byte(`{"model":"claude-opus-5-5","max_tokens":16,`+turn+`}`), "low")
	if th, effort := anthropicReasoningSent(t, out); th != nil || effort != "low" || turnEffort(out) != "low" {
		t.Fatalf("Opus 5.5 with no room: %s", out)
	}
	in := `{"model":"kimi-k2.5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`
	if out := withFixedEffort(provider.Anthropic, []byte(in), "low"); string(out) != in {
		t.Fatalf("another model with no room changed: %s", out)
	}
}
