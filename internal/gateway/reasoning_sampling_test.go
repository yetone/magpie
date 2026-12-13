package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// openAIOnlyDefaultTemperature is #7867's refusal from api.openai.com,
// word for word, in OpenAI's error envelope: gpt-6-luna and gpt-6.1-terra
// at reasoning_effort medium with temperature 0.1.
const openAIOnlyDefaultTemperature = `{"error":{"message":"Unsupported value: 'temperature' does not support 0.1 with this model. Only the default (1) value is supported.","type":"invalid_request_error","param":"temperature","code":"unsupported_value"}}`

// samplingUp is OpenAI's API and a relay at once, as the gateway's client
// reaches them: api.openai.com turns sampling away on a reasoning model
// unless the request's effort is none, as OpenAI does (its gpt-6 models
// default to medium); the relay takes everything. It keeps each request.
type samplingUp struct {
	mu   sync.Mutex
	sent []samplingSent
}

type samplingSent struct {
	host, model, effort string
	temp, topP          *float64
}

func (u *samplingUp) ServeHTTP(w http.ResponseWriter, r *http.Request, host string) {
	b, _ := io.ReadAll(r.Body)
	var q struct {
		Model           string   `json:"model"`
		Temperature     *float64 `json:"temperature"`
		TopP            *float64 `json:"top_p"`
		ReasoningEffort string   `json:"reasoning_effort"`
		Reasoning       *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
	}
	json.Unmarshal(b, &q)
	effort := q.ReasoningEffort
	if q.Reasoning != nil {
		effort = q.Reasoning.Effort
	}
	u.mu.Lock()
	u.sent = append(u.sent, samplingSent{host, q.Model, effort, q.Temperature, q.TopP})
	u.mu.Unlock()
	if host == "api.openai.com" && openAIReasoningModel(q.Model) && effort != "none" && (q.Temperature != nil || q.TopP != nil) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, openAIOnlyDefaultTemperature)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	(&fastUp{}).ServeHTTP(w, r)
}

// took is what the vendors were sent since the last look.
func (u *samplingUp) took() []samplingSent {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.sent
	u.sent = nil
	return out
}

