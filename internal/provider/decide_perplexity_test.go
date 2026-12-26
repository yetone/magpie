package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// pplxUp stands in for api.perplexity.ai and integrate.api.nvidia.com, in
// process, as their docs give them: POST /v1/decisions with a Bearer key
// and System One's body. Perplexity refuses a top-level field it doesn't
// know and a model it doesn't serve with a 400; NVIDIA's hosted API takes
// a text state alone. Each answers every question with a noul. It keeps
// each request's host, path and body.
type pplxUp struct {
	mu    sync.Mutex
	asked []pplxAsked
}

type pplxAsked struct {
	host, path string
	body       map[string]any
}

func (u *pplxUp) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	var q map[string]any
	json.Unmarshal(b, &q)
	u.mu.Lock()
	u.asked = append(u.asked, pplxAsked{r.URL.Hostname(), r.URL.Path, q})
	u.mu.Unlock()
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	if r.Method != http.MethodPost || r.URL.Path != "/v1/decisions" {
		return reply(404, `{"detail":"Not Found"}`)
	}
	var models []string
	switch r.URL.Hostname() {
	case "api.perplexity.ai":
		if r.Header.Get("Authorization") != "Bearer pplx-1" {
			return reply(401, `{"error":{"message":"Invalid API key","type":"authentication_error","code":401}}`)
		}
		for k := range q {
			if !slices.Contains([]string{"model", "state", "questions", "mode", "max_staleness"}, k) {
				return reply(400, `{"error":{"message":"Extra inputs are not permitted","type":"invalid_request_error","code":400,"param":"`+k+`"}}`)
			}
		}
		models = []string{PerplexityDecision, PerplexityDecisionFlash, "pplx-decider-latest"}
	case "integrate.api.nvidia.com":
		if r.Header.Get("Authorization") != "Bearer nvapi-1" {
			return reply(401, `{"status":401,"title":"Unauthorized"}`)
		}
		if _, text := q["state"].(string); !text {
			return reply(422, `{"status":422,"title":"Unprocessable Entity","detail":"state: Input should be a valid string"}`)
		}
		models = []string{NVIDIADecision}
	default:
		return reply(404, ``)
	}
	model, _ := q["model"].(string)
	if !slices.Contains(models, model) {
		return reply(400, `{"error":{"message":"Unknown model: `+model+`","type":"invalid_request_error","code":400,"param":"model"}}`)
	}
	answers := map[string]any{}
	qs, _ := q["questions"].(map[string]any)
	for name := range qs {
		answers[name] = map[string]any{"type": "noul", "noul": 0.93}
	}
	out, _ := json.Marshal(map[string]any{"model": model, "answers": answers, "usage": map[string]int{"input_tokens": 120, "output_tokens": 0}})
	return reply(200, string(out))
}

func (u *pplxUp) got() []pplxAsked {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.asked)
}

func fakePplx(t *testing.T) *pplxUp {
	t.Helper()
	up := &pplxUp{}
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = up
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return up
}

// leon38998 on Discord: a System One URL given as the endpoint itself,
// https://api.perplexity.ai/v1/decisions, was asked at
// …/v1/decisions/systemone, a 404. A base ending in /decisions or
// /systemone is asked as it is, and its list under the root; a root has
// /systemone after it still.
func TestDecideURLGivenAsEndpoint(t *testing.T) {
	for base, want := range map[string]string{
		"https://relay.example.com/v1/decisions":  "https://relay.example.com/v1/decisions",
		"https://relay.example.com/v1/decisions/": "https://relay.example.com/v1/decisions",
		"https://relay.example.com/v1/SystemOne":  "https://relay.example.com/v1/SystemOne",
		"https://relay.example.com/v1":            "https://relay.example.com/v1/systemone",
		"https://decisions.example.com":           "https://decisions.example.com/systemone",
		"https://api.perplexity.ai/v1":            "https://api.perplexity.ai/v1/decisions",
		"https://api.perplexity.ai":               "https://api.perplexity.ai/v1/decisions",
		"https://api.perplexity.ai/v1/decisions":  "https://api.perplexity.ai/v1/decisions",
		"https://integrate.api.nvidia.com/v1":     "https://integrate.api.nvidia.com/v1/decisions",
	} {
		got, err := (&Provider{Decide: base}).DecideURL(context.Background())
		if err != nil || got != want {
			t.Errorf("%s: asked at %q (%v), want %q", base, got, err, want)
		}
	}
	if got := (&Provider{Decide: "https://relay.example.com/v1/decisions"}).decideRoot(); got != "https://relay.example.com/v1" {
		t.Errorf("list under %q", got)
	}
}

