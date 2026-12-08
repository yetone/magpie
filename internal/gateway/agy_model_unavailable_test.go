package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const agyAccountModelRefusal = `{"error":{"message":"Antigravity (local agy CLI): agy bridge: model gemini-4-neon is unavailable to this agy account; another signed-in agy account lists it (HTTP 400, invalid_request_error)","type":"invalid_request_error"}}`

// The agy plugin's 400 for a model one account lacks asks the next key or
// group member, rests only that model, and the account's other models
// still answer (#9129).
func TestAgyModelUnavailableHandsOnAndRestsOnlyTheModel(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		name := "next key"
		if grouped {
			name = "next group member"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			var mu sync.Mutex
			var calls []string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				mu.Lock()
				calls = append(calls, key+":"+req.Model)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				if key == "first" && req.Model == "gemini-4-neon" {
					w.WriteHeader(http.StatusBadRequest)
					io.WriteString(w, agyAccountModelRefusal)
					return
				}
				io.WriteString(w, `{"id":"from-`+key+`","choices":[{"message":{"role":"assistant","content":"answered"},"finish_reason":"stop"}]}`)
			}))
			defer up.Close()
			p := provider.Provider{ID: "bridge", Name: "Bridge", Chat: up.URL + "/v1", Key: "first", Models: []string{"gemini-4-neon", "gemini-4-carbon"}}
			model := "bridge/gemini-4-neon"
			if grouped {
				other := p
				other.ID, other.Key = "other", "second"
				if err := provider.Save(other); err != nil {
					t.Fatal(err)
				}
			} else {
				p.Keys = []provider.KeyAccount{{Name: "Second", Key: "second"}}
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			if grouped {
				if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Routing: "order", Members: []string{model, "other/gemini-4-neon"}}); err != nil {
					t.Fatal(err)
				}
				model = "group/g"
			}
			s := New()
			send := func(model string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)))
				return rec
			}
			for range 2 {
				if rec := send(model); rec.Code != 200 || !strings.Contains(rec.Body.String(), "from-second") {
					t.Fatalf("model refused by one account stopped the request: %d %s", rec.Code, rec.Body)
				}
			}
			if rec := send("bridge/gemini-4-carbon"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "from-first") {
				t.Fatalf("the first account's other model: %d %s", rec.Code, rec.Body)
			}
			mu.Lock()
			defer mu.Unlock()
			want := "first:gemini-4-neon,second:gemini-4-neon,second:gemini-4-neon,first:gemini-4-carbon"
			if got := strings.Join(calls, ","); got != want {
				t.Fatalf("upstream calls = %s, want %s", got, want)
			}
		})
	}
}
