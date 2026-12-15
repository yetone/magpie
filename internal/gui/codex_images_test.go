package gui

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Where Codex's own image tool draws (kaitalinq on Discord) is set on its
// own: an image model Settings › Models › Images offers, "session" for the
// conversation's provider, or "" for the ChatGPT accounts. A chat model or
// a name no image model has is refused and the value kept, and the
// Settings page's other saves keep it.
func TestCodexImagesSetting(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Responses: "http://127.0.0.1:9/v1"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", p.Responses, []catalog.Model{{ID: "text"}, {ID: "gpt-image-2.6-sunburst", Draws: true}}); err != nil {
		t.Fatal(err)
	}
	call := func(path, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if settings.Load().CodexImages != "" {
		t.Fatal("set by default")
	}
	code, out := call("/api/settings/codex-images", `{"model":"relay/gpt-image-2.6-sunburst"}`)
	if code != 200 || out["codexImages"] != "relay/gpt-image-2.6-sunburst" || settings.Load().CodexImages != "relay/gpt-image-2.6-sunburst" {
		t.Fatalf("an image model: %d %v", code, out["codexImages"])
	}
	if code, _ := call("/api/settings", `{"theme":"dark"}`); code != 200 || settings.Load().CodexImages != "relay/gpt-image-2.6-sunburst" {
		t.Errorf("another save (%d) lost the setting: %q", code, settings.Load().CodexImages)
	}
	for _, bad := range []string{"relay/text", "nope/x", "gpt-image-2", "off", "relay/"} {
		if code, _ := call("/api/settings/codex-images", `{"model":"`+bad+`"}`); code < 400 || settings.Load().CodexImages != "relay/gpt-image-2.6-sunburst" {
			t.Errorf("%s: %d, %q", bad, code, settings.Load().CodexImages)
		}
	}
	for _, id := range []string{"session", ""} {
		if code, _ := call("/api/settings/codex-images", `{"model":"`+id+`"}`); code != 200 || settings.Load().CodexImages != id {
			t.Fatalf("%q: %d, %q", id, code, settings.Load().CodexImages)
		}
	}
}