// #4157: Perplexity's deciders, pplx-decider-v1.3 and its Flash, are a
// preset of their own, asked at POST /v1/decisions with System One's body
// on a Perplexity key, checked by asking the first (Perplexity lists
// none), offered to routing groups, never to agents, with their 256K
// window and images.
func TestPerplexityDecisionPreset(t *testing.T) {
	arkHome(t)
	up := fakePplx(t)
	p, err := FromPreset("perplexity-decision")
	if err != nil {
		t.Fatal(err)
	}
	if !p.DecideOnly() || p.DecideVia() != ViaPerplexity || p.Jev() != PerplexityDecision {
		t.Fatalf("preset: %+v, asked as %s via %s", p, p.Jev(), p.DecideVia())
	}
	p.Key = "pplx-1"
	id, err := Add(p)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if rs := saved.Test(context.Background()); len(rs) != 1 || !rs[0].OK || rs[0].Model != PerplexityDecision {
		t.Fatalf("test: %+v", rs)
	}
	got := up.got()
	if len(got) != 1 || got[0].host != "api.perplexity.ai" || got[0].path != "/v1/decisions" || got[0].body["model"] != PerplexityDecision {
		t.Fatalf("Perplexity asked: %+v", got)
	}
	var ids []string
	for _, d := range Deciders() {
		ids = append(ids, d.ID)
	}
	if want := []string{id + "/" + PerplexityDecision, id + "/" + PerplexityDecisionFlash}; !slices.Equal(ids, want) {
		t.Fatalf("classifiers: %q, want %q", ids, want)
	}
	for _, m := range saved.decideModels() {
		if m.Context != 262_144 || m.ImageInput == nil || !*m.ImageInput {
			t.Fatalf("decision model: %+v", m)
		}
	}
	for _, e := range providerEntries() {
		if e.Provider.ID == id {
			t.Fatalf("an agent is offered %s", e.ID)
		}
	}
	if got, m, err := RouteDecider(id + "/" + PerplexityDecisionFlash); err != nil || got.ID != id || m != PerplexityDecisionFlash {
		t.Fatalf("route: %s %s %v", got.ID, m, err)
	}
	// a wrong key is told as Perplexity told it
	bad := saved
	bad.Key = "pplx-0"
	if err := bad.AskSystemOne(context.Background(), PerplexityDecision); err == nil || !strings.Contains(err.Error(), "Invalid API key") {
		t.Fatalf("wrong key: %v", err)
	}
}

