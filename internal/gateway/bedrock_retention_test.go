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

// retentionSaid is what Bedrock answers a model that needs human review
// (Claude Opus 5.6, Fable 5.1 and 5.2) for an account whose data retention
// mode allows none, as reported in pydantic/pydantic-ai#8170 and
// posit-dev/ai-lib#35: a 400 ValidationException.
const retentionSaid = "data retention mode 'default' is not available for this model"

// mantleRetentionSaid is why Bedrock Mantle says such a model is
// unavailable (its models list's status_reason, AWS's data-retention page).
const mantleRetentionSaid = "This model is not available under data retention mode 'default'."

// Bedrock refusing Claude Opus 5.6 for the account's data retention mode
// is about that setting and that model alone: neither the key nor its
// other models rest, the agent is told AWS's own words whichever API it
// speaks, and the model answers at once when the mode is set in AWS.
func TestBedrockRetentionRefusalRestsNothing(t *testing.T) {
	for _, x := range []struct{ name, said, body string }{
		{"aws", retentionSaid, `{"message":"` + retentionSaid + `"}`},
		{"anthropic", retentionSaid, `{"type":"error","error":{"type":"invalid_request_error","message":"` + retentionSaid + `"}}`},
		{"mantle", mantleRetentionSaid, `{"error":{"type":"invalid_request_error","code":"validation_error","message":"` + mantleRetentionSaid + `"}}`},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			up := &bedrock{}
			var mu sync.Mutex
			refuse, asked := true, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(strings.NewReader(string(b)))
				var v struct {
					Model string `json:"model"`
				}
				json.Unmarshal(b, &v)
				mu.Lock()
				no := refuse && v.Model == "global.anthropic.claude-opus-5-6"
				if v.Model == "global.anthropic.claude-opus-5-6" {
					asked++
				}
				mu.Unlock()
				if no {
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("X-Amzn-ErrorType", "ValidationException")
					w.WriteHeader(http.StatusBadRequest)
					io.WriteString(w, x.body)
					return
				}
				up.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			p, err := provider.FromPreset("bedrock")
			if err != nil {
				t.Fatal(err)
			}
			p.Key = "ABSK-test"
			p.Anthropic, p.Chat, p.Responses = srv.URL+"/anthropic", srv.URL+"/openai/v1", ""
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			n := func() int {
				mu.Lock()
				defer mu.Unlock()
				c := asked
				asked = 0
				return c
			}
			for _, a := range []struct{ name, path, body string }{
				{"messages", "/v1/messages", `{"model":"bedrock/%","max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`},
				{"chat", "/v1/chat/completions", `{"model":"bedrock/%","max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`},
				{"responses", "/v1/responses", `{"model":"bedrock/%","input":"hi"}`},
			} {
				ask := func(model string) (int, string) { return post(t, a.path, strings.Replace(a.body, "%", model, 1)) }
				code, body := ask("global.anthropic.claude-opus-5-6")
				if code != http.StatusBadRequest || !strings.Contains(body, x.said) || n() != 1 {
					t.Errorf("%s: Opus 5.6: %d %s", a.name, code, body)
				}
				noneRested(t, "bedrock")
				if code, body := ask("global.anthropic.claude-opus-5-5"); code != 200 || !strings.Contains(body, "from claude") {
					t.Errorf("%s: Opus 5.5 after it: %d %s", a.name, code, body)
				}
				if code, body := ask("openai.gpt-oss-120b-1:0"); code != 200 || !strings.Contains(body, "from chat") {
					t.Errorf("%s: gpt-oss after it: %d %s", a.name, code, body)
				}
			}
			// in a group the next member, which needs no such setting,
			// answers, and nothing rests
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"bedrock/global.anthropic.claude-opus-5-6", "bedrock/global.anthropic.claude-opus-5-5"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			code, body := post(t, "/v1/messages", `{"model":"group/g","max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, "from claude") || n() != 1 || up.last().model != "global.anthropic.claude-opus-5-5" {
				t.Errorf("group: %d %s (last %s)", code, body, up.last().model)
			}
			noneRested(t, "bedrock")
			// the mode set in AWS: the model answers at once
			mu.Lock()
			refuse = false
			mu.Unlock()
			if code, body := post(t, "/v1/messages", `{"model":"group/g","max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`); code != 200 || up.last().model != "global.anthropic.claude-opus-5-6" {
				t.Errorf("once set: %d %s (last %s)", code, body, up.last().model)
			}
		})
	}
}
