package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// TestClaudeVersionedTierAliasSurvivesSyncAndDisconnect covers Claude Code 2.1.316's one-time migration of a tier alias
// and the values that magpie must keep while it reads the migrated spelling
func TestClaudeVersionedTierAliasSurvivesSyncAndDisconnect(t *testing.T) {
	for _, c := range []struct {
		tier, version string
	}{
		{tier: "sonnet", version: "sonnet-4-5-20250929"},
		{tier: "opus", version: "opus-4-5-20251101"},
		{tier: "haiku", version: "haiku-4-5-20251001"},
		{tier: "fable", version: "fable-5-1-20261001"},
	} {
		for _, mark := range []string{"", "[1m]"} {
			t.Run(c.tier+mark, func(t *testing.T) {
				home := syncHome(t)
				if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "k", Models: []string{"main"}}); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(home, ".claude", "settings.json")
				writeFile(t, path, `{"model":"own-model","extra":"keep","env":{"MY_OWN":"x","ANTHROPIC_BASE_URL":"https://user.example/v1","ANTHROPIC_AUTH_TOKEN":"user-token","ANTHROPIC_DEFAULT_SONNET_MODEL":"own-sonnet"}}`)
				a := claude(home)
				if err := a.Connect(); err != nil {
					t.Fatal(err)
				}
				ref := "relay/main" + mark
				if err := a.Field("model").Set(ref); err != nil {
					t.Fatal(err)
				}
				if err := edit.SetJSON(path, edit.KV{Path: "model", Value: c.version + mark}); err != nil {
					t.Fatal(err)
				}
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
				if got := a.Field("model").Get(); got != ref {
					t.Fatalf("migrated %q read as %q, want %q\n%s", c.version+mark, got, ref, readFile(path))
				}
				if got, _ := edit.GetJSON(path, "extra"); got != "keep" {
					t.Fatalf("sync changed user's extra value to %q", got)
				}
				if got, _ := edit.GetJSON(path, "env.MY_OWN"); got != "x" {
					t.Fatalf("sync changed user's env value to %q", got)
				}
				if err := a.Disconnect(); err != nil {
					t.Fatal(err)
				}
				if got, _ := edit.GetJSON(path, "model"); got != "own-model" {
					t.Fatalf("disconnect did not restore user's model: %q", got)
				}
				if got, _ := edit.GetJSON(path, "extra"); got != "keep" {
					t.Fatalf("unwire changed user's extra value to %q", got)
				}
				if got, _ := edit.GetJSON(path, "env.MY_OWN"); got != "x" {
					t.Fatalf("unwire changed user's env value to %q", got)
				}
			})
		}
	}
}

// TestClaudeVersionedTierAliasRoutesThroughGateway checks the migrated alias
// through the gateway's real handler and a local fake Anthropic endpoint
func TestClaudeVersionedTierAliasRoutesThroughGateway(t *testing.T) {
	home := syncHome(t)
	var mu sync.Mutex
	var models []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var got struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &got)
		mu.Lock()
		models = append(models, got.Model)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg","type":"message","role":"assistant","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	t.Cleanup(upstream.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: upstream.URL, Models: []string{"main", "sonnet", "opus", "haiku", "fable", "claude-sonnet-4-5-20250929"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{"model":"sonnet-4-5-20250929[1m]","env":{"ANTHROPIC_BASE_URL":"`+gateway.URL()+`","ANTHROPIC_AUTH_TOKEN":"`+gateway.TokenFor("claude")+`","ANTHROPIC_DEFAULT_SONNET_MODEL":"relay/main[1m]","ANTHROPIC_DEFAULT_OPUS_MODEL":"relay/opus","ANTHROPIC_DEFAULT_HAIKU_MODEL":"relay/haiku","ANTHROPIC_DEFAULT_FABLE_MODEL":"relay/fable"}}`)
	oldStandIn := gateway.StandIn
	gateway.StandIn = StandIn
	t.Cleanup(func() { gateway.StandIn = oldStandIn })
	handler := gateway.New().Handler()
	send := func(model, key string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"`+model+`","max_tokens":5,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("User-Agent", "claude-cli/2.1.316 (external, cli)")
		req.Header.Set("x-api-key", key)
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	lastModel := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(models) == 0 {
			return ""
		}
		return models[len(models)-1]
	}
	check := func(asked, want string) {
		t.Helper()
		code, body := send(asked, gateway.TokenFor("claude"))
		if code != 200 || lastModel() != want {
			t.Fatalf("%s: %d %s, upstream got %q, want %q", asked, code, body, lastModel(), want)
		}
	}
	check("sonnet-4-5-20250929[1m]", "main")
	check("opus-4-5-20251101", "opus")
	check("haiku-4-5-20251001", "haiku")
	check("fable-5-1-20261001", "fable")
	// A provider/model name remains an explicit served pick, with its own id.
	check("relay/claude-sonnet-4-5-20250929", "claude-sonnet-4-5-20250929")
	before := lastModel()
	if code, body := send("sonnet-4-5-20250929[1m]", gateway.TokenFor("codex")); code != 404 {
		t.Fatalf("another agent: %d %s, want unknown model", code, body)
	}
	if got := lastModel(); got != before {
		t.Fatalf("another agent reached upstream with model %q", got)
	}
}

// TestClaudeVersionedTierAliasRecognition keeps the migration spelling
// narrow: only a dated tier name, optionally marked [1m], is an alias
func TestClaudeVersionedTierAliasRecognition(t *testing.T) {
	for _, c := range []struct {
		value, want string
	}{
		{"sonnet-4-5-20250929", "sonnet"},
		{"sonnet-4-5-20250929[1m]", "sonnet"},
		{"opus-4-5-20251101", "opus"},
		{"haiku-4-5-20251001", "haiku"},
		{"fable-5-1-20261001", "fable"},
		{"sonnet-latest", ""},
		{"sonnet-4-x-20250929", ""},
		{"vendor/sonnet-4-5-20250929", ""},
		{"claude-sonnet-4-5-20250929", ""},
		{"deepseek-sonnet-4-5-20250929", ""},
		{"sonnet-4-5-20250929:high", ""},
	} {
		if got := claudeVersionedTierAlias(c.value); got != c.want {
			t.Errorf("claudeVersionedTierAlias(%q) = %q, want %q", c.value, got, c.want)
		}
	}
}

// TestClaudeVersionedTierAliasLeavesAChangedModel verifies a later user pick
// stops the migrated alias from being treated as magpie's during Sync or exit
func TestClaudeVersionedTierAliasLeavesAChangedModel(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "k", Models: []string{"main"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{"model":"own-model","env":{"ANTHROPIC_BASE_URL":"https://user.example/v1","ANTHROPIC_AUTH_TOKEN":"user-token"}}`)
	a := claude(home)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set("relay/main"); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(path, edit.KV{Path: "model", Value: "user-model"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got, _ := edit.GetJSON(path, "model"); got != "user-model" {
		t.Fatalf("sync overwrote the user's model with %q", got)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got, _ := edit.GetJSON(path, "model"); got != "user-model" {
		t.Fatalf("disconnect overwrote the user's model with %q", got)
	}
}
