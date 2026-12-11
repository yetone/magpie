package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestGeminiPathModel(t *testing.T) {
	for path, want := range map[string]string{
		"/models/gemini-2.5-pro:streamGenerateContent?alt=sse":        "gemini-2.5-pro",
		"/models/google/gemini-4-neon:generateContent":                "google/gemini-4-neon",
		"/models/" + GeminiModelPath("qwen3:8b") + ":generateContent": "qwen3:8b",
		"/models/a%20b:countTokens":                                   "a b",
		"/models/gemini-2.5-pro":                                      "",
		"/models/:generateContent":                                    "",
		"/v1beta/models/x:generateContent":                            "",
		"":                                                            "",
	} {
		if got := GeminiPathModel(path); got != want {
			t.Errorf("GeminiPathModel(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestGeminiRelay(t *testing.T) {
	for _, c := range []struct {
		p    Provider
		want bool
	}{
		{Provider{ID: "gm", Key: "k", Gemini: "https://api.gmi-serving.com/v1beta"}, true},
		{Provider{ID: "g", Key: "k", Gemini: "https://generativelanguage.googleapis.com/v1beta"}, false},
		{Provider{ID: "g", Key: "k", Gemini: "https://GenerativeLanguage.GoogleAPIs.com./v1beta"}, false},
		{Provider{ID: "c", Key: "k", Chat: "https://api.example.com/v1"}, false},
		{Provider{ID: "v", Key: "k", Gemini: "https://us-central1-aiplatform.googleapis.com/v1", Preset: VertexPreset}, false},
		{Provider{ID: "oc", Key: "k", Gemini: "https://opencode.ai/inference/go/google/v1beta"}, false},
		{Provider{ID: "a", Key: "k", Gemini: "https://relay.example.com/v1beta", Account: &Account{}}, false},
	} {
		if got := c.p.GeminiRelay(); got != c.want {
			t.Errorf("%s %s: GeminiRelay %v, want %v", c.p.ID, c.p.Gemini, got, c.want)
		}
	}
}

// gmiFake is a Gemini API that takes its key as a Bearer token alone and
// needs the model in the body (#9764, GMI Cloud's), and lists its models.
func gmiFake(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var seen []string // method path x-goog-api-key Authorization body-model
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Model string }
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &in)
		mu.Lock()
		seen = append(seen, strings.Join([]string{r.Method, r.URL.Path, r.Header.Get("x-goog-api-key"), r.Header.Get("Authorization"), in.Model}, " "))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer gmi-key" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"missing_token"}`)
			return
		}
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"models":[{"name":"models/google/gemini-4-neon","supportedGenerationMethods":["generateContent"]}]}`)
			return
		}
		if in.Model == "" {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":"Missing model"}`)
			return
		}
		io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		s := seen
		seen = nil
		return s
	}
}

// A relay's Gemini API is listed, and its models tested, as the gateway
// asks it (#9764): the key refused in x-goog-api-key goes again as a
// Bearer token, learned for the host, and a test names the model in the
// body.
func TestGeminiRelayListedAndTested(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	ForgetGeminiBearers()
	t.Cleanup(ForgetGeminiBearers)
	srv, took := gmiFake(t)
	p := Provider{ID: "gm", Name: "GMI", Key: "gmi-key", Gemini: srv.URL + "/v1beta"}

	ms, err := p.Fetch(context.Background())
	if err != nil || len(ms) != 1 || ms[0].ID != "google/gemini-4-neon" {
		t.Fatalf("listed %+v, %v", ms, err)
	}
	if got := took(); len(got) != 2 || got[0] != "GET /v1beta/models gmi-key  " || got[1] != "GET /v1beta/models  Bearer gmi-key " {
		t.Fatalf("list asked %q", got)
	}

	rs := p.TestModels(context.Background(), []string{"google/gemini-4-neon"})
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("tested %+v", rs)
	}
	// learned from the list: asked as a Bearer from the first try
	if got := took(); len(got) != 1 || got[0] != "POST /v1beta/models/google/gemini-4-neon:generateContent  Bearer gmi-key google/gemini-4-neon" {
		t.Fatalf("test asked %q", got)
	}

	// and with nothing learned, a test learns it itself
	ForgetGeminiBearers()
	rs = p.TestModels(context.Background(), []string{"google/gemini-4-neon"})
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("tested again %+v", rs)
	}
	if got := took(); len(got) != 2 || !strings.HasSuffix(got[0], " gmi-key  google/gemini-4-neon") || !strings.HasSuffix(got[1], "  Bearer gmi-key google/gemini-4-neon") {
		t.Fatalf("test asked again %q", got)
	}
}

// Sign sends a relay's key as a Bearer token only at the host that took
// it so, for that provider; Google's own host never.
func TestSignGeminiBearerLearnedPerHost(t *testing.T) {
	ForgetGeminiBearers()
	t.Cleanup(ForgetGeminiBearers)
	sign := func(p Provider, u string) http.Header {
		req, _ := http.NewRequest(http.MethodPost, u, nil)
		if err := p.Sign(context.Background(), req, Gemini, nil); err != nil {
			t.Fatal(err)
		}
		return req.Header
	}
	gm := Provider{ID: "gm", Key: "gmi-key", Gemini: "https://api.gmi-serving.com/v1beta"}
	other := Provider{ID: "other", Key: "other-key", Gemini: "https://api.gmi-serving.com/v1beta"}
	geminiBearers.Store(geminiBearerKey("gm", mustURL(t, "https://api.gmi-serving.com/v1beta")), true)
	if h := sign(gm, "https://api.gmi-serving.com/v1beta/models/m:generateContent"); h.Get("Authorization") != "Bearer gmi-key" || h.Get("x-goog-api-key") != "" {
		t.Errorf("learned relay signed %v", h)
	}
	if h := sign(other, "https://api.gmi-serving.com/v1beta/models/m:generateContent"); h.Get("x-goog-api-key") != "other-key" || h.Get("Authorization") != "" {
		t.Errorf("another provider at the host signed %v", h)
	}
	// even learned under Google's host, Google is sent x-goog-api-key
	g := Provider{ID: "gm", Key: "gmi-key", Gemini: "https://generativelanguage.googleapis.com/v1beta"}
	geminiBearers.Store(geminiBearerKey("gm", mustURL(t, "https://generativelanguage.googleapis.com/v1beta")), true)
	if h := sign(g, "https://generativelanguage.googleapis.com/v1beta/models/m:generateContent"); h.Get("x-goog-api-key") != "gmi-key" || h.Get("Authorization") != "" {
		t.Errorf("google signed %v", h)
	}
	// the user's own Authorization is sent as theirs
	own := gm
	own.Headers = map[string]string{"Authorization": "Bearer users-own"}
	if h := sign(own, "https://api.gmi-serving.com/v1beta/models/m:generateContent"); h.Get("Authorization") != "Bearer users-own" {
		t.Errorf("user's own header signed %v", h)
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
