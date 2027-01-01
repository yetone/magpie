package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The projects sent unmasked (#10565) over the API: one listed, one taken
// off, or both in one call, the list as it is after. A field left out
// changes nothing, and a folder that can't be listed is refused with the
// reason and the list kept as it was.
func TestUnmaskedProjectsRoute(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	site, app := filepath.Join(h, "site"), filepath.Join(h, "app")
	for _, d := range []string{site, app} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.Redact = true; return nil }); err != nil {
		t.Fatal(err)
	}
	srv := Handler(nil, nil)
	post := func(in map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/unmasked-projects", strings.NewReader(string(body))))
		return rec
	}
	set := func(in map[string]any, want ...string) {
		t.Helper()
		rec := post(in)
		var st struct {
			Redact           bool     `json:"redact"`
			UnmaskedProjects []string `json:"unmaskedProjects"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &st); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%v: %d %s", in, rec.Code, rec.Body)
		}
		if !st.Redact || !slices.Equal(st.UnmaskedProjects, want) || !slices.Equal(settings.Load().UnmaskedProjects, want) {
			t.Fatalf("%v gave %q, saved %q, want %q", in, st.UnmaskedProjects, settings.Load().UnmaskedProjects, want)
		}
	}
	set(map[string]any{"add": site}, site)
	set(map[string]any{}, site)
	set(map[string]any{"add": site}, site) // listed once
	set(map[string]any{"add": "~/app"}, site, app)
	for _, c := range []struct{ dir, says string }{
		{h, "home folder"},
		{"~", "home folder"},
		{filepath.Dir(h), "home folder is in that folder"},
		{filepath.VolumeName(h) + string(filepath.Separator), "whole drive"},
		{filepath.Join(h, "gone"), "no folder"},
		{"site", "whole path"},
		{" ", "name a project folder"},
	} {
		if rec := post(map[string]any{"add": c.dir}); rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), c.says) {
			t.Errorf("%q: %d %s, want it refused with %q", c.dir, rec.Code, rec.Body, c.says)
		}
		if got := settings.Load().UnmaskedProjects; !slices.Equal(got, []string{site, app}) {
			t.Fatalf("%q refused, and the list is %q", c.dir, got)
		}
	}
	// Settings says why in its own words, a capital first: redact/settings.js
	// knows these by how they begin and end, or by all they say
	words, err := os.ReadFile("assets/plugins/redact/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	why := func(dir string) string {
		t.Helper()
		var no struct{ Error string }
		if err := json.Unmarshal(post(map[string]any{"add": dir}).Body.Bytes(), &no); err != nil || no.Error == "" {
			t.Fatalf("%q isn't refused with a reason: %v", dir, err)
		}
		return no.Error
	}
	for _, dir := range []string{h, filepath.Dir(h), filepath.VolumeName(h) + string(filepath.Separator)} {
		w := why(dir)
		if key := strconv.Quote(strings.ToUpper(w[:1])+w[1:]) + ": "; strings.Count(string(words), key) != 5 {
			t.Errorf("%s isn't in redact/i18n.js for each of its five languages", key)
		}
	}
	gone := filepath.Join(h, "gone")
	if got, want := why(gone), "there is no folder "+gone+" on this computer"; got != want {
		t.Errorf("a folder that isn't there: %q, want %q", got, want)
	}
	if got := why("site"); !strings.HasPrefix(got, "site isn't a whole path: ") {
		t.Errorf("a path that isn't whole: %q", got)
	}
	// one that is gone from the disk can still be taken off
	if err := os.Remove(app); err != nil {
		t.Fatal(err)
	}
	set(map[string]any{"remove": app}, site)
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	set(map[string]any{"add": app, "remove": site}, app)
	set(map[string]any{"remove": app})
}
