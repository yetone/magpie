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
		if code == 200 || !strings.Contains(out["error"].(string), "Pool is used by Settings › Models › Image recognition") {
			t.Errorf("%s: %d %v", body, code, out)
		}
		var why []provider.Used
		raw, _ := out["used"].(string)
		if err := json.Unmarshal([]byte(raw), &why); err != nil || len(why) != 1 || why[0].Name != "Pool" || len(why[0].Places) != 1 || why[0].Places[0].Label != "Image recognition" {
			t.Errorf("%s: used %q (%v)", body, raw, err)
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

// The editor's Remove and the one of several, on a provider a setting is on
// a model of (#11601): refused, with the setting's place told apart as for a
// group; of several, the others go.
func TestProviderDeleteOneInUse(t *testing.T) {
	sandboxHome(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := provider.Save(provider.Provider{ID: id, Name: "Relay " + id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	s := settings.Load()
	s.Vision, s.Translate = "a/m", "a/m"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) (int, []byte) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w.Code, w.Body.Bytes()
	}
	named := func(what string, used []provider.Used) {
		t.Helper()
		if len(used) != 1 || used[0].Name != "Relay a" || len(used[0].Places) != 2 ||
			used[0].Places[0].Label != "Image recognition" || used[0].Places[1].Label != "Translation" {
			t.Errorf("%s: used %+v", what, used)
		}
	}
	for _, r := range [][2]string{{"/api/provider/delete", `{"id":"a"}`}, {"/api/providers/delete", `{"ids":["a"]}`}} {
		code, b := post(r[0], r[1])
		var out struct{ Error, Used string }
		if err := json.Unmarshal(b, &out); err != nil || code == 200 || !strings.Contains(out.Error, "Relay a is used by Settings › Models › Image recognition, Settings › Models › Advanced › Translation") {
			t.Fatalf("%s: %d %s", r[0], code, b)
		}
		var used []provider.Used
		if err := json.Unmarshal([]byte(out.Used), &used); err != nil {
			t.Fatalf("%s: used %q: %v", r[0], out.Used, err)
		}
		named(r[0], used)
	}
	code, b := post("/api/providers/delete", `{"ids":["a","b"]}`)
	var st providersJSON
	if err := json.Unmarshal(b, &st); err != nil || code != 200 || len(st.Unremoved) != 1 || st.Unremoved[0].ID != "a" {
		t.Fatalf("several: %d, unremoved %+v (%v)", code, st.Unremoved, err)
	}
	named("several", st.Unremoved[0].Used)
	var left []string
	for _, p := range provider.All() {
		left = append(left, p.ID)
	}
	if slices.Sort(left); !slices.Equal(left, []string{"a", "c"}) {
		t.Errorf("left %v", left)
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
