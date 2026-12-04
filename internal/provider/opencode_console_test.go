package provider

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Only a request signed with the user's own key for Zen's free tier asks
// the Console and carries what it names: one signed "public" (OpenCode
// signed out asks no Console), one to Go or to Zen's paid paths, and one
// elsewhere go as they came.
func TestOpenCodeConsoleOnlyForTheKeyOnZenFree(t *testing.T) {
	var asked atomic.Int32
	c := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		io.WriteString(w, `{"providers":{"opencode":{"headers":{"x-opencode-org-id":"wrk_01FAKE","x-bad":"a\nb"}}}}`)
	}))
	defer c.Close()
	defer OpenCodeConsoleForTests(c.URL)()
	for _, x := range []struct {
		url, auth string
		want      bool
	}{
		{"https://opencode.ai/inference/openai/v1/chat/completions", "Bearer sk-own", true},
		{"https://opencode.ai/inference/anthropic/v1/messages", "", true}, // x-api-key below
		{"https://opencode.ai/inference/openai/v1/chat/completions", "Bearer public", false},
		{"https://opencode.ai/inference/go/openai/v1/chat/completions", "Bearer sk-own", false},
		{"https://opencode.ai/zen/v1/chat/completions", "Bearer sk-own", false},
		{"https://example.com/inference/openai/v1/chat/completions", "Bearer sk-own", false},
	} {
		req := httptest.NewRequest("POST", x.url, nil)
		if x.auth != "" {
			req.Header.Set("Authorization", x.auth)
		} else {
			req.Header.Set("x-api-key", "sk-own")
		}
		OpenCodeConsoleHeaders(req)
		if got := req.Header.Get("x-opencode-org-id"); (got == "wrk_01FAKE") != x.want || req.Header.Get("x-bad") != "" {
			t.Errorf("%s %q: carried %v", x.url, x.auth, req.Header)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("the Console was asked %d times for one key", n)
	}
}

// A test binary never asks the real Console.
func TestOpenCodeConsoleNeverRealInTests(t *testing.T) {
	openCodeConsoleClear()
	req := httptest.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer sk-own")
	OpenCodeConsoleHeaders(req)
	if len(req.Header) != 1 {
		t.Fatalf("carried %v", req.Header)
	}
}
