package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The Routing page's Remove, on one group and on several (QingLong-C,
// #11568): refused while a setting is on the group, with the group and the
// setting's place told apart so the page can say them in its language;
// removed, the agents on it are moved and named.
func TestGroupsDeleteOneInUse(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Pool", "Spare"} {
		if err := provider.SaveGroup(provider.Group{Name: name, Members: []string{"a/m"}}); err != nil {
			t.Fatal(err)
		}
	}
	claude := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(claude), 0o755); err != nil {
		t.Fatal(err)
	}
	on := func(id string) {
		t.Helper()
		if err := os.WriteFile(claude, []byte(`{"model":"group/`+id+`","env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:3425"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	on("pool")
	mux := http.NewServeMux()
	groupRoutes(mux)
	del := func(body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/delete", strings.NewReader(body)))
		out := map[string]any{}
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	left := func() (ids []string) {
		for _, g := range provider.Groups() {
			if !g.Hidden && !g.Auto {
				ids = append(ids, g.ID)
			}
		}
		slices.Sort(ids)
		return ids
	}
	s := settings.Load()
	s.CodexCompactModel, s.Vision = "", "group/pool"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"id":"pool"}`, `{"ids":["spare","pool"]}`} {
		code, out := del(body)
		if code == 200 || !strings.Contains(out["error"].(string), "Pool is used by Image recognition") {
			t.Errorf("%s: %d %v", body, code, out)
		}
		var why []provider.GroupUse
		raw, _ := out["why"].(string)
		if err := json.Unmarshal([]byte(raw), &why); err != nil || len(why) != 1 || why[0].Name != "Pool" || len(why[0].Places) != 1 || why[0].Places[0].Label != "Image recognition" {
			t.Errorf("%s: why %q (%v)", body, raw, err)
		}
		if got := left(); len(got) != 2 {
			t.Errorf("%s: left %v", body, got)
		}
		if b, _ := os.ReadFile(claude); !strings.Contains(string(b), "group/pool") {
			t.Errorf("%s: refused, yet the agent moved: %s", body, b)
		}
	}
	s.Vision = ""
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for id, body := range map[string]string{"pool": `{"id":"pool"}`, "spare": `{"ids":["spare"]}`} {
		on(id)
		code, out := del(body)
		moved, _ := out["moved"].([]any)
		if code != 200 || len(moved) != 1 {
			t.Fatalf("%s: %d, moved %v", body, code, out["moved"])
		}
		if m := moved[0].(map[string]any); m["agent"] != "Claude Code" || m["from"] != "group/"+id {
			t.Errorf("%s: moved %v", body, m)
		}
		var now struct{ Model string }
		if b, _ := os.ReadFile(claude); json.Unmarshal(b, &now) != nil || strings.Contains(now.Model, "group/") {
			t.Errorf("%s: still on it: %s", body, b)
		}
	}
	if got := left(); len(got) != 0 {
		t.Errorf("left %v", got)
	}
}

// A setting left on a group removed before now is said to be missing where
// it is shown, and one on a provider that is; one still served isn't
// (#11568).
func TestSettingsStateNamesPicksMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "gpt-image-2"}}); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.CodexImages = "a/gpt-image-2"
	s.CodexTitles, s.CodexDescriptions, s.CodexPredictions, s.RedactRouteTo = "group/gone", "a/m", "off", "gone/m"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(settingsState())
	if err != nil {
		t.Fatal(err)
	}
	var st struct{ PicksMissing []string }
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	slices.Sort(st.PicksMissing)
	if !slices.Equal(st.PicksMissing, []string{"gone/m", "group/gone"}) {
		t.Errorf("missing: %v", st.PicksMissing)
	}
	s.CodexTitles, s.RedactRouteTo, s.CodexImages = "", "", "a/gone-image"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if got := settingsState().PicksMissing; !slices.Equal(got, []string{"a/gone-image"}) {
		t.Errorf("missing with an image model gone: %v", got)
	}
}
