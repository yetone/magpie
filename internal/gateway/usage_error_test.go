package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

func TestUsageMasksEchoedKey(t *testing.T) {
	const key = "orchidvioletmeadowlark"
	for _, path := range []string{"chat", "test", "system one", "plain"} {
		t.Run(path, func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				if token != key {
					t.Error("missing bearer key")
				}
				msg := "Access denied"
				if path != "plain" {
					msg += " for " + token
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprintf(w, `{"error":{"type":"authentication_error","message":%q}}`, msg)
			}))
			defer up.Close()
			p := provider.Provider{ID: "orchid", Name: "Orchid", Key: key, Chat: up.URL + "/v1", Models: []string{"m"}}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			switch path {
			case "test":
				p.TestModels(t.Context(), p.Models)
			case "system one":
				p.Decide = up.URL + "/v1"
				New().systemOne(t.Context(), p, "m", []byte(`{"questions":{}}`))
			default:
				// the caller (an agent, a key holder on the LAN) gets the
				// vendor's refusal, never the provider's key in it
				for _, ask := range []struct{ path, body string }{
					{"/v1/chat/completions", `{"model":"orchid/m","messages":[{"role":"user","content":"hi"}]}`},
					{"/v1/chat/completions", `{"model":"orchid/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
					{"/v1/messages", `{"model":"orchid/m","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`},
					{"/v1/responses", `{"model":"orchid/m","input":"hi"}`},
				} {
					if _, got := sendTo(New(), ask.path, ask.body); strings.Contains(got, key) {
						t.Errorf("%s %s answered with the provider's key: %s", ask.path, ask.body, got)
					}
				}
			}
			b, err := os.ReadFile(usage.Path())
			if err != nil {
				t.Fatal(err)
			}
			var row usage.Record
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &row); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), key) {
				t.Fatalf("usage log contains the bearer key in %q", row.Error)
			}
			want := "Access denied"
			if path != "plain" {
				want += " for " + provider.Mask(key)
			}
			if row.Status != 401 || !strings.Contains(row.Error, want) {
				t.Fatalf("got %d %q, want 401 with %q", row.Status, row.Error, want)
			}
		})
	}
}
