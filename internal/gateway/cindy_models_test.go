package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// #10918: Cindy's /agent/cindy/v1/models path (and legacy /v1/models with
// Bearer magpie-cindy) both filter models using settings.HiddenModels["cindy"].
func TestCindyModelsFilteredByHiddenModels(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "cindy", Name: "Cindy", Names: []string{"cindy"}, UA: []string{"cindy"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })

	if err := provider.Save(provider.Provider{
		ID: "relay", Name: "Relay", Key: "k",
		Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5", "gpt-5-mini"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetHiddenModels("cindy", []string{"relay/gpt-5-mini"}); err != nil {
		t.Fatal(err)
	}

	h := lanGuard(New().Handler())
	listIDs := func(path, auth string) []string {
		t.Helper()
		r := httptest.NewRequest("GET", "http://127.0.0.1:3425"+path, nil)
		r.RemoteAddr = "127.0.0.1:50000"
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("GET %s -> %d: %s", path, w.Code, w.Body)
		}
		var out struct {
			Data []struct{ ID string } `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(out.Data))
		for i, m := range out.Data {
			ids[i] = m.ID
		}
		return ids
	}

	for _, tc := range []struct {
		name, path, auth string
	}{
		{"agent path without key", "/agent/cindy/v1/models", ""},
		{"agent path with cindy key", "/agent/cindy/v1/models", "Bearer magpie-cindy"},
		{"legacy /v1/models with cindy key", "/v1/models", "Bearer magpie-cindy"},
	} {
		ids := listIDs(tc.path, tc.auth)
		if !slices.Contains(ids, "relay/gpt-5") || slices.Contains(ids, "relay/gpt-5-mini") {
			t.Errorf("%s: got %v, want relay/gpt-5 without relay/gpt-5-mini", tc.name, ids)
		}
	}
}
