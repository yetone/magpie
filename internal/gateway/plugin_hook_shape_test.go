package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// A plugin's models hook that answers in the config's shape, reasoning
// and modalities beside the model rather than in its capabilities, is
// read as it says: agy-tui 0.1.13 to 0.1.16 lists claude-opus-5-5 with
// its levels as variants and reasoning: true beside them, and every agent
// reading magpie's list (dsh's thinking picker, /v1/models, Codex's levels)
// got none, where agy-cli's, saying it in capabilities, had them
// (lijiho96940561 on X). The models are agy-tui 0.1.16's modelEntry's
// bytes (the fake's $FAKE_AGY_TUI).
func TestPluginHookConfigShape(t *testing.T) {
	t.Setenv("FAKE_AGY_TUI", "1")
	pid := besideFake(t, "agy-tui", &cursorUp{})

	type listed struct {
		Reasoning  bool                      `json:"reasoning"`
		Levels     []struct{ Effort string } `json:"supported_reasoning_levels"`
		Modalities *struct {
			Input []string `json:"input"`
		} `json:"modalities"`
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	var list struct {
		Data []struct {
			ID string `json:"id"`
			listed
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("/v1/models: %v\n%s", err, rec.Body.String())
	}
	got := map[string]listed{}
	for _, m := range list.Data {
		got[m.ID] = m.listed
	}
	efforts := func(m listed) []string {
		out := []string{}
		for _, l := range m.Levels {
			out = append(out, l.Effort)
		}
		return out
	}
	for _, tc := range []struct {
		id     string
		levels []string
		input  []string
	}{
		{"claude-opus-5-5", []string{"low", "high"}, []string{"text", "image"}},
		{"fake-config-shaped", []string{"medium", "high"}, []string{"text", "image"}},
	} {
		m, ok := got[pid+"/"+tc.id]
		if !ok {
			t.Fatalf("%s not listed: %v", tc.id, got)
		}
		if !m.Reasoning || !reflect.DeepEqual(efforts(m), tc.levels) {
			t.Errorf("%s: reasoning %v at %v, want true at %v", tc.id, m.Reasoning, efforts(m), tc.levels)
		}
		if m.Modalities == nil || !reflect.DeepEqual(m.Modalities.Input, tc.input) {
			t.Errorf("%s: modalities %+v, want input %v", tc.id, m.Modalities, tc.input)
		}
	}
	// a model that says nothing of thinking still has no levels
	if m, ok := got[pid+"/gpt-oss-120b-medium"]; !ok || m.Reasoning || len(m.Levels) > 0 {
		t.Errorf("gpt-oss-120b-medium: %+v (listed %v)", m, ok)
	}
}
