package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// new_niu_ma on X: an OpenAI key's editor had rows for its image,
// embedding and audio models and none for Decisions. Its Decisions row
// lists gpt-6-luna and the ids added by hand (trimmed, once each); the
// ticked ones are what it is asked with as a decider, and gpt-6-luna is
// one as it always was until it is unticked. A key with no OpenAI
// Decisions API has no row.
func TestOpenAIDecisionModelsRow(t *testing.T) {
	key := Provider{ID: "openai", Name: "OpenAI", Key: "sk", Chat: "https://api.openai.com/v1",
		DecisionIDs: []string{" gpt-6-luna-pro ", "gpt-6-luna-pro", "gpt-6-luna", ""}}
	if got := key.OpenAIDecisionModels(); !slices.Equal(got, []string{"gpt-6-luna", "gpt-6-luna-pro"}) {
		t.Fatalf("row %q", got)
	}
	for _, m := range []string{"gpt-6-luna", "gpt-6-luna-pro"} {
		d, ok := key.OpenAIDecider(m)
		if !ok || d.DecideVia() != ViaOpenAI {
			t.Fatalf("%s isn't asked at the Decisions API: %v %+v", m, ok, d)
		}
	}
	if _, ok := key.OpenAIDecider("gpt-6-sol"); ok {
		t.Fatal("a chat model is asked at the Decisions API")
	}
	key.HiddenAPIModels = []string{"gpt-6-luna"}
	if _, ok := key.OpenAIDecider("gpt-6-luna"); ok {
		t.Fatal("an unticked gpt-6-luna is still a decider")
	}
	if !key.OpenAIDecides("gpt-6-luna-pro") || key.OpenAIDecides("gpt-6-luna") {
		t.Fatal("ticks not kept")
	}
	// unchanged for a key that never saw the row
	if got := (Provider{ID: "o", Key: "sk", Chat: "https://api.openai.com/v1"}).OpenAIDecisionModels(); !slices.Equal(got, []string{OpenAIDecision}) {
		t.Fatalf("default row %q", got)
	}
	for name, p := range map[string]Provider{
		"a relay":             {ID: "relay", Chat: "https://relay.example/v1", DecisionIDs: []string{"x"}},
		"a signed-in account": {ID: ChatGPTAPIID, Chat: "https://api.openai.com/v1", Account: &Account{}},
		"Azure":               {ID: "az", Preset: AzurePreset, Chat: "https://api.openai.com/v1"},
	} {
		if got := p.OpenAIDecisionModels(); got != nil {
			t.Errorf("%s has a Decisions row: %q", name, got)
		}
		if p.OpenAIDecisionsURL() != "" {
			t.Errorf("%s has a Decisions endpoint", name)
		}
	}
	if u := (Provider{ID: "o", Key: "sk", Chat: "https://api.openai.com/v1"}).OpenAIDecisionsURL(); u != "https://api.openai.com/v1/decisions" {
		t.Fatalf("endpoint %q", u)
	}
}

// decisionsVendor answers /v1/models, chat and /v1/decisions as OpenAI
// does, and keeps the model each Decisions request named.
type decisionsVendor struct {
	mu    sync.Mutex
	asked []string
}

func (v *decisionsVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var q map[string]any
	json.Unmarshal(raw, &q)
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/v1/models":
		io.WriteString(w, `{"object":"list","data":[{"id":"gpt-6-sol","object":"model"}]}`)
	case "/v1/chat/completions":
		io.WriteString(w, `{"id":"c","object":"chat.completion","model":"gpt-6-sol","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`)
	case "/v1/decisions":
		m, _ := q["model"].(string)
		v.mu.Lock()
		v.asked = append(v.asked, m)
		v.mu.Unlock()
		if _, ok := q["questions"].([]any); !ok || r.Header.Get("Authorization") != "Bearer sk" {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"bad request","type":"invalid_request_error"}}`)
			return
		}
		io.WriteString(w, `{"model":"`+m+`","answers":[{"type":"predicate","name":"ok","probability":0.9}],"usage":{"input_tokens":3,"output_tokens":0}}`)
	default:
		w.WriteHeader(404)
	}
}

func (v *decisionsVendor) got() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.asked)
}

// The Endpoints test asks an OpenAI key's Decisions API too (new_niu_ma
// on X: 这里应当可以测试 Decisions 端点): one POST /v1/decisions with the
// first Decisions model ticked, a hand-added one when gpt-6-luna is
// unticked, and nothing when none is.
func TestEndpointsTestAsksDecisions(t *testing.T) {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	v := &decisionsVendor{}
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	p := Provider{ID: "oai", Name: "OpenAI Decisions API", Key: "sk", Chat: srv.URL + "/v1", Decisions: srv.URL + "/v1",
		Models: []string{"gpt-6-sol"}, DecisionIDs: []string{"gpt-6-luna-pro"}, HiddenAPIModels: []string{"gpt-6-luna"}}
	if u := p.OpenAIDecisionsURL(); u != srv.URL+"/v1/decisions" {
		t.Fatalf("endpoint %q", u)
	}
	decisions := func(rs []Result) (out []Result) {
		for _, r := range rs {
			if r.Protocol == "decisions" {
				out = append(out, r)
			}
		}
		return out
	}
	rs := decisions(p.Test(context.Background()))
	if len(rs) != 1 || !rs[0].OK || rs[0].Model != "gpt-6-luna-pro" || rs[0].Status != 200 {
		t.Fatalf("decisions test %+v", rs)
	}
	if got := v.got(); !slices.Equal(got, []string{"gpt-6-luna-pro"}) {
		t.Fatalf("vendor asked %q", got)
	}
	// a refusal is shown with the vendor's status
	p.Key = "sk-wrong"
	if rs := decisions(p.Test(context.Background())); len(rs) != 1 || rs[0].OK || rs[0].Status != 400 {
		t.Fatalf("refused %+v", rs)
	}
	p.Key = "sk"
	p.HiddenAPIModels = []string{"gpt-6-luna", "gpt-6-luna-pro"}
	if rs := decisions(p.Test(context.Background())); len(rs) != 1 || rs[0].OK || rs[0].Error == "" {
		t.Fatalf("none ticked %+v", rs)
	}
	if got := v.got(); len(got) != 2 {
		t.Fatalf("asked with none ticked: %q", got)
	}
	// a relay with no Decisions API is tested as before
	relay := Provider{ID: "relay", Name: "Relay", Key: "sk", Chat: srv.URL + "/v1", Models: []string{"gpt-6-sol"}}
	if rs := decisions(relay.Test(context.Background())); len(rs) != 0 {
		t.Fatalf("relay %+v", rs)
	}
}