// sampled is a gateway whose OpenAI key (oa) and relay (rl) answer from
// samplingUp, with a routing group (group/g) of the key's gpt-6-luna.
func sampled(t *testing.T) (*Server, *samplingUp) {
	t.Helper()
	fresh(t)
	// models.dev's openai, as the key's preset reads it: gpt-6-luna can
	// turn reasoning off, gpt-6.1-terra can't, gpt-4.1 doesn't reason
	writeCatalog(t, `{"openai":{"id":"openai","name":"OpenAI","models":{
	  "gpt-6-luna":{"id":"gpt-6-luna","name":"GPT-6 Luna","reasoning":true,"temperature":true,"reasoning_options":[{"type":"effort","values":["none","low","medium","high","xhigh"]}]},
	  "gpt-6.1-terra":{"id":"gpt-6.1-terra","name":"GPT-6.1 Terra","reasoning":true,"temperature":true,"reasoning_options":[{"type":"effort","values":["low","medium","high","xhigh"]}]},
	  "gpt-4.1":{"id":"gpt-4.1","name":"GPT-4.1","temperature":true}}}}`)
	up := &samplingUp{}
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up.ServeHTTP(w, r, r.Header.Get("X-Test-Host"))
	}))
	t.Cleanup(inner.Close)
	to, _ := url.Parse(inner.URL)
	for _, p := range []provider.Provider{
		{ID: "oa", Name: "OpenAI", Catalog: "openai", Key: "ko", Chat: "https://api.openai.com/v1", Responses: "https://api.openai.com/v1", Models: []string{"gpt-6-luna", "gpt-6.1-terra", "gpt-4.1"}},
		{ID: "rl", Name: "Relay", Key: "kr", Chat: "https://relay.example/v1", Responses: "https://relay.example/v1", Models: []string{"gpt-6-luna"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"oa/gpt-6-luna", "rl/gpt-6-luna"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.Header.Set("X-Test-Host", r.URL.Host)
		r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	return s, up
}

func sampledAsk(t *testing.T, s *Server, path, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	if strings.HasSuffix(path, "/messages") {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	s.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (x samplingSent) String() string {
	f := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprint(*v)
	}
	return fmt.Sprintf("%s %s effort=%q temperature=%s top_p=%s", x.host, x.model, x.effort, f(x.temp), f(x.topP))
}

// #7867 (EncodeTS, skygunner): a Chat Completions client asked a routing
// group with temperature 0.1 at reasoning_effort medium, and the group's
// OpenAI key member, gpt-6-luna, answered 400 "Only the default (1) value
// is supported". OpenAI's reasoning models take sampling at effort none
// alone, so the member is sent none at any other level, on whichever API
// the client spoke and whether it named the group or the model; at none
// it keeps the client's, and the relay serving the same model, whose
// rules are its own, keeps it too, as does a model that doesn't reason.
func TestOpenAIReasoningModelSentNoSampling(t *testing.T) {
	type ask struct {
		name, path, body string
		host, model      string // where it went
		keep             bool   // temperature and top_p sent as asked
	}
	chat := func(model, effort string) string {
		b := `{"model":"` + model + `","temperature":0.1,"top_p":0.8,"messages":[{"role":"user","content":"hi"}]`
		if effort != "" {
			b += `,"reasoning_effort":"` + effort + `"`
		}
		return b + `}`
	}
	responses := func(model, effort string) string {
		b := `{"model":"` + model + `","temperature":0.1,"top_p":0.8,"input":"hi"`
		if effort != "" {
			b += `,"reasoning":{"effort":"` + effort + `"}`
		}
		return b + `}`
	}
	for _, a := range []ask{
		{"group-chat-medium", "/v1/chat/completions", chat("group/g", "medium"), "api.openai.com", "gpt-6-luna", false},
		{"group-responses-high", "/v1/responses", responses("group/g", "high"), "api.openai.com", "gpt-6-luna", false},
		{"group-chat-none", "/v1/chat/completions", chat("group/g", "none"), "api.openai.com", "gpt-6-luna", true},
		{"key-chat-terra-medium", "/v1/chat/completions", chat("oa/gpt-6.1-terra", "medium"), "api.openai.com", "gpt-6.1-terra", false},
		{"key-responses-terra-low", "/v1/responses", responses("oa/gpt-6.1-terra", "low"), "api.openai.com", "gpt-6.1-terra", false},
		{"key-responses-none", "/v1/responses", responses("oa/gpt-6-luna", "none"), "api.openai.com", "gpt-6-luna", true},
		// gpt-6.1-terra can't turn reasoning off: none is asked as its
		// lowest level, at which it takes no sampling
		{"key-responses-terra-none", "/v1/responses", responses("oa/gpt-6.1-terra", "none"), "api.openai.com", "gpt-6.1-terra", false},
		// translated: a Messages client thinking at a budget, built for
		// the key's Chat or Responses
		{"key-messages-thinking", "/v1/messages", `{"model":"oa/gpt-6-luna","max_tokens":20000,"temperature":0.1,"top_p":0.8,"thinking":{"type":"enabled","budget_tokens":8000},"messages":[{"role":"user","content":"hi"}]}`, "api.openai.com", "gpt-6-luna", false},
		// a model that doesn't reason keeps its sampling at OpenAI
		{"key-gpt-4.1", "/v1/chat/completions", chat("oa/gpt-4.1", ""), "api.openai.com", "gpt-4.1", true},
		// a relay's rules are its own
		{"relay-medium", "/v1/chat/completions", chat("rl/gpt-6-luna", "medium"), "relay.example", "gpt-6-luna", true},
		{"relay-responses-high", "/v1/responses", responses("rl/gpt-6-luna", "high"), "relay.example", "gpt-6-luna", true},
	} {
		t.Run(a.name, func(t *testing.T) {
			s, up := sampled(t)
			code, reply := sampledAsk(t, s, a.path, a.body)
			sent := up.took()
			if code != 200 {
				t.Fatalf("%d %s (sent %v)", code, reply, sent)
			}
			if len(sent) != 1 {
				t.Fatalf("asked %d times, want once: %v", len(sent), sent)
			}
			got := sent[0]
			if got.host != a.host || got.model != a.model {
				t.Fatalf("sent to %v, want %s %s", got, a.host, a.model)
			}
			kept := got.temp != nil && *got.temp == 0.1 && got.topP != nil && *got.topP == 0.8
			gone := got.temp == nil && got.topP == nil
			if a.keep && !kept || !a.keep && !gone {
				t.Errorf("sent %v, want sampling kept %v", got, a.keep)
			}
		})
	}
}

// A request naming no effort, to a model with a none level, whose default
// OpenAI doesn't say: sent as asked, and OpenAI's "Only the default (1)
// value is supported" read as the model turning the field away. It is
// asked once more without, and from then on at its default effort, while
// a turn at effort none still sends the client's sampling (#7867).
func TestOnlyDefaultSamplingRememberedForTheEffort(t *testing.T) {
	s, up := sampled(t)
	if p, err := provider.Find("oa"); err != nil || !slices.Contains(p.Known("gpt-6-luna"), "none") {
		t.Fatalf("gpt-6-luna's levels %v (%v), want none among them", p.Known("gpt-6-luna"), err)
	}
	ask := func(effort string) []samplingSent {
		t.Helper()
		body := `{"model":"oa/gpt-6-luna","temperature":0.1,"messages":[{"role":"user","content":"hi"}]`
		if effort != "" {
			body += `,"reasoning_effort":"` + effort + `"`
		}
		code, reply := sampledAsk(t, s, "/v1/chat/completions", body+`}`)
		sent := up.took()
		if code != 200 {
			t.Fatalf("effort %q: %d %s (sent %v)", effort, code, reply, sent)
		}
		return sent
	}
	if sent := ask(""); len(sent) != 2 || sent[0].temp == nil || sent[1].temp != nil {
		t.Errorf("first: sent %v, want the refusal and once more without temperature", sent)
	}
	if sent := ask(""); len(sent) != 1 || sent[0].temp != nil {
		t.Errorf("second: sent %v, want once, without temperature", sent)
	}
	if sent := ask("none"); len(sent) != 1 || sent[0].temp == nil || *sent[0].temp != 0.1 {
		t.Errorf("at none: sent %v, want once, with the client's temperature", sent)
	}
}

// Who the rule is for: OpenAI's servers alone (its API, Azure OpenAI, a
// Copilot account), OpenAI's reasoning models alone, and at an effort
// other than none. The body as the client built it is left alone.
func TestOpenAIReasoningSamplingScope(t *testing.T) {
	fresh(t)
	key := provider.Provider{ID: "k", Key: "x", Chat: "https://api.openai.com/v1", Responses: "https://api.openai.com/v1"}
	azure := provider.Provider{ID: "az", Key: "x", Chat: "https://r.openai.azure.com/openai/v1", Responses: "https://r.openai.azure.com/openai/v1"}
	relay := provider.Provider{ID: "rl", Key: "x", Chat: "https://relay.example/v1", Responses: "https://relay.example/v1"}
	openrouter := provider.Provider{ID: "or", Key: "x", Chat: "https://openrouter.ai/api/v1"}
	for _, tt := range []struct {
		name   string
		p      provider.Provider
		to     provider.Protocol
		model  string
		effort string
		drop   bool
	}{
		{"key-luna-medium", key, provider.Chat, "gpt-6-luna", "medium", true},
		{"key-terra-xhigh", key, provider.Responses, "gpt-6.1-terra", "xhigh", true},
		{"key-sol-high", key, provider.Responses, "gpt-6.1-sol", "high", true},
		{"key-gpt5-minimal", key, provider.Chat, "gpt-5", "minimal", true},
		{"key-o3-low", key, provider.Chat, "o3", "low", true},
		{"key-o4-mini-default", key, provider.Chat, "o4-mini", "", true},
		{"key-luna-none", key, provider.Chat, "gpt-6-luna", "none", false},
		{"key-luna-NONE", key, provider.Responses, "gpt-6-luna", "None", false},
		{"key-gpt-4.1", key, provider.Chat, "gpt-4.1", "", false},
		{"key-gpt-4o-medium", key, provider.Chat, "gpt-4o", "medium", false},
		{"key-chat-latest", key, provider.Chat, "gpt-5-chat-latest", "", false},
		{"key-anthropic-api", key, provider.Anthropic, "gpt-6-luna", "medium", false},
		{"azure-luna-medium", azure, provider.Chat, "gpt-6-luna", "medium", true},
		{"relay-luna-medium", relay, provider.Chat, "gpt-6-luna", "medium", false},
		{"openrouter-luna-medium", openrouter, provider.Chat, "openai/gpt-6-luna", "medium", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte(`{"model":"` + tt.model + `","temperature":0.1,"top_p":0.8}`)
			if tt.effort != "" {
				body = withBodyEffort(tt.to, body, tt.effort)
				if tt.to == provider.Responses {
					body = withFields(body, map[string]any{"reasoning": map[string]string{"effort": tt.effort}})
				}
			}
			was := string(body)
			got := openAIReasoningSampling(tt.p, tt.to, body, false)
			if string(body) != was {
				t.Fatalf("the client's body changed: %s", body)
			}
			dropped := !topGet(got, "temperature").Exists() && !topGet(got, "top_p").Exists()
			if dropped != tt.drop {
				t.Errorf("sent %s, want sampling dropped %v", got, tt.drop)
			}
			if bodyEffort(tt.to, got) != bodyEffort(tt.to, body) {
				t.Errorf("effort changed: %s", got)
			}
		})
	}
	// a Copilot account, and not another subscription or a plugin
	copilot := provider.Provider{ID: "copilot", Account: &provider.Account{Agent: "copilot"}, Responses: "https://api.individual.githubcopilot.com"}
	other := provider.Provider{ID: "c2", Account: &provider.Account{Agent: "claude"}, Responses: "https://api.openai.com/v1"}
	body := []byte(`{"model":"gpt-6-luna","temperature":0.1,"reasoning":{"effort":"medium"}}`)
	if got := openAIReasoningSampling(copilot, provider.Responses, body, false); topGet(got, "temperature").Exists() {
		t.Errorf("Copilot sent %s", got)
	}
	if got := openAIReasoningSampling(other, provider.Responses, body, false); !topGet(got, "temperature").Exists() {
		t.Errorf("another account sent %s", got)
	}
}

// OpenAI's "Only the default (1) value is supported" is the field's
// refusal, in its envelope or a relay's prose around it; a value out of a
// range the model takes (#9114) is still the value's.
func TestOnlyDefaultSamplingRead(t *testing.T) {
	request := []byte(`{"model":"gpt-6-luna","temperature":0.1,"top_p":0.8}`)
	for _, tt := range []struct {
		name, reply string
		want        []string
	}{
		{"openai", openAIOnlyDefaultTemperature, []string{"temperature"}},
		{"top-p", `{"error":{"message":"Unsupported value: 'top_p' does not support 0.8 with this model. Only the default (1) value is supported.","type":"invalid_request_error","param":"top_p","code":"unsupported_value"}}`, []string{"top_p"}},
		{"relay-prose", `upstream error 400: {"error":{"message":"Unsupported value: 'temperature' does not support 0.1 with this model. Only the default (1) value is supported."}}`, []string{"temperature"}},
		{"double-quoted", `{"error":{"message":"Unsupported value: \"temperature\" does not support 0.1 with this model. Only the default (1) value is supported."}}`, []string{"temperature"}},
		{"range", outOfRangeTemperature, nil},
		{"value-without-default", `{"error":{"message":"Unsupported value: 'temperature' does not support 0.1 with this model.","param":"temperature","code":"unsupported_value"}}`, nil},
		{"not-sent", `{"error":{"message":"Unsupported value: 'top_k' does not support 3 with this model. Only the default (1) value is supported."}}`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := refusedSampling(400, []byte(tt.reply), request); !slices.Equal(got, tt.want) {
				t.Errorf("refused %v, want %v", got, tt.want)
			}
			if got := refusedSampling(429, []byte(tt.reply), request); got != nil {
				t.Errorf("a 429 refused %v", got)
			}
		})
	}
}

// copilotGPT6 is a Copilot account serving gpt-6-luna and grok-4.7 on
// Responses alone, its list read, as Copilot's /models gives them
// (testdata/copilot-models-2026-08-01.json); gpt-6-luna turns away any
// request carrying temperature or top_p in Copilot's words. took is what
// Copilot was asked since the last look, each "<path> <model> <sampling
// sent>". md, when set, is models.dev's data, written once the test has
// its home.
func copilotGPT6(t *testing.T, gh, md string) (s *Server, took func() string) {
	t.Helper()
	const models = `{"data":[
	  {"id":"gpt-6-luna","name":"GPT-6 Luna","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/responses","ws:/responses"],"capabilities":{"type":"chat","supports":{"reasoning_effort":["none","low","medium","high","xhigh","max"]}}},
	  {"id":"grok-4.7","name":"Grok 4.7","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/responses"],"capabilities":{"type":"chat","supports":{"reasoning_effort":["low","medium","high","xhigh"]}}}]}`
	var mu sync.Mutex
	var asked []string
	copilotFake(t, gh, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/models" {
			io.WriteString(w, models)
			return
		}
		model := modelOf(b)
		sampling := topGet(b, "temperature").Exists() || topGet(b, "top_p").Exists()
		asked = append(asked, r.URL.Path+" "+model+" "+map[bool]string{true: "sampling", false: "none"}[sampling])
		if model == "gpt-6-luna" && sampling {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, copilotTemperatureRefusal)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"`+model+`"}}`,
			`data: {"type":"response.output_text.delta","delta":"hello"}`,
			`data: {"type":"response.completed","response":{"id":"r1","model":"`+model+`","usage":{"input_tokens":3,"output_tokens":3}}}`))
	})
	if md != "" {
		writeCatalog(t, md)
	}
	p, err := provider.Find("copilot")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	return New(), func() string {
		mu.Lock()
		defer mu.Unlock()
		out := strings.Join(asked, "|")
		asked = nil
		return out
	}
}

func copilotAsk(t *testing.T, s *Server, took func() string, body string) {
	t.Helper()
	code, reply := sampledAsk(t, s, "/v1/messages", body)
	if code != 200 || !strings.Contains(reply, "hello") {
		t.Fatalf("%d %s (Copilot was asked %q)", code, reply, took())
	}
}

const (
	copilotThinking = `{"model":"copilot/gpt-6-luna","max_tokens":20000,"stream":true,"temperature":0.2,"top_p":0.9,"thinking":{"type":"enabled","budget_tokens":8000},"messages":[{"role":"user","content":"hi"}]}`
	copilotPlain    = `{"model":"copilot/gpt-6-luna","max_tokens":2000,"stream":true,"temperature":0.2,"top_p":0.9,"messages":[{"role":"user","content":"hi"}]}`
)

// #6388 (Suaig, become2026 on X): a Messages client asked a Copilot
// account's gpt-6-luna with temperature, translated to Responses, and
// Copilot turned the whole request away: "Unsupported parameter:
// 'temperature' is not supported with this model." Thinking at a budget,
// it reasons, and is sent no sampling the first time; with no effort,
// where models.dev says nothing of it, it is asked again without and from
// then on; Copilot's Grok, another vendor's model, keeps it.
func TestCopilotGPT6SentNoSampling(t *testing.T) {
	s, took := copilotGPT6(t, "gho_temp6388", "")
	copilotAsk(t, s, took, copilotThinking)
	if got := took(); got != "/responses gpt-6-luna none" {
		t.Errorf("thinking: Copilot was asked %q, want once without sampling", got)
	}
	copilotAsk(t, s, took, copilotPlain)
	if got := took(); got != "/responses gpt-6-luna sampling|/responses gpt-6-luna none" {
		t.Errorf("no effort: Copilot was asked %q, want the refusal and once more without", got)
	}
	copilotAsk(t, s, took, copilotPlain)
	if got := took(); got != "/responses gpt-6-luna none" {
		t.Errorf("no effort again: Copilot was asked %q, want once without", got)
	}
	copilotAsk(t, s, took, strings.Replace(copilotThinking, "copilot/gpt-6-luna", "copilot/grok-4.7", 1))
	if got := took(); got != "/responses grok-4.7 sampling" {
		t.Errorf("Grok: Copilot was asked %q, want once with sampling", got)
	}
}

// The reporter's own case (#6388): no effort named, and models.dev's
// github-copilot saying gpt-6-luna takes no temperature, as it does, read
// into Copilot's list (copilotTemperature, Suaig's): sent none the first
// time, and Grok, which models.dev says takes it, keeps it.
func TestCopilotGPT6CatalogSaysNoTemperature(t *testing.T) {
	s, took := copilotGPT6(t, "gho_temp6388cat", `{"github-copilot":{"id":"github-copilot","name":"GitHub Copilot","models":{
	  "gpt-6-luna":{"id":"gpt-6-luna","name":"GPT-6 Luna","reasoning":true,"temperature":false},
	  "grok-4.7":{"id":"grok-4.7","name":"Grok 4.7","reasoning":true,"temperature":true}}}}`)
	copilotAsk(t, s, took, copilotPlain)
	if got := took(); got != "/responses gpt-6-luna none" {
		t.Errorf("Copilot was asked %q, want once without sampling", got)
	}
	copilotAsk(t, s, took, strings.Replace(copilotPlain, "copilot/gpt-6-luna", "copilot/grok-4.7", 1))
	if got := took(); got != "/responses grok-4.7 sampling" {
		t.Errorf("Grok: Copilot was asked %q, want once with sampling", got)
	}
}
