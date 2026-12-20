package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Arobotmaster (jinpwng on X, #10878): magpie offered Infinitary
// codex/gpt-6.3-astra's "ultra" and "persistent", and calls asking for
// them came back "max" and "disabled". Both are Codex's own: Codex sends
// Ultra as the entry's multi-agent effort, else max, beside agents of its
// own, and Persistent as "disabled" beside its persistent-mode
// instructions (codex-rs openai_models/reasoning_effort.rs). Another agent
// asking for them gets neither part, so only Codex's lists offer them, and
// another magpie's, which hands them to its own Codex.
func TestCodexOnlyLevelsListedToCodexAlone(t *testing.T) {
	codexAstra63(t)
	t.Setenv("MAGPIE_ADDR", "")
	// package agent lists the agents (usage.Agents), and isn't linked here
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "infinitary", Names: []string{"infinitary"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	const id = "codex/gpt-6.3-astra"
	codexOnly := func(ls []string) bool {
		return slices.Contains(ls, "ultra") || slices.Contains(ls, provider.PersistentEffort)
	}

	listed := func(path string, h map[string]string) []string {
		t.Helper()
		req := httptest.NewRequest("GET", "http://127.0.0.1:3425"+path, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		for k, v := range h {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		// as served: the guard takes the agent's path (takeAgentPath)
		lanGuard(New().Handler()).ServeHTTP(rec, req)
		var one struct {
			ID     string            `json:"id"`
			Levels []json.RawMessage `json:"supported_reasoning_levels"`
			Flat   []string          `json:"reasoning_levels"`
		}
		var out struct {
			Data []json.RawMessage `json:"data"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &out) != nil || rec.Code != 200 {
			t.Fatalf("%s: %d: %s", path, rec.Code, rec.Body)
		}
		rows := out.Data
		if strings.HasSuffix(path, id) {
			rows = []json.RawMessage{rec.Body.Bytes()}
		}
		for _, r := range rows {
			if json.Unmarshal(r, &one) == nil && one.ID == id {
				var got []string
				for _, l := range one.Levels {
					var o struct {
						Effort string `json:"effort"`
					}
					json.Unmarshal(l, &o)
					got = append(got, o.Effort)
				}
				if !slices.Equal(got, one.Flat) {
					t.Fatalf("%s: supported_reasoning_levels %v, reasoning_levels %v", path, got, one.Flat)
				}
				return got
			}
		}
		t.Fatalf("%s: %s not listed: %s", path, id, rec.Body)
		return nil
	}

	key := map[string]string{"Authorization": "Bearer " + TokenFor("infinitary")}
	for _, c := range []struct {
		name, path string
		h          map[string]string
	}{
		{"Infinitary's path", "/agent/infinitary/v1/models", nil},
		{"Infinitary's key", "/v1/models", key},
		{"Infinitary's model", "/v1/models/" + id, key},
		{"a client naming no agent", "/v1/models", nil},
	} {
		got := listed(c.path, c.h)
		if codexOnly(got) || !slices.Contains(got, "max") {
			t.Errorf("%s offered %v: Codex's own levels, or no max", c.name, got)
		}
	}

	shown, _ := provider.CatalogFor("infinitary")
	for _, e := range shown {
		if e.ID == id && codexOnly(e.Efforts) {
			t.Errorf("magpie models infinitary: %v", e.Efforts)
		}
	}
	if e, ok := provider.ShownEntry("infinitary", id); !ok || codexOnly(e.Efforts) {
		t.Errorf("Infinitary's entry: %v (%v)", e.Efforts, ok)
	}

	// Codex's own list still offers both, as does another magpie's,
	// which offers them to its own Codex
	codex, _ := provider.CatalogFor("codex")
	for _, e := range codex {
		if e.ID == id && (!slices.Contains(e.Efforts, "ultra") || !slices.Contains(e.Efforts, provider.PersistentEffort)) {
			t.Errorf("Codex offered %v", e.Efforts)
		}
	}
	for _, h := range []map[string]string{{provider.DrawersHeader: "1"}, {"Authorization": key["Authorization"], provider.DrawersHeader: "1"}} {
		if got := listed("/v1/models", h); !slices.Contains(got, "ultra") || !slices.Contains(got, provider.PersistentEffort) {
			t.Errorf("another magpie (%v) offered %v", h, got)
		}
	}
}

// codexAstra63 signs Codex in to a Pro ChatGPT account whose backend lists
// gpt-6.3-astra as Codex's models.json gives it: low to max, ultra and
// persistent.
func codexAstra63(t *testing.T) {
	t.Helper()
	fresh(t)
	home := os.Getenv("HOME")
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), mustJSON(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token": claims(map[string]any{"email": "pro@example.com",
			"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro"}}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "who": "acct-pro"}),
		"refresh_token": "r-acct-pro", "account_id": "acct-pro"}}), 0o600)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		var ls []map[string]any
		for _, l := range []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"} {
			ls = append(ls, map[string]any{"effort": l, "description": ""})
		}
		w.Write(mustJSON(map[string]any{"models": []map[string]any{{"slug": "gpt-6.3-astra", "display_name": "GPT-6.3-Astra",
			"visibility": "list", "priority": 1, "supported_reasoning_levels": ls, "default_reasoning_level": "low",
			"multi_agent_reasoning_effort": "xhigh",
			"input_modalities":             []string{"text", "image"}, "context_window": 272000, "supported_in_api": true}}}))
	}))
	t.Cleanup(up.Close)
	old := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })
}
