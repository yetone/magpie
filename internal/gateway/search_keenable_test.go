package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// TestKeenableSearchAPI: Keenable's Search API (xMopf7RF on X) is asked as
// its reference says (docs.keenable.ai/api-reference/search): POST
// /v1/search with {"query", "max_results", "snippet_max_length"} and the
// key in X-API-Key, or, with no key, POST /v1/search/public with the app
// named in X-Keenable-Title and no key header at all. The fake answers as
// Keenable documents: its 200 example, and its error bodies, a keyless
// call without the title turned away with 400. Its refusals rest the key
// as any other API's, the key never in the error, and what an error says
// is its message, not its heading.
func TestKeenableSearchAPI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/keenable/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ok, noTitle := read("search.json"), read("missing_app_title_400.json")
	type ask struct {
		line, apiKey, auth, title string
		body                      map[string]any
	}
	var mu sync.Mutex
	var asked []ask
	status, reply, retry := 200, ok, ""
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		a := ask{r.Method + " " + r.URL.Path + " " + r.Header.Get("Content-Type"), r.Header.Get("X-API-Key"), r.Header.Get("Authorization"), r.Header.Get("X-Keenable-Title"), body}
		mu.Lock()
		asked = append(asked, a)
		st, rep, ra := status, reply, retry
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/search/public" && a.title == "" {
			w.WriteHeader(400)
			w.Write(noTitle)
			return
		}
		if ra != "" {
			w.Header().Set("Retry-After", ra)
		}
		w.WriteHeader(st)
		w.Write(rep)
	}))
	t.Cleanup(f.Close)
	last := func() ask {
		mu.Lock()
		defer mu.Unlock()
		return asked[len(asked)-1]
	}
	s := New()
	const key = "keen_secret_0123456789abcdef"
	a := provider.SearchAPI{Vendor: "keenable", Key: key, URL: f.URL}

	pages, err := s.askSearchAPI(context.Background(), a, "post-training quantization LLM")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 ||
		pages[0].URL != "https://arxiv.org/abs/2611.00286" || pages[0].Title != "Quantization of Large Models with Weight Outliers and Sparsity" ||
		!strings.HasPrefix(pages[0].Text, "inference, it also incurs quantization error") || pages[0].Age != "2026-10-30T00:00:00Z" ||
		pages[1].URL != "https://arxiv.org/abs/2610.40345" || !strings.HasSuffix(pages[1].Text, "joint weight and activation quantization.") ||
		pages[1].Age != "2026-10-29T00:00:00Z" {
		t.Fatalf("pages %+v", pages)
	}
	got := last()
	if got.line != "POST /v1/search application/json" || got.apiKey != key || got.auth != "" || got.title != "" {
		t.Fatalf("asked %q X-API-Key=%q Authorization=%q X-Keenable-Title=%q", got.line, got.apiKey, got.auth, got.title)
	}
	if len(got.body) != 3 || got.body["query"] != "post-training quantization LLM" || got.body["max_results"] != float64(6) ||
		got.body["snippet_max_length"] != float64(pageText) {
		t.Fatalf("body %v", got.body)
	}

	// cut to the search's count
	pages, err = s.askSearchAPI(withSearchCount(context.Background(), 1), a, "q")
	if err != nil || len(pages) != 1 || last().body["max_results"] != float64(1) {
		t.Fatalf("pages %+v, %v, body %v", pages, err, last().body)
	}

	// with no key it searches keyless: its /public twin, the app named,
	// no key header at all
	free := provider.SearchAPI{Vendor: "keenable", URL: f.URL}
	if !free.Ready() {
		t.Fatal("Keenable with no key isn't ready")
	}
	if pages, err := s.askSearchAPI(context.Background(), free, "post-training quantization LLM"); err != nil || len(pages) != 2 {
		t.Fatalf("keyless pages %+v, %v", pages, err)
	}
	if got := last(); got.line != "POST /v1/search/public application/json" || got.apiKey != "" || got.auth != "" || got.title != "magpie" {
		t.Fatalf("keyless asked %q X-API-Key=%q Authorization=%q X-Keenable-Title=%q", got.line, got.apiKey, got.auth, got.title)
	}

	for _, c := range []struct {
		name   string
		api    provider.SearchAPI
		status int
		retry  string
		body   string
		said   string
		why    string // "" for an error that isn't the key's
	}{
		{"wrong key", a, 401, "", string(read("invalid_key_401.json")), "Invalid API key", "turned away"},
		{"key revoked", a, 403, "", string(read("key_revoked_403.json")), "Key revoked", "turned away"},
		{"out of credit", a, 402, "", `{"error":"Insufficient credits","type":"billing_error","code":"insufficient_credits","message":"Your organization's free allowance and prepaid balance are used up ` + key + `","billing_url":"https://app.keenable.ai/console/billing","docs_url":"https://docs.keenable.ai/errors#402","retryable":false}`,
			"free allowance and prepaid balance are used up", "out of credit"},
		{"rate limited", a, 429, "1", string(read("rate_limit_429.json")), "limited to 10 requests per second", "rate limited"},
		{"its fault", a, 500, "", `{"error":"Internal server error","type":"api_error","code":"internal_error","message":"Something went wrong on our side","retryable":false}`,
			"Something went wrong on our side", ""},
	} {
		mu.Lock()
		status, reply, retry = c.status, []byte(c.body), c.retry
		mu.Unlock()
		_, err := s.askSearchAPI(context.Background(), c.api, "q")
		if err == nil || !strings.Contains(err.Error(), c.said) || strings.Contains(err.Error(), key) {
			t.Fatalf("%s: %v", c.name, err)
		}
		var r searchRefused
		if refused := errors.As(err, &r); refused != (c.why != "") || refused && (r.status != c.status || r.retryAfter != c.retry) {
			t.Fatalf("%s: %#v", c.name, err)
		}
		if c.why != "" {
			if _, why := searchRestFor("keenable", r.status, r.retryAfter, time.Now()); why != c.why {
				t.Errorf("%s rests as %q", c.name, why)
			}
		}
	}

	v, found := provider.SearchVendorOf("keenable")
	if !found || v.Name != "Keenable" || v.Base != "https://api.keenable.ai" || !v.KeyOptional ||
		v.KeysURL != "https://app.keenable.ai/console/api-keys" || !slices.Equal(v.Paths, []string{"/v1/search", "/v1/search/public"}) {
		t.Errorf("vendor %+v", v)
	}
	// its own address, and a base given with either path is its base
	for given, want := range map[string]string{"": "https://api.keenable.ai", f.URL + "/v1/search/public/": f.URL, f.URL + "/v1/search": f.URL} {
		if got := (provider.SearchAPI{Vendor: "keenable", URL: given}).Base(); got != want {
			t.Errorf("base of %q is %q, want %q", given, got, want)
		}
	}
}
