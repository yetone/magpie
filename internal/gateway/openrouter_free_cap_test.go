package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// coeo91 on Discord (#12243): an OpenRouter key at the cap set on it, by
// its account's free-model requests of the day, sends its free models'
// requests to the next key; its paid models' still go to it.
func TestOpenRouterFreeCapMovesFreeModelsAlone(t *testing.T) {
	fresh(t)
	const free, paid = "deepseek/deepseek-v4:free", "openai/gpt-5.5"
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = countTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host+r.URL.Path != "openrouter.ai/api/v1/key" {
			t.Errorf("read %s%s", r.URL.Host, r.URL.Path)
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		used := 1
		if r.Header.Get("Authorization") == "Bearer sk-or-v1-first" {
			used = 49
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"data":{"free_model_daily_requests":{"used":%d,"limit":50,"remaining":%d}}}`, used, 50-used)))}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	oldRead := keyAllowance
	keyAllowance = provider.KeyAllowance // the keys' windows as read, here
	t.Cleanup(func() { keyAllowance = oldRead })

	const chat = "https://openrouter.ai/api/v1"
	if err := catalog.SaveLive("openrouter", chat, []catalog.Model{{ID: free}, {ID: paid}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "openrouter", Name: "OpenRouter", Preset: "openrouter", Chat: chat,
		Key: "sk-or-v1-first", Keys: []provider.KeyAccount{{Key: "sk-or-v1-second"}}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("openrouter", provider.KeyID("sk-or-v1-first"), 98); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"sk-or-v1-first", "sk-or-v1-second"} {
		k, ok := p.KeyAccountOf(provider.KeyID(id))
		if !ok {
			t.Fatalf("no key %s", id)
		}
		deadline := time.Now().Add(time.Minute) // a busy machine takes seconds
		for {
			if _, ok := provider.KeyAllowance(p.WithKey(k)); ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s's free requests were never read", id)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	var mu sync.Mutex
	var reached []string
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		r.Body.Close()
		mu.Lock()
		reached = append(reached, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer sk-or-v1-"))
		mu.Unlock()
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "hi")))}, nil
	})}
	for _, c := range []struct{ model, key string }{{free, "second"}, {paid, "first"}, {free, "second"}} {
		mu.Lock()
		reached = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
			strings.NewReader(`{"model":"openrouter/`+c.model+`","stream":true,"messages":[{"role":"user","content":"hello"}]}`)))
		mu.Lock()
		got := strings.Join(reached, " ")
		mu.Unlock()
		if rec.Code != 200 || got != c.key {
			t.Errorf("%s: %d, reached with %q, want %q", c.model, rec.Code, got, c.key)
		}
	}
}
