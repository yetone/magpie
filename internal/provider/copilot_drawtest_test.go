package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// #5377: Test models must draw a Copilot image model as the gateway does,
// using its image capability even when its name does not say image
func TestCopilotAccountTestsImageModelsByDrawing(t *testing.T) {
	azureHome(t)
	type asked struct {
		path, auth string
		body       map[string]any
	}
	var mu sync.Mutex
	var got []asked
	imageStatus := http.StatusOK
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/models" {
			// The same /models shape as the gateway's Copilot drawing test
			io.WriteString(w, `{"data":[
			  {"id":"gpt-4.1","name":"GPT-4.1","model_picker_enabled":true,"is_chat_default":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions"],"capabilities":{"type":"chat"}},
			  {"id":"gpt-image-2.5-flare","name":"GPT Image 2.5 Flare","model_picker_enabled":true,"policy":{"state":"enabled"},"capabilities":{"type":"image"}},
			  {"id":"canvas-pro","name":"Canvas Pro","model_picker_enabled":true,"policy":{"state":"enabled"},"capabilities":{"type":"image"}}]}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		a := asked{path: r.URL.Path, auth: r.Header.Get("Authorization")}
		_ = json.Unmarshal(b, &a.body)
		mu.Lock()
		got = append(got, a)
		status := imageStatus
		mu.Unlock()
		if r.URL.Path == "/images/generations" {
			if status != http.StatusOK {
				w.WriteHeader(status)
				io.WriteString(w, `{"error":{"message":"image API unavailable"}}`)
				return
			}
			io.WriteString(w, `{"data":[{"b64_json":"iVBORw0KGgoAAAANSUhEUgAA"}],"usage":{"input_tokens":5,"output_tokens":100}}`)
			return
		}
		if a.body["model"] == "gpt-4.1" && r.URL.Path == "/chat/completions" {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"code":"model_not_supported","message":"The requested model is not supported."}}`)
	}))
	defer api.Close()
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"token": "image-probe-session", "expires_at": time.Now().Add(time.Hour).Unix(), "endpoints": map[string]string{"api": api.URL}})
	}))
	defer tokens.Close()
	old := CopilotTokenURL
	CopilotTokenURL = tokens.URL
	t.Cleanup(func() { CopilotTokenURL = old })
	p := copilotProvider(copilotApp{User: "image-probe", Token: "gho_image_probe"}, "individual")
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, r := range p.TestModels(t.Context(), []string{"gpt-image-2.5-flare", "canvas-pro", "gpt-4.1"}) {
		if !r.OK || r.Status != http.StatusOK {
			t.Errorf("%s test: %+v", r.Model, r)
		}
	}
	mu.Lock()
	sent := append([]asked(nil), got...)
	mu.Unlock()
	if len(sent) != 3 {
		t.Fatalf("asked %d times: %+v", len(sent), sent)
	}
	remaining := map[string]bool{"gpt-image-2.5-flare": true, "canvas-pro": true, "gpt-4.1": true}
	for _, a := range sent {
		model, _ := a.body["model"].(string)
		if !remaining[model] {
			t.Errorf("unexpected or repeated model %q", model)
		}
		delete(remaining, model)
		if a.auth != "Bearer image-probe-session" {
			t.Errorf("Authorization %q", a.auth)
		}
		if a.body["model"] == "gpt-4.1" {
			if a.path != "/chat/completions" || a.body["messages"] == nil {
				t.Errorf("chat model asked at %s: %v", a.path, a.body)
			}
			continue
		}
		if a.path != "/images/generations" || a.body["prompt"] != "a dot" || a.body["n"] != float64(1) || a.body["messages"] != nil || a.body["stream"] != nil {
			t.Errorf("image model asked at %s: %v", a.path, a.body)
		}
		if strings.HasPrefix(model, "gpt-image-") && a.body["quality"] != "low" {
			t.Errorf("image quality: %v", a.body)
		}
	}
	if len(remaining) != 0 {
		t.Errorf("models not asked: %v", remaining)
	}
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"refused", http.StatusBadRequest},
		{"not found", http.StatusNotFound},
		{"method refused", http.StatusMethodNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			imageStatus, got = tc.status, nil
			mu.Unlock()
			r := p.TestModels(t.Context(), []string{"gpt-image-2.5-flare"})[0]
			if r.OK || r.Status != tc.status || !strings.Contains(r.Error, "image API unavailable") {
				t.Errorf("image refusal: %+v", r)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(got) != 1 || got[0].path != "/images/generations" {
				t.Errorf("image refusal asked chat too: %+v", got)
			}
		})
	}
}
