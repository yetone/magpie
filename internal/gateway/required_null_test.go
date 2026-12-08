package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Claude Code's tools that take no arguments say required: null, and a
// relay that validates tool schemas on its own refuses the whole request
// (agentrouter's Chat and Messages, 2026-12-06, the reporter's bytes).
const requiredNullRefusalBody = `{"error":{"message":"Invalid schema for function 'CronList': at '/required': null is not of type \"array\"","type":"invalid_request_error","code":"invalid_function_parameters"}}`

// requiredNullUpstream answers as a relay that validates every tool
// schema does, refusing a null required as agentrouter words it, and
// records what it got.
func requiredNullUpstream(mu *sync.Mutex, got *[]map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q map[string]any
		json.Unmarshal(b, &q)
		mu.Lock()
		*got = append(*got, q)
		mu.Unlock()
		if bytes.Contains(b, []byte(`"required":null`)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, requiredNullRefusalBody)
			return
		}
		answer(w, r)
	}
}

// The tools a relay took, by name, from its parameters (a Messages
// input_schema beside them).
func requiredNullSchemas(q map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	tools, _ := q["tools"].([]any)
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		if tm == nil {
			continue
		}
		if fn, ok := tm["function"].(map[string]any); ok {
			tm = fn
		}
		name, _ := tm["name"].(string)
		ps, _ := tm["parameters"].(map[string]any)
		if ps == nil {
			ps, _ = tm["input_schema"].(map[string]any)
		}
		out[name] = ps
	}
	return out
}

// A relay that validates tool schemas turns every Claude turn away for
// the required: null Claude Code's own no-argument tools carry:
// it is asked again with every object node's required filled, and the
// next turn goes filled at once. A relay that takes the null still gets
// it as sent.
func TestRequiredNullFilledWhereRefused(t *testing.T) {
	messages := `{"model":"%s","stream":false,"max_tokens":64,"tools":[
		{"name":"CronList","description":"List cron jobs","input_schema":{"type":"object","properties":{},"required":null}},
		{"name":"Bash","description":"Run a command","input_schema":{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}},
		{"name":"Nested","description":"Nested","input_schema":{"type":"object","properties":{"opts":{"type":"object","properties":{"a":{"type":"string"}},"required":null}}}}],
		"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`
	chat := `{"model":"%s","stream":false,"max_tokens":64,"tools":[
		{"type":"function","function":{"name":"CronList","parameters":{"type":"object","properties":{},"required":null}}},
		{"type":"function","function":{"name":"Bash","parameters":{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}}},
		{"type":"function","function":{"name":"Nested","parameters":{"type":"object","properties":{"opts":{"type":"object","properties":{"a":{"type":"string"}},"required":null}}}}}],
		"messages":[{"role":"user","content":"hi"}]}`
	for name, ask := range map[string]struct{ path, body string }{
		"translated":     {"/v1/messages", messages},
		"passed through": {"/v1/chat/completions", chat},
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			var mu sync.Mutex
			var refusing, taking []map[string]any
			strict := httptest.NewServer(requiredNullUpstream(&mu, &refusing))
			t.Cleanup(strict.Close)
			lax := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				var q map[string]any
				json.Unmarshal(b, &q)
				mu.Lock()
				taking = append(taking, q)
				mu.Unlock()
				answer(w, r)
			}))
			t.Cleanup(lax.Close)
			for _, p := range []provider.Provider{
				{ID: "relay", Name: "Relay", Key: "k", Chat: strict.URL + "/v1", Models: []string{"m1"}},
				{ID: "lax", Name: "Lax", Key: "k", Chat: lax.URL + "/v1", Models: []string{"m1"}},
			} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			askWith := func(model string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", ask.path, strings.NewReader(strings.Replace(ask.body, "%s", model, 1))))
				return rec
			}
			rec := askWith("relay/m1")
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok") {
				t.Fatalf("relay: %d %s", rec.Code, rec.Body)
			}
			if len(refusing) != 2 {
				t.Fatalf("relay was asked %d times", len(refusing))
			}
			ps := requiredNullSchemas(refusing[1])
			if got, _ := json.Marshal(ps["CronList"]["required"]); string(got) != "[]" {
				t.Fatalf("asked again with %v", ps["CronList"])
			}
			if got, _ := json.Marshal(ps["Bash"]["required"]); string(got) != `["command"]` {
				t.Fatalf("a real required changed: %v", ps["Bash"])
			}
			nested, _ := ps["Nested"]["properties"].(map[string]any)
			opts, _ := nested["opts"].(map[string]any)
			if got, _ := json.Marshal(opts["required"]); string(got) != "[]" {
				t.Fatalf("a nested required left null: %v", ps["Nested"])
			}
			if rec = askWith("relay/m1"); rec.Code != 200 || len(refusing) != 3 || bytes.Contains([]byte(mustJSON(refusing[2])), []byte(`"required":null`)) {
				t.Fatalf("next turn: %d, asked %d times, with %s", rec.Code, len(refusing), mustJSON(refusing[2]))
			}
			if s.fillsRequired(provider.Provider{ID: "relay", Chat: strict.URL}, provider.Chat) != true {
				t.Fatal("the relay's refusals were not remembered")
			}
			if rec = askWith("lax/m1"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok") {
				t.Fatalf("lax: %d %s", rec.Code, rec.Body)
			}
			if len(taking) != 1 || !bytes.Contains([]byte(mustJSON(taking[0])), []byte(`"required":null`)) {
				t.Fatalf("lax was asked %d times, with %v", len(taking), taking)
			}
		})
	}
}

