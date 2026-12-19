package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// wv4kvKSQAWfm4Nq on X: Pi is given google-interactions for a Copilot
// model the gateway asks on Copilot's own Interactions API. That is read
// from the list magpie keeps, before any request: a model whose list names
// "/interactions" serves it, one on chat alone doesn't, and neither does
// one the user set an API for, which the gateway asks on that API.
func TestCopilotListSaysInteractions(t *testing.T) {
	signIn(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			w.Write([]byte(`{"data":[
			  {"id":"gemini-4-neon","name":"Gemini 4 Neon","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions","/interactions"],"capabilities":{"type":"chat"}},
			  {"id":"gemini-3.8-flash","name":"Gemini 3.8 Flash","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions","/interactions"],"capabilities":{"type":"chat"}},
			  {"id":"gpt-6-luna","name":"GPT-6 Luna","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions","/responses"],"capabilities":{"type":"chat"}}]}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer api.Close()
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"token": "sess", "expires_at": time.Now().Add(time.Hour).Unix(), "endpoints": map[string]string{"api": api.URL}})
	}))
	defer tokens.Close()
	old := CopilotTokenURL
	CopilotTokenURL = tokens.URL
	defer func() { CopilotTokenURL = old }()
	copilotSessions = map[string]copilotSession{}
	copilotSeenMu.Lock()
	copilotSeen = map[string][]string{}
	copilotSeenMu.Unlock()

	p, _ := find(All(), "copilot")
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	// what the gateway saw is forgotten, as after a restart: the kept list
	// says it alone
	copilotSeenMu.Lock()
	copilotSeen = map[string][]string{}
	copilotSeenMu.Unlock()
	p, _ = find(All(), "copilot")
	for model, want := range map[string]bool{"gemini-4-neon": true, "gemini-3.8-flash": true, "gpt-6-luna": false, "not-listed": false} {
		if got := p.ServesInteractions(model); got != want {
			t.Errorf("ServesInteractions(%s) = %v, want %v", model, got, want)
		}
	}
	if err := SetModelAPI("copilot/gemini-3.8-flash", "chat"); err != nil {
		t.Fatal(err)
	}
	p, _ = find(All(), "copilot")
	if p.ServesInteractions("gemini-3.8-flash") {
		t.Error("a model the user set on chat is still said to be asked on Interactions")
	}
	if !p.ServesInteractions("gemini-4-neon") {
		t.Error("setting another model's API took Interactions from gemini-4-neon")
	}
}
