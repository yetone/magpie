package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// The literal request in #8377 reaches Vercel's native Decisions API,
// preserving its input, typed questions and Gateway provider options.
func TestVercelDecisionsForward(t *testing.T) {
	fresh(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Host != "ai-gateway.vercel.sh" || r.URL.Path != "/v1/decisions" || r.Header.Get("Authorization") != "Bearer vercel-key" {
			http.Error(w, "wrong Vercel request", http.StatusBadRequest)
			return
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		model, _ := req["model"].(string)
		want := map[string]any{}
		json.Unmarshal([]byte(vercelDecisionRequest(model)), &want)
		if !reflect.DeepEqual(req, want) {
			http.Error(w, fmt.Sprintf("request changed: %v", req), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, vercelDecisionAnswer(model))
	}))
	defer up.Close()
	p, err := provider.FromPreset("vercel")
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Proxy, p.Chat = "vercel-key", up.URL, "http://ai-gateway.vercel.sh/v1"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{
		{ID: "typesafe-ai/jev", Decides: true, Context: 32000},
		{ID: "nace-ai/drex-max-v1.2", Decides: true, Context: 262144},
		{ID: "anthropic/claude-sonnet-4.6"},
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for _, model := range []string{"typesafe-ai/jev", "nace-ai/drex-max-v1.2"} {
		t.Run(model, func(t *testing.T) {
			code, raw := postJSON(t, s, "/v1/decisions", vercelDecisionRequest("vercel/"+model))
			if code != http.StatusOK || raw != vercelDecisionAnswer(model) {
				t.Fatalf("Vercel Decisions: %d %s", code, raw)
			}
		})
	}
	if servesDecision(p, "anthropic/claude-sonnet-4.6") || servesDecision(p, "gpt-6-luna") || servesDecision(p, "nace-ai/drex-unlisted") {
		t.Fatal("Vercel offered an unlisted or conversation model for Decisions")
	}
}

func vercelDecisionRequest(model string) string {
	return `{"model":"` + model + `","input":"The order was refunded.","questions":[{"type":"predicate","name":"refunded","instructions":"Was the order refunded?"}],"providerOptions":{"gateway":{"zeroDataRetention":true}}}`
}

func vercelDecisionAnswer(model string) string {
	return `{"model":"` + model + `","answers":[{"type":"predicate","name":"refunded","probability":0.97}],"usage":{"input_tokens":20,"output_tokens":0,"total_tokens":20},"provider_metadata":{"gateway":{"cost":"0.000002"}}}`
}

func TestVercelDecisionsRefusalStaysOffChat(t *testing.T) {
	p, err := provider.FromPreset("vercel")
	if err != nil {
		t.Fatal(err)
	}
	if decisionsUnserved(p, http.StatusBadRequest, []byte(`{"error":{"message":"Invalid decision request"}}`)) {
		t.Fatal("Vercel's evaluation model would be retried through chat")
	}
}

// System One and routing classifiers share postDecideSent. Both use
// Vercel's OpenAI-compatible wire and read the typed answer by name.
func TestVercelDecisionsSystemOne(t *testing.T) {
	fresh(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	const model = "nace-ai/drex-max-v1.2"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if r.URL.Path != "/v1/decisions" || r.Header.Get("Authorization") != "Bearer vercel-key" || json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "wrong decision request", http.StatusBadRequest)
			return
		}
		var want map[string]any
		json.Unmarshal([]byte(vercelDecisionRequest(model)), &want)
		delete(want, "providerOptions")
		if !reflect.DeepEqual(req, want) {
			http.Error(w, fmt.Sprintf("wrong translated request: %v", req), http.StatusBadRequest)
			return
		}
		io.WriteString(w, vercelDecisionAnswer(model))
	}))
	defer up.Close()
	p, err := provider.FromPreset("vercel")
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Proxy, p.Chat = "vercel-key", up.URL, "http://ai-gateway.vercel.sh/v1"
	// the preset's Decisions base, over http to reach the test server
	p.Decide = p.Chat + "/decisions"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: model, Decides: true}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	body := `{"model":"` + model + `","state":"The order was refunded.","questions":{"refunded":{"type":"noul","instructions":"Was the order refunded?"}}}`
	got, err := s.postDecideSent(context.Background(), p, model, []byte(body))
	if err != nil || got.status != http.StatusOK {
		t.Fatalf("classifier transport: %d %s %v", got.status, got.answer, err)
	}
	code, raw := postJSON(t, s, "/v1/systemone", `{"model":"vercel/`+model+`","state":"The order was refunded.","questions":{"refunded":{"type":"noul","instructions":"Was the order refunded?"}}}`)
	var out struct {
		Answers map[string]struct{ Noul float64 } `json:"answers"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || out.Answers["refunded"].Noul != 0.97 {
		t.Fatalf("System One answer: %d %s", code, raw)
	}
}
