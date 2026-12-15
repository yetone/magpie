package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// ownSampledSent is one request the vendor behind ownSampled was sent.
type ownSampledSent struct {
	host, model, effort string
	temp                bool
}

// ownSampled is a gateway with OpenAI's key (oa), a relay in front of
// OpenAI (rl) and a routing group of the relay's gpt-6.2-sol (router).
// Both answer as OpenAI does: a reasoning model takes temperature only at
// effort none, and only one with a none level takes none.
func ownSampled(t *testing.T) (*Server, func() []ownSampledSent) {
	t.Helper()
	fresh(t)
	writeCatalog(t, `{"openai":{"id":"openai","name":"OpenAI","models":{
	  "gpt-6-luna":{"id":"gpt-6-luna","name":"GPT-6 Luna","reasoning":true,"temperature":true,"reasoning_options":[{"type":"effort","values":["none","low","medium","high","xhigh","max"]}]},
	  "gpt-6.2-sol":{"id":"gpt-6.2-sol","name":"GPT-6.2 Sol","reasoning":true,"reasoning_options":[{"type":"effort","values":["low","medium","high","xhigh","max"]}]},
	  "gpt-4.1":{"id":"gpt-4.1","name":"GPT-4.1","temperature":true}}}}`)
	var mu sync.Mutex
	var sent []ownSampledSent
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q map[string]any
		json.Unmarshal(b, &q)
		m, _ := q["model"].(string)
		e, _ := q["reasoning_effort"].(string)
		_, temp := q["temperature"]
		mu.Lock()
		sent = append(sent, ownSampledSent{r.Header.Get("X-Test-Host"), m, e, temp})
		mu.Unlock()
		none := m == "gpt-6-luna"
		w.Header().Set("Content-Type", "application/json")
		switch {
		case openAIReasoningModel(m) && temp && !(e == "none" && none):
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Unsupported value: 'temperature' does not support 0 with this model. Only the default (1) value is supported.","type":"invalid_request_error","param":"temperature","code":"unsupported_value"}}`)
		case e == "none" && openAIReasoningModel(m) && !none:
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Unsupported value: 'none' is not supported with this model. Supported values are: 'low', 'medium', 'high', 'xhigh', and 'max'.","type":"invalid_request_error","param":"reasoning_effort","code":"unsupported_value"}}`)
		default:
			io.WriteString(w, `{"id":"x","object":"chat.completion","model":"`+m+`","choices":[{"index":0,"message":{"role":"assistant","content":"1"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`)
		}
	}))
	t.Cleanup(up.Close)
	to, _ := url.Parse(up.URL)
	for _, p := range []provider.Provider{
		{ID: "oa", Name: "OpenAI", Catalog: "openai", Key: "ko", Chat: "https://api.openai.com/v1", Models: []string{"gpt-6-luna", "gpt-6.2-sol", "gpt-4.1"}},
		{ID: "rl", Name: "Relay", Key: "kr", Chat: "https://relay.example/v1", Models: []string{"gpt-6-luna", "gpt-6.2-sol", "gpt-4.1"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "router", Name: "router", Members: []string{"rl/gpt-6.2-sol"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.Header.Set("X-Test-Host", r.URL.Host)
		r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	return s, func() []ownSampledSent {
		mu.Lock()
		defer mu.Unlock()
		out := sent
		sent = nil
		return out
	}
}

// zyh6036 on X: the routing classifier (路由分类器) asked GPT-6.2 Sol with
// its temperature 0 and OpenAI answered 400, "'temperature' does not
// support 0 with this model". The temperature is magpie's own choice, so
// it is left out for an OpenAI reasoning model wherever the classifier's
// request goes: a relay in front of OpenAI was sent it before and spent a
// failed try on every classifier call it hadn't learnt from yet. A model
// that takes it (gpt-4.1) is still asked at 0, and a client's own
// temperature to a relay goes as the client sent it.
func TestOwnSamplingLeftOutForReasoningModels(t *testing.T) {
	for _, c := range []struct {
		model string
		temp  bool
	}{
		{"rl/gpt-6.2-sol", false},
		{"group/router", false},
		{"oa/gpt-6.2-sol", false},
		{"rl/gpt-4.1", true},
	} {
		t.Run(c.model, func(t *testing.T) {
			s, took := ownSampled(t)
			v, err := s.askClassifier(c.model, []string{"code", "chat"}, before{}, false, "hi")
			sent := took()
			if err != nil || v.Intent != "code" {
				t.Fatalf("%+v %v: %+v", v, err, sent)
			}
			if len(sent) != 1 || sent[0].temp != c.temp {
				t.Fatalf("sent %+v, want one request with temperature %v", sent, c.temp)
			}
		})
	}

	s, took := ownSampled(t)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"rl/gpt-6.2-sol","temperature":0.3,"messages":[{"role":"user","content":"hi"}]}`)))
	if sent := took(); len(sent) == 0 || !sent[0].temp {
		t.Fatalf("a client's temperature to a relay: sent %+v", sent)
	}
}

// openAIReasoningSampling for magpie's own sampling: kept only at effort
// none on a model known to take none, on any server.
func TestOwnSamplingRule(t *testing.T) {
	ownSampled(t)
	oa, err := provider.Find("oa")
	if err != nil {
		t.Fatal(err)
	}
	rl, err := provider.Find("rl")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p          *provider.Provider
		body       string
		own, keeps bool
	}{
		{oa, `{"model":"gpt-6-luna","temperature":0,"reasoning_effort":"none"}`, true, true},
		{oa, `{"model":"gpt-6.2-sol","temperature":0,"reasoning_effort":"none"}`, true, false},
		{oa, `{"model":"gpt-6.2-sol","temperature":0,"reasoning_effort":"none"}`, false, true},
		{oa, `{"model":"gpt-6-luna","temperature":0}`, true, false},
		{oa, `{"model":"gpt-6-luna","temperature":0}`, false, true},
		{rl, `{"model":"gpt-6.2-sol","temperature":0,"reasoning_effort":"low"}`, true, false},
		{rl, `{"model":"gpt-6.2-sol","temperature":0,"reasoning_effort":"low"}`, false, true},
		{rl, `{"model":"gpt-4.1","temperature":0}`, true, true},
	} {
		got := openAIReasoningSampling(*c.p, provider.Chat, []byte(c.body), c.own)
		if topGet(got, "temperature").Exists() != c.keeps {
			t.Errorf("%s own=%v %s: %s", c.p.ID, c.own, c.body, got)
		}
	}
}
