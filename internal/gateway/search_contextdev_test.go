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
	"unicode/utf8"

	"github.com/yetone/magpie/internal/provider"
)

// TestContextDevSearchAPI: Context.dev's Web Search (#9260) is asked as
// its reference says (docs.context.dev/api-reference/web-scraping/search):
// POST /v1/web/search with {"query", "numResults"} and the key as Bearer,
// or no Authorization at all when no key is given, which it answers as a
// keyless search (docs.context.dev/keyless). Its reply is the reference's
// schema around the results its URL-shortcut page shows; a result's
// markdown and highlights are objects, which the shared reader can't take.
// Its refusals rest the key as any other API's, the key never in the
// error, and a 401 NOT_FOUND to a key says the key is wrong.
func TestContextDevSearchAPI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ok, err := os.ReadFile("testdata/contextdev/search.json")
	if err != nil {
		t.Fatal(err)
	}
	keyless, err := os.ReadFile("testdata/contextdev/keyless_refused.json")
	if err != nil {
		t.Fatal(err)
	}
	type ask struct {
		line, auth string
		body       map[string]any
	}
	var mu sync.Mutex
	var asked []ask
	status, reply, retry := 200, ok, ""
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		mu.Lock()
		asked = append(asked, ask{r.Method + " " + r.URL.Path + " " + r.Header.Get("Content-Type"), r.Header.Get("Authorization"), body})
		st, rep, ra := status, reply, retry
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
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
	const key = "ctxt_secret_0123456789abcdef"
	a := provider.SearchAPI{Vendor: "contextdev", Key: key, URL: f.URL}

	pages, err := s.askSearchAPI(context.Background(), a, "latest Next.js release")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 ||
		pages[0].URL != "https://www.npmjs.com/package/next" || pages[0].Title != "Next.js" ||
		pages[0].Text != "Latest version: 16.5.0, last published: a day ago. Next.js enables you to create full-stack web applications by extending the latest React ..." ||
		pages[1].URL != "https://next-changelog.vercel.app/" || pages[1].Title != "Next.js Changelog" || pages[1].Text != "Latest release v16.5.0-rc.1 ..." ||
		pages[2].URL != "https://nextjs.org/blog" || pages[2].Title != "https://nextjs.org/blog" || pages[2].Text != "" {
		t.Fatalf("pages %+v", pages)
	}
	got := last()
	if got.line != "POST /v1/web/search application/json" || got.auth != "Bearer "+key {
		t.Fatalf("asked %q auth=%q", got.line, got.auth)
	}
	if len(got.body) != 2 || got.body["query"] != "latest Next.js release" || got.body["numResults"] != float64(6) {
		t.Fatalf("body %v", got.body)
	}

	// cut to the search's count
	pages, err = s.askSearchAPI(withSearchCount(context.Background(), 2), a, "q")
	if err != nil || len(pages) != 2 || last().body["numResults"] != float64(2) {
		t.Fatalf("pages %+v, %v, body %v", pages, err, last().body)
	}

	// a query past its 500 characters is cut, never turned away
	if _, err := s.askSearchAPI(context.Background(), a, strings.Repeat("搜", 600)); err != nil {
		t.Fatal(err)
	}
	if q, _ := last().body["query"].(string); utf8.RuneCountInString(q) != contextDevQueryMax {
		t.Fatalf("query of %d characters sent", utf8.RuneCountInString(q))
	}

	// with no key it searches keyless: no Authorization at all
	free := provider.SearchAPI{Vendor: "contextdev", URL: f.URL}
	if !free.Ready() {
		t.Fatal("Context.dev with no key isn't ready")
	}
	if pages, err := s.askSearchAPI(context.Background(), free, "latest Next.js release"); err != nil || len(pages) != 3 {
		t.Fatalf("keyless pages %+v, %v", pages, err)
	}
	if got := last(); got.auth != "" || got.line != "POST /v1/web/search application/json" {
		t.Fatalf("keyless asked %q auth=%q", got.line, got.auth)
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
		{"wrong key", a, 401, "", `{"message":"Endpoint not found ` + key + `","error_code":"NOT_FOUND","request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"the API key is wrong or was removed (Endpoint not found", "turned away"},
		{"key off", a, 401, "", `{"message":"API key disabled","error_code":"DISABLED","request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"the API key is turned off (API key disabled)", "turned away"},
		{"keyless refused", free, 401, "", string(keyless),
			"Keyless requests cannot use formats.screenshot. Create a free API key at https://context.dev/dashboard", "turned away"},
		{"no permission", a, 403, "", `{"message":"This API key lacks data:execute","error_code":"INSUFFICIENT_PERMISSIONS","required_permission":"data:execute","request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"This API key lacks data:execute", "turned away"},
		{"out of credit", a, 402, "", `{"message":"Not enough credits","error_code":"USAGE_EXCEEDED","error_data":{"is_authenticated":true,"credits_remaining":0,"credits_required":1,"should_retry":false,"retry_condition":"sufficient_credits","next_refill_at":"2027-01-01T00:00:00Z","next_refill_credits":1000,"info_url":"https://context.dev/dashboard/subscription"},"request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"Not enough credits", "out of credit"},
		{"rate limited", a, 429, "30", `{"message":"Too many requests","error_code":"RATE_LIMITED","request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"Too many requests", "rate limited"},
		{"keyless limit", free, 429, "60", `{"message":"Keyless limit reached. Create a free API key to continue.","error_code":"KEYLESS_LIMIT_REACHED","signup_url":"https://www.context.dev/signup","request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"Keyless limit reached", "rate limited"},
		{"invalid request", a, 400, "", `{"error_code":"INPUT_VALIDATION_ERROR","message":[{"code":"too_big","path":["query"],"message":"Too big: expected string to have <=500 characters"},{"code":"too_big","path":["includeDomains",0],"message":"Too short"}],"request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"query: Too big: expected string to have <=500 characters; includeDomains.0: Too short", ""},
		{"its fault", a, 500, "", `{"error_code":"INTERNAL_ERROR","message":"Internal error","request_id":"3f1c2a6e-8b4d-4c1e-9f0a-2d7b5e6c8a91"}`,
			"Internal error", ""},
	} {
		mu.Lock()
		status, reply, retry = c.status, []byte(c.body), c.retry
		mu.Unlock()
		_, err := s.askSearchAPI(context.Background(), c.api, "q")
		if err == nil || !strings.Contains(err.Error(), c.said) || strings.Contains(err.Error(), key) {
			t.Fatalf("%s: %v", c.name, err)
		}
		// a keyless refusal is NOT_FOUND too, but no key was sent to be wrong
		if c.api.Key == "" && strings.Contains(err.Error(), "API key is") {
			t.Fatalf("%s blames a key it wasn't sent: %v", c.name, err)
		}
		var r searchRefused
		if refused := errors.As(err, &r); refused != (c.why != "") || refused && (r.status != c.status || r.retryAfter != c.retry) {
			t.Fatalf("%s: %#v", c.name, err)
		}
		if c.why != "" {
			if _, why := searchRestFor("contextdev", r.status, r.retryAfter, time.Now()); why != c.why {
				t.Errorf("%s rests as %q", c.name, why)
			}
		}
	}

	v, found := provider.SearchVendorOf("contextdev")
	if !found || v.Name != "Context.dev" || v.Base != "https://api.context.dev" || !v.KeyOptional ||
		v.KeysURL != "https://www.context.dev/dashboard/api-keys" || !slices.Equal(v.Paths, []string{"/v1/web/search"}) {
		t.Errorf("vendor %+v", v)
	}
	if got := (provider.SearchAPI{Vendor: "contextdev"}).Base(); got != "https://api.context.dev" {
		t.Errorf("base %q", got)
	}
}
