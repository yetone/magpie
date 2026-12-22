package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #5749 (shin4; IceCodeNew's reference test): the editor's Decisions URL
// is saved as a base, kept by a save that leaves it out, and cleared by an
// empty one; a new OpenAI provider has none, so its decisions go where its
// chat does until the user says otherwise.
func TestProviderDecisionsURL(t *testing.T) {
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("save %s: %d %s", body, w.Code, w.Body)
		}
	}
	check := func(id, want string, takes bool) {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Decisions != want {
			t.Fatalf("saved Decisions URL %q, want %q", p.Decisions, want)
		}
		b, err := json.Marshal(providerInfo(*p, nil))
		if err != nil {
			t.Fatal(err)
		}
		var row struct {
			Decisions      string `json:"decisions"`
			TakesDecisions bool   `json:"takesDecisions"`
		}
		if err := json.Unmarshal(b, &row); err != nil {
			t.Fatal(err)
		}
		if row.Decisions != want || row.TakesDecisions != takes {
			t.Fatalf("editor's row %+v, want %q shown %v", row, want, takes)
		}
	}
	post(`{"id":"openai","preset":"openai","key":"test-key","new":true}`)
	check("openai", "", true)
	post(`{"id":"openai","preset":"openai","decisions":" https://api.openai.com/separate/v1/decisions/ "}`)
	check("openai", "https://api.openai.com/separate/v1", true)
	post(`{"id":"openai","preset":"openai","name":"Renamed"}`)
	check("openai", "https://api.openai.com/separate/v1", true)
	post(`{"id":"openai","preset":"openai","decisions":""}`)
	check("openai", "", true)

	// a relay's key for chat, OpenAI's Decisions API beside it
	post(`{"id":"relay","name":"Relay","key":"relay-key","chat":"https://relay.example/v1","new":true}`)
	check("relay", "", false)
	post(`{"id":"relay","name":"Relay","chat":"https://relay.example/v1","decisions":"https://api.openai.com/v1"}`)
	check("relay", "https://api.openai.com/v1", true)
	post(`{"id":"relay","name":"Relay","chat":"https://relay.example/v2"}`)
	check("relay", "https://api.openai.com/v1", true)
}
