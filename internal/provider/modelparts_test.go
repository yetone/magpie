package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestModelParts(t *testing.T) {
	for name, want := range map[string][2]string{
		"google/gemini-3-pro":        {"google", "gemini-3-pro"},
		"models/google/gemini-3-pro": {"google", "gemini-3-pro"},
		"a/b/c":                      {"a", "b/c"},
		"gemini-3-pro":               {"", "gemini-3-pro"},
		"/gemini":                    {"", "/gemini"},
		"google/":                    {"", "google/"},
		"":                           {"", ""},
	} {
		if p, m := ModelParts(name); p != want[0] || m != want[1] {
			t.Errorf("ModelParts(%q) = %q, %q, want %q", name, p, m, want)
		}
	}
}

// ${modelProvider} and ${modelName} in a header are the parts of the name
// the model is asked by: the gateway's (WithSentName), else the model's
// id. A header they leave empty isn't sent; an id that spells a
// placeholder goes as written, never filled in itself.
func TestHeadersTakeTheModelsParts(t *testing.T) {
	isolate(t)
	p := Provider{ID: "relay", Key: "k", Headers: map[string]string{"X-Model-Provider-Id": "${modelProvider}", "X-M": "${modelName}", "X-S": "${sessionId}|${modelProvider}", "X-P": "fixed"}}
	conv := WithConversation(context.Background(), Conversation{Session: "${modelProvider}"})
	h := p.SentHeaders(WithSentName(WithModel(conv, "relay", "google/gemini-3-pro"), "relay", "vendor/gemini-3-pro-preview"))
	if h["X-Model-Provider-Id"] != "vendor" || h["X-M"] != "gemini-3-pro-preview" || h["X-S"] != "${modelProvider}|vendor" || h["X-P"] != "fixed" {
		t.Errorf("sent %q", h)
	}
	if h := p.SentHeaders(WithModel(conv, "relay", "google/gemini-3-pro")); h["X-Model-Provider-Id"] != "google" || h["X-M"] != "gemini-3-pro" {
		t.Errorf("by the model's id: %q", h)
	}
	h = p.SentHeaders(WithModel(conv, "relay", "gemini-3-pro"))
	if _, ok := h["X-Model-Provider-Id"]; ok || h["X-M"] != "gemini-3-pro" {
		t.Errorf("no provider part: %q", h)
	}
	h = p.SentHeaders(WithSentName(conv, "other", "google/gemini-3-pro"))
	if _, ok := h["X-Model-Provider-Id"]; ok {
		t.Errorf("another provider's name, or no model: %q", h)
	}
	if _, ok := h["X-M"]; ok || h["X-P"] != "fixed" {
		t.Errorf("no model: %q", h)
	}
	if p.Headers["X-M"] != "${modelName}" {
		t.Errorf("the saved headers changed: %q", p.Headers)
	}
}

// Only a key's provider whose headers carry ${modelProvider} asks its
// Gemini URL by the part after it.
func TestGeminiURLModel(t *testing.T) {
	isolate(t)
	split := Provider{ID: "relay", Key: "k", Headers: map[string]string{"X-Model-Provider-Id": "${modelProvider}"}}
	if got := split.GeminiURLModel("google/gemini-3-pro", "google/gemini-3-pro"); got != "gemini-3-pro" {
		t.Errorf("split %q", got)
	}
	if got := split.GeminiURLModel("gemini-3-pro", "gemini-3-pro"); got != "gemini-3-pro" {
		t.Errorf("no slash %q", got)
	}
	for name, p := range map[string]Provider{
		"no placeholder": {ID: "relay", Key: "k", Headers: map[string]string{"X-M": "${modelName}"}},
		"no headers":     {ID: "relay", Key: "k"},
		"an account":     {ID: "relay", Account: &Account{}, Headers: split.Headers},
	} {
		if got := p.GeminiURLModel("example/model-demo", "example/model-demo"); got != "example/model-demo" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The editor's Test asks a model as the gateway does: at its name's part
// after the provider, which goes in the header.
func TestGeminiTestAsksTheSplitModel(t *testing.T) {
	detectHome(t)
	var mu sync.Mutex
	var asked, provs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		asked, provs = append(asked, r.Method+" "+r.URL.Path), append(provs, r.Header.Get("X-Model-Provider-Id"))
		mu.Unlock()
		if r.URL.Path != "/v1beta/models/gemini-3-pro:generateContent" {
			http.Error(w, `{"error":{"code":401,"message":"no"}}`, http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`)
	}))
	defer srv.Close()
	p := Provider{ID: "relay", Key: "k", Gemini: srv.URL + "/v1beta", Models: []string{"google/gemini-3-pro"},
		Headers: map[string]string{"X-Model-Provider-Id": "${modelProvider}"}}
	ctx := context.Background()
	if rs := p.Test(ctx); len(rs) != 1 || !rs[0].OK {
		t.Errorf("Test: %+v", rs)
	}
	if rs := p.TestModels(ctx, []string{"google/gemini-3-pro"}); len(rs) != 1 || !rs[0].OK {
		t.Errorf("TestModels: %+v", rs)
	}
	mu.Lock()
	defer mu.Unlock()
	for i, a := range asked {
		if a == "POST /v1beta/models/gemini-3-pro:generateContent" && provs[i] != "google" {
			t.Errorf("%s with X-Model-Provider-Id %q", a, provs[i])
		}
	}
}