// #9634: NVIDIA NIM serves Perplexity's decider at
// integrate.api.nvidia.com/v1/decisions on the same key as its chat
// models, so an NVIDIA provider decides with
// perplexity-ai/pplx-decider-v1.3 with no URL typed, kept apart from its
// chat models; a URL the user gave is kept, and another host has none.
func TestNVIDIADecides(t *testing.T) {
	arkHome(t)
	up := fakePplx(t)
	const nv = "https://integrate.api.nvidia.com/v1"
	for _, p := range []Provider{
		{ID: "nvidia", Name: "NVIDIA NIM", Preset: "nvidia", Chat: nv, Key: "nvapi-1", Models: []string{"moonshotai/kimi-k2.6"}},
		{ID: "nv-own", Name: "NV Own", Chat: nv, Decide: "https://relay.example.com/v1", Key: "nvapi-1"},
		{ID: "other", Name: "Other", Chat: "https://api.example.com/v1", Key: "k"},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{"nvidia": nv, "nv-own": "https://relay.example.com/v1", "other": ""} {
		p, err := Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Decide != want {
			t.Errorf("%s: decides at %q, want %q", id, p.Decide, want)
		}
	}
	p, _ := Find("nvidia")
	if p.DecideVia() != ViaNVIDIA || !p.DecidesModel(NVIDIADecision) || p.DecidesModel("moonshotai/kimi-k2.6") {
		t.Fatalf("via %s, a chat model taken for its decision model or the other way", p.DecideVia())
	}
	if ms := p.DecisionModels(); len(ms) != 1 || ms[0].ID != NVIDIADecision || ms[0].ImageInput == nil || *ms[0].ImageInput {
		t.Fatalf("decision models: %+v", ms)
	}
	// magpie's smallest question has an object state; NVIDIA's hosted API
	// takes text alone
	if err := p.AskSystemOne(context.Background(), NVIDIADecision); err != nil {
		t.Fatal(err)
	}
	got := up.got()
	if len(got) != 1 || got[0].host != "integrate.api.nvidia.com" || got[0].path != "/v1/decisions" || got[0].body["state"] != `{"text":"ping"}` {
		t.Fatalf("NVIDIA asked: %+v", got)
	}
}

// Perplexity takes images in its state, as image_url parts after its text
// (an unknown top-level "images" is a 400 there); NVIDIA takes its state
// as text. Every other decision API is asked as before.
func TestPerplexityAndNVIDIAAsk(t *testing.T) {
	body := `{"model":"m","state":{"photo":"product"},"images":["data:image/png;base64,iVBORw0KGgo="],"questions":{"q":{"type":"noul","instructions":"Is it red?"}}}`
	var q map[string]any
	if err := json.Unmarshal(DecideAsk(ViaPerplexity, PerplexityDecision, []byte(body)), &q); err != nil {
		t.Fatal(err)
	}
	st, _ := json.Marshal(q["state"])
	if _, has := q["images"]; has || string(st) != `["{\"photo\":\"product\"}",{"image_url":{"url":"data:image/png;base64,iVBORw0KGgo="},"type":"image_url"}]` {
		t.Fatalf("Perplexity asked %s, images %v", st, q["images"])
	}
	// a state given as Perplexity's own list is added to
	listed := `{"model":"m","state":["Which colour?",{"type":"image_url","image_url":{"url":"data:image/png;base64,AA=="}}],"images":["data:image/png;base64,BB=="],"questions":{}}`
	sent := string(DecideAsk(ViaPerplexity, PerplexityDecision, []byte(listed)))
	if !strings.Contains(sent, `"state":["Which colour?",{"image_url":{"url":"data:image/png;base64,AA=="},"type":"image_url"},{"image_url":{"url":"data:image/png;base64,BB=="},"type":"image_url"}]`) {
		t.Fatalf("Perplexity asked %s", sent)
	}
	plain := `{"model":"m","state":"text","questions":{}}`
	if got := string(DecideAsk(ViaPerplexity, PerplexityDecision, []byte(plain))); got != plain {
		t.Fatalf("a request without images changed: %s", got)
	}
	if got := string(DecideAsk(ViaNVIDIA, NVIDIADecision, []byte(plain))); got != plain {
		t.Fatalf("a text state changed: %s", got)
	}
	q = nil
	json.Unmarshal(DecideAsk(ViaNVIDIA, NVIDIADecision, []byte(`{"model":"m","state":{"kinds":["a","b"]},"questions":{}}`)), &q)
	if q["state"] != `{"kinds":["a","b"]}` {
		t.Fatalf("NVIDIA asked state %v", q["state"])
	}
	if got := string(DecideAsk(ViaSystemOne, "jev-latest", []byte(body))); got != body {
		t.Fatalf("System One asked %s", got)
	}
}
