package provider

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeOpenRouterPaths answers for openrouter.ai as OpenRouter's API does,
// under /api/v1 alone: POST …/chat/completions, POST …/systemone, GET
// …/models; anything else is its bare 404. It records each request's
// method and path.
func fakeOpenRouterPaths(t *testing.T) (seen func() []string) {
	t.Helper()
	var mu sync.Mutex
	var reqs []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/chat/completions":
			w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/systemone":
			w.Write([]byte(`{"answers":{"ok":{"type":"noul","noul":0.9}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/models":
			w.Write([]byte(`{"data":[{"id":"~typesafe/jev-latest","context_length":32000}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte("Not Found"))
		}
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), reqs...)
	}
}

func decideURLHome(t *testing.T) {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
}

// bbdzdll15 on X: OpenRouter's Jev, with the System One URL filled in, was
// 404 on its right-click test. A System One URL given as the endpoint
// itself (…/api/v1/systemone, as a doc shows it) was asked …/systemone
// under it again; and OpenRouter's bare host, its /api (its Anthropic
// base) or a /v1 the editor added to the bare host are no API at all. Each
// is asked at POST /api/v1/systemone now, saved or typed in the editor.
func TestDecideURLTypedWhole(t *testing.T) {
	for _, typed := range []string{
		"https://openrouter.ai/api/v1/systemone",
		"https://openrouter.ai/api/v1/SystemOne/",
		"openrouter.ai/api/v1/systemone",
		"https://openrouter.ai/api",
		"https://openrouter.ai",
		"https://openrouter.ai/v1",
		"https://openrouter.ai/api/v1",
	} {
		t.Run(typed, func(t *testing.T) {
			decideURLHome(t)
			seen := fakeOpenRouterPaths(t)
			// a custom OpenAI-compatible provider at OpenRouter, its System
			// One URL under More endpoints, as the reporter set it
			if err := Save(Provider{ID: "or", Name: "OpenRouter", Key: "k", Chat: "https://openrouter.ai/api/v1",
				Decide: typed, Models: []string{"openai/gpt-5", OpenRouterJev}}); err != nil {
				t.Fatal(err)
			}
			p, err := Find("or")
			if err != nil {
				t.Fatal(err)
			}
			if p.Decide != "https://openrouter.ai/api/v1" {
				t.Fatalf("saved System One URL %q", p.Decide)
			}
			if !p.DecidesModel(OpenRouterJev) {
				t.Fatal("Jev is not a decision model")
			}
			rs := p.TestModels(context.Background(), []string{OpenRouterJev})
			if len(rs) != 1 || !rs[0].OK || rs[0].Protocol != "decide" {
				t.Fatalf("test: %+v; asked %v", rs, seen())
			}
			if got := seen(); len(got) != 1 || got[0] != "POST /api/v1/systemone" {
				t.Fatalf("asked %v", got)
			}
		})
	}
}

// DecideBase cuts /systemone off a path and takes OpenRouter's wrong
// roots to its API; every other vendor's base stays as typed, less its
// trailing slashes.
func TestDecideBase(t *testing.T) {
	for in, want := range map[string]string{
		"https://relay.example/v1/systemone":            "https://relay.example/v1",
		"https://relay.example/v1/systemone/":           "https://relay.example/v1",
		"https://relay.example/v1":                      "https://relay.example/v1",
		"https://relay.example/api":                     "https://relay.example/api",
		"https://relay.example":                         "https://relay.example",
		"https://relay.example/v1/":                     "https://relay.example/v1",
		"https://systemone":                             "https://systemone",
		"https://opencode.ai/inference/go/systemone/v1": "https://opencode.ai/inference/go/systemone/v1",
		"https://ai-gateway.vercel.sh/typesafe":         "https://ai-gateway.vercel.sh/typesafe",
		"https://api.cloudflare.com/client/v4":          "https://api.cloudflare.com/client/v4",
		"https://openrouter.ai/api/v1/systemone":        "https://openrouter.ai/api/v1",
		"https://openrouter.ai/API":                     "https://openrouter.ai/api/v1",
		"https://openrouter.ai/":                        "https://openrouter.ai/api/v1",
		"https://openrouter.ai/api/v2":                  "https://openrouter.ai/api/v2",
		"":                                              "",
	} {
		if got := DecideBase(in); got != want {
			t.Errorf("DecideBase(%q) = %q, want %q", in, got, want)
		}
	}
}

// A System One test that fails names the request it sent, method and URL,
// and its status (bbdzdll15 asked whether the test was a GET: the 404
// said neither). A bare 404 says what the System One URL should be; a 404
// in the vendor's words (a model it doesn't serve) is left to them. A key
// typed into the URL's query is never shown.
func TestDecideFailureNamesTheRequest(t *testing.T) {
	decideURLHome(t)
	seen := fakeOpenRouterPaths(t)
	p := Provider{ID: "or", Name: "OpenRouter", Key: "k", Decide: "https://openrouter.ai/api/v2"}

	// the right-click test of one model: POST …/systemone
	rs := p.TestModels(context.Background(), []string{OpenRouterJev})
	if len(rs) != 1 || rs[0].OK || rs[0].Status != http.StatusNotFound {
		t.Fatalf("test: %+v", rs)
	}
	for _, want := range []string{"POST https://openrouter.ai/api/v2/systemone answered 404 Not Found", "OpenRouter's is https://openrouter.ai/api/v1"} {
		if !strings.Contains(rs[0].Error, want) {
			t.Fatalf("error %q doesn't say %q", rs[0].Error, want)
		}
	}

	// the provider's own test: GET of its list of decision models
	r := p.testDecide(context.Background())
	if len(r) != 1 || r[0].OK || r[0].Status != http.StatusNotFound ||
		!strings.Contains(r[0].Error, "GET https://openrouter.ai/api/v2/models?output_modalities=decisions answered 404 Not Found") {
		t.Fatalf("provider test: %+v", r)
	}
	if got := seen(); len(got) != 2 || got[0] != "POST /api/v2/systemone" || got[1] != "GET /api/v2/models" {
		t.Fatalf("asked %v", got)
	}

	// a vendor's own 404 is its words, with no hint about the URL
	err := (Provider{Name: "R"}).decideFailed(http.MethodPost, "https://r.example/v1/systemone?key=secret#x", 404,
		[]byte(`{"error":{"message":"No endpoints found for x/y","code":404}}`))
	if s := err.Error(); s != "R: POST https://r.example/v1/systemone answered 404 Not Found: No endpoints found for x/y (code 404)" &&
		!strings.HasPrefix(s, "R: POST https://r.example/v1/systemone answered 404 Not Found: No endpoints found for x/y") {
		t.Fatalf("vendor's 404: %q", s)
	} else if strings.Contains(s, "secret") || strings.Contains(s, "System One URL is") {
		t.Fatalf("vendor's 404: %q", s)
	}
}
