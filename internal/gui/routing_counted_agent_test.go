package gui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// A client the user counts as an agent on the Usage page (Count as an
// agent…, #1958) is drawn under that agent on the Routing page too
// (Norethcy on X: Usage › Overview had the tool's calls under the agent,
// Routing still had the tool apart). The live trace, a day's history and
// one route all go through pricedRoutes. A count changed after the first
// read is drawn at once, and counting it on its own again draws the
// client's own name. An agent the user counted nothing as is left as it
// was.
func TestRoutingCountsClientAsAgent(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	count := func(as string) {
		t.Helper()
		rec := httptest.NewRecorder()
		body := `{"count":{"client":"hermes-codex-thread-bridge","as":"` + as + `"}}`
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/usage/arrange", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("count as %q: %d %s", as, rec.Code, rec.Body)
		}
	}
	routes := []gateway.Route{
		{ID: 1, Agent: "hermes-codex-thread-bridge", Provider: "deepseek", Model: "deepseek-v4"},
		{ID: 2, Agent: "claude", Provider: "deepseek", Model: "deepseek-v4"},
	}
	agents := func() []string {
		var out []string
		for _, r := range pricedRoutes(routes) {
			out = append(out, r.Agent)
		}
		return out
	}
	want := func(w ...string) {
		t.Helper()
		if got := agents(); strings.Join(got, ",") != strings.Join(w, ",") {
			t.Fatalf("agents %v, want %v", got, w)
		}
	}
	want("hermes-codex-thread-bridge", "claude")
	count("codex")
	want("codex", "claude")
	if routes[0].Agent != "hermes-codex-thread-bridge" {
		t.Fatalf("the gateway's own route was renamed: %q", routes[0].Agent)
	}
	count("")
	want("hermes-codex-thread-bridge", "claude")
}