// Only a required refused for its null is a required refusal; another
// complaint about a tool's schema is a different fault.
func TestRequiredNullRefusalWordings(t *testing.T) {
	for _, body := range []string{
		requiredNullRefusalBody,
		`{"error":{"message":"Invalid schema for function 'ListAgents': at '/required': null is not of type \"array\"","type":"invalid_request_error"}}`,
		`{"error":"Invalid request content: Schema validation failed: [standard_violation] /required: null is not of type \"array\""}`,
	} {
		if !requiredNullRefusal.MatchString(body) {
			t.Errorf("not a required refusal: %s", body)
		}
	}
	for _, body := range []string{
		`{"error":{"message":"Invalid schema for function 'read': In context=('properties', 'path'), 'format' is not permitted.","type":"invalid_request_error"}}`,
		`{"error":{"message":"Invalid 'tools[0].name': string does not match pattern."}}`,
		`{"error":{"message":"This model's maximum context length is 131072 tokens."}}`,
	} {
		if requiredNullRefusal.MatchString(body) {
			t.Errorf("taken for a required refusal: %s", body)
		}
	}
}

// A translated request's tool schemas get the same fill as a body's, and
// an upstream takes one from the start only once it refused one.
func TestRequiredFilledReqAndGate(t *testing.T) {
	req := &Request{Tools: []Tool{
		{Name: "CronList", Schema: []byte(`{"type":"object","properties":{},"required":null}`)},
		{Name: "Bash", Schema: []byte(`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`)},
		{Name: "Nested", Schema: []byte(`{"type":"object","properties":{"opts":{"type":"object","properties":{"a":{"type":"string"}}}}}`)},
		{Name: "Server", Schema: nil},
	}}
	got, changed := requiredFilledReq(req)
	if !changed || string(got.Tools[0].Schema) != `{"properties":{},"required":[],"type":"object"}` {
		t.Fatalf("root: changed %v, %s", changed, got.Tools[0].Schema)
	}
	if string(got.Tools[1].Schema) != string(req.Tools[1].Schema) {
		t.Fatalf("a real required changed: %s", got.Tools[1].Schema)
	}
	if !bytes.Contains(got.Tools[2].Schema, []byte(`"required":[]`)) {
		t.Fatalf("a left out required stayed out: %s", got.Tools[2].Schema)
	}
	if got.Tools[3].Schema != nil || req.Tools[3].Schema != nil {
		t.Fatal("a server tool's nil schema changed")
	}
	if again, changed := requiredFilledReq(got); changed || string(again.Tools[0].Schema) != string(got.Tools[0].Schema) {
		t.Fatalf("a filled request changed again: %s", again.Tools[0].Schema)
	}
	s := New()
	relay := provider.Provider{ID: "relay", Chat: "https://relay.example.com/v1"}
	if s.fillsRequired(relay, provider.Chat) {
		t.Fatal("filled before any refusal")
	}
	s.markUnfit(relay.ID, requiredNullRefused, provider.Chat)
	if !s.fillsRequired(relay, provider.Chat) || s.fillsRequired(relay, provider.Anthropic) {
		t.Fatal("the refusal was not remembered for one API")
	}
	xai := provider.Provider{ID: "xai", Chat: "https://api.x.ai/v1"}
	if s.fillsRequired(xai, provider.Chat) {
		t.Fatal("xAI's API filled here, not in xaiBody")
	}
}
