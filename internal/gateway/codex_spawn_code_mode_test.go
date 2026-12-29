package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestCodeModeExecNamesEverySubagentModel(t *testing.T) {
	up := setup(t, provider.Responses, &fake{t: t})
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Responses: up.URL + "/v1", Models: []string{"m1", "m2", "review-fast"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetCodexAgentsV1(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetCodexAgentsV1(false) })
	tool := `{"type":"custom","name":"exec","description":"Run JavaScript and discover deferred tools through ALL_TOOLS","format":{"type":"text"}}`
	conversation := `{"type":"custom_tool_call_output","call_id":"fixture","output":"client-owned preview"}`
	for _, lite := range []bool{false, true} {
		t.Run(fmt.Sprintf("Lite %v", lite), func(t *testing.T) {
			body := []byte(`{"model":"fake/m1","instructions":"client-owned instructions","input":[` + conversation + `],"tools":[` + tool + `]}`)
			if lite {
				body = []byte(`{"model":"fake/m1","instructions":"client-owned instructions","input":[` + conversation + `,{"type":"additional_tools","tools":[` + tool + `]}]}`)
			}
			r := httptest.NewRequest("POST", "/v1/responses", nil)
			out := spawnAgentModels(r, body, "fake/m1", false)
			for _, id := range []string{"fake/m1", "fake/m2", "fake/review-fast"} {
				if !strings.Contains(string(out), id) {
					t.Errorf("Code Mode exec does not advertise catalog ID %s: %s", id, out)
				}
			}
			if !strings.Contains(string(out), conversation) || !strings.Contains(string(out), `"instructions":"client-owned instructions"`) {
				t.Errorf("Code Mode changed client-owned context: %s", out)
			}
			if again := spawnAgentModels(r, out, "fake/m1", false); string(again) != string(out) {
				t.Errorf("Code Mode advertised its catalog twice: %s", again)
			}
		})
	}
}

func TestCodeModeExecCatalogIsBoundedAndScoped(t *testing.T) {
	setup(t, provider.Responses, &fake{t: t})
	if err := provider.SetCodexAgentsV1(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetCodexAgentsV1(false) })
	choices := []spawnChoice{{"fixture/duplicate", "Duplicate"}, {"fixture/duplicate", "Duplicate"}}
	for i := range 205 {
		choices = append(choices, spawnChoice{fmt.Sprintf("fixture/catalog-%03d", i), "Fixture"})
	}
	for _, tc := range []struct{ name, kind, description string }{
		{"exec", "custom", "Use ALL_TOOLS"},
		{"exec", "custom", "Execute a command"},
		{"exec", "function", "Use ALL_TOOLS"},
		{"other", "custom", "Use ALL_TOOLS"},
	} {
		tool := map[string]json.RawMessage{"name": rawJSON(tc.name), "type": rawJSON(tc.kind), "description": rawJSON(tc.description)}
		changed := moreSpawnModels(tool, newSpawnList(choices))
		want := tc.name == "exec" && tc.kind == "custom" && strings.Contains(tc.description, "ALL_TOOLS")
		if changed != want {
			t.Errorf("%+v: changed %v, want %v", tc, changed, want)
		}
		if !want {
			continue
		}
		var description string
		json.Unmarshal(tool["description"], &description)
		if strings.Count(description, "fixture/duplicate") != 1 || !strings.Contains(description, "fixture/catalog-198") || strings.Contains(description, "fixture/catalog-199") {
			t.Errorf("Code Mode catalog is not deduplicated and limited to 200 IDs: %s", description)
		}
		// the note goes upstream with the prompt (to OpenAI too): it names
		// neither magpie nor the client's limit
		note := strings.TrimPrefix(description, tc.description)
		for _, w := range []string{"magpie", "Magpie", "Codex", "five", "preview"} {
			if strings.Contains(note, w) {
				t.Errorf("Code Mode's note names %q: %s", w, note)
			}
		}
	}
}

func TestCodeModeExecKeepsKeyAndV2Boundaries(t *testing.T) {
	up := setup(t, provider.Responses, &fake{t: t})
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Responses: up.URL + "/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"model":"fake/m1","tools":[{"type":"custom","name":"exec","description":"Discover tools through ALL_TOOLS"}]}`)
	r := httptest.NewRequest("POST", CodexPath+"/responses", nil)
	if got := spawnAgentModels(r, body, "fake/m1", true); string(got) != string(body) {
		t.Errorf("V2 Code Mode gained V1 model overrides: %s", got)
	}
	if err := provider.SetCodexAgentsV1(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetCodexAgentsV1(false) })
	st := settings.Load()
	st.CodexSubagentModel = "fake/m1"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	r = r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: "fixture", Models: []string{"fake/m1"}}))
	for _, codexPath := range []bool{false, true} {
		out := string(spawnAgentModels(r, body, "fake/m1", codexPath))
		if !strings.Contains(out, "fake/m1") || strings.Contains(out, "fake/m2") {
			t.Errorf("Code Mode ignored the calling key's catalog (CodexPath %v): %s", codexPath, out)
		}
		if !strings.Contains(out, "takes precedence") {
			t.Errorf("Code Mode omitted the fixed subagent model warning: %s", out)
		}
	}
}

func TestCodeModeExecCatalogReachesResponsesUpstream(t *testing.T) {
	f := &fake{t: t, reply: sse(`data: {"type":"response.created","response":{"id":"r1"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":9,"output_tokens":2}}}`)}
	up := setup(t, provider.Responses, f)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Responses: up.URL + "/v1", Models: []string{"m1", "m2", "private-model"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetCodexAgentsV1(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetCodexAgentsV1(false) })
	keys, secrets := newCaller(t, "Code Mode fixture")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"fake/m1", "fake/m2"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	tool := `{"type":"custom","name":"exec","description":"Discover deferred tools through ALL_TOOLS","format":{"type":"text"}}`
	for _, lite := range []bool{false, true} {
		t.Run(fmt.Sprintf("Lite %v", lite), func(t *testing.T) {
			body := `{"model":"fake/m1","input":[{"role":"user","content":"List available subagent models"}],"tools":[` + tool + `],"stream":true}`
			if lite {
				body = `{"model":"fake/m1","input":[{"role":"user","content":"List available subagent models"},{"type":"additional_tools","tools":[` + tool + `]}],"stream":true}`
			}
			r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
			r.Header.Set("User-Agent", "codex_cli_rs/0.166.0")
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+secrets[0])
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("Code Mode request failed: %d %s", w.Code, w.Body.String())
			}
			if !strings.Contains(string(f.got), "fake/m2") || !strings.Contains(string(f.got), "V1 subagent model overrides") {
				t.Errorf("Responses upstream did not receive the Code Mode catalog: %s", f.got)
			}
			if strings.Contains(string(f.got), "fake/private-model") {
				t.Errorf("Responses upstream received a model outside the calling key's allowance: %s", f.got)
			}
		})
	}
}
