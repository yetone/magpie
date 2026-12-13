package gui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// A side call's cooler try (temperature 0, thinking off) to an OpenAI
// reasoning model behind a relay goes without the temperature: it is
// magpie's own, and OpenAI refuses it at any effort but none (zyh6036 on
// X, the classifier's sibling). Before, the relay was sent it, answered
// 400, and the call spent a third request asked again without.
func TestSideCallCoolTryLeavesOwnTemperature(t *testing.T) {
	sandboxHome(t)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	var mu sync.Mutex
	var bodies []map[string]any
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if _, ok := body["temperature"]; ok {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Unsupported value: 'temperature' does not support 0 with this model. Only the default (1) value is supported.","type":"invalid_request_error","param":"temperature","code":"unsupported_value"}}`)
			return
		}
		if _, ok := body["reasoning_effort"]; ok {
			io.WriteString(w, glmCutChat(int64(body["max_tokens"].(float64))))
			return
		}
		io.WriteString(w, chatReply(`{"merge":[]}`, "stop"))
	}))
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "rl", Name: "Relay", Chat: up.URL + "/v1", Models: []string{"gpt-6.2-sol"}, Key: "k"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "gpt-6.2-sol", Reasoning: true, Efforts: []string{"low", "medium", "high", "xhigh", "max"}}}); err != nil {
		t.Fatal(err)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })

	got, err := completeVia(served.Load(), context.Background(), "rl/gpt-6.2-sol", "high", "s", "u")
	if err != nil || got != `{"merge":[]}` {
		t.Fatalf("%q %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0]["reasoning_effort"] != "high" {
		t.Fatalf("asked %d times: %v", len(bodies), bodies)
	}
	if _, ok := bodies[1]["temperature"]; ok {
		t.Fatalf("the cooler try went with temperature: %v", bodies[1])
	}
}
