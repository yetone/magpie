package gui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

func TestUseForHidesNothingUntilPicked(t *testing.T) {
	if h, b := useForHidden(settings.Settings{UseFor: []string{"own"}}, nil); h != nil || b != nil {
		t.Fatalf("not picked yet, yet hidden %v back %v", h, b)
	}
	all := settings.Settings{UseForChosen: true, UseFor: []string{useForAll}}
	if h, b := useForHidden(all, nil); h != nil || b != nil {
		t.Fatalf("everything shown, yet hidden %v back %v", h, b)
	}
}

func TestUseForPicksShowTheirPages(t *testing.T) {
	s := settings.Settings{UseForChosen: true, UseFor: []string{"own", "sub", "pool"}}
	h, b := useForHidden(s, nil)
	want := []string{"routing", "groups", "gateway", "masking"}
	if !slices.Equal(h, want) || len(b) != 0 {
		t.Fatalf("hidden %v back %v, want hidden %v", h, b, want)
	}
	// none picked: the base pages alone
	h, _ = useForHidden(settings.Settings{UseForChosen: true}, nil)
	if !slices.Equal(h, useForPages) {
		t.Fatalf("no picks hid %v, want every page that can be: %v", h, useForPages)
	}
	// a page kept after the pick stays
	s.UseForShown = []string{"gateway"}
	if h, _ = useForHidden(s, nil); slices.Contains(h, "gateway") {
		t.Fatalf("a kept page hidden: %v", h)
	}
}

// a page whose built-in is in use is never hidden, picked or not: what
// the user made there would go on working with nowhere to see it
func TestUseForNeverHidesWhatIsInUse(t *testing.T) {
	s := settings.Settings{UseForChosen: true, UseFor: []string{"sub"}}
	list := []builtinJSON{
		{ID: "routing", On: true, InUse: 2},
		{ID: "redact", On: true, InUse: 1},
		{ID: "gateway", On: true, InUse: 0},
		{ID: "library", On: false, InUse: 3}, // off: its switch hides it already
	}
	h, b := useForHidden(s, list)
	for _, p := range []string{"routing", "groups", "masking"} {
		if slices.Contains(h, p) {
			t.Fatalf("%s is in use, yet hidden: %v", p, h)
		}
		if !slices.Contains(b, p) {
			t.Fatalf("%s back in the sidebar unsaid: back %v", p, b)
		}
	}
	if !slices.Contains(h, "gateway") || !slices.Contains(h, "library") {
		t.Fatalf("unused pages shown: hidden %v", h)
	}
	// told once: kept, it isn't back again
	s.UseForShown = b
	if _, b2 := useForHidden(s, list); len(b2) != 0 {
		t.Fatalf("said again: %v", b2)
	}
}

func useForHome(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".local", "share"))
}

func useForPost(t *testing.T, path, body string, code int) string {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
	if rec.Code != code {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func TestUseForRoutes(t *testing.T) {
	useForHome(t)
	useForPost(t, "/api/usefor", `{"goals":["own","nope"]}`, http.StatusBadRequest)
	if settings.Load().UseForChosen {
		t.Fatal("a bad pick was kept")
	}
	body := useForPost(t, "/api/usefor", `{"goals":["own","route","own"]}`, http.StatusOK)
	if !strings.Contains(body, `"useForHidden":["gateway","usage","masking"]`) {
		t.Fatalf("the answer's hidden pages: %s", body)
	}
	s := settings.Load()
	if !s.UseForChosen || !slices.Equal(s.UseFor, []string{"own", "route"}) || !s.UseForHintOff {
		t.Fatalf("kept %+v", s)
	}
	useForPost(t, "/api/usefor/show", `{"pages":["agents"]}`, http.StatusBadRequest)
	useForPost(t, "/api/usefor/show", `{"pages":["usage","usage"]}`, http.StatusOK)
	if s = settings.Load(); !slices.Equal(s.UseForShown, []string{"usage"}) {
		t.Fatalf("shown %v", s.UseForShown)
	}
	// a save of the Settings page keeps all of it
	useForPost(t, "/api/settings", `{"theme":"dark"}`, http.StatusOK)
	if s = settings.Load(); !s.UseForChosen || len(s.UseFor) != 2 || len(s.UseForShown) != 1 || s.Theme != "dark" {
		t.Fatalf("after a Settings save: %+v", s)
	}
	// a new pick starts the kept pages again
	useForPost(t, "/api/usefor", `{"goals":["all"]}`, http.StatusOK)
	if s = settings.Load(); len(s.UseForShown) != 0 || !slices.Equal(s.UseFor, []string{"all"}) {
		t.Fatalf("after Show everything: %+v", s)
	}
}

func TestUseForHint(t *testing.T) {
	useForHome(t)
	useForPost(t, "/api/usefor/hint", ``, http.StatusOK)
	if s := settings.Load(); !s.UseForHintOff || s.UseForChosen {
		t.Fatalf("after the line put away: %+v", s)
	}
}
