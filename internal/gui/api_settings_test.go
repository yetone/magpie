package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

func TestSettingsSearchProviderOff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := Handler(nil, nil)
	for _, body := range []string{`{"searcher":"off"}`, `{"theme":"dark","searcher":"off"}`} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("saving %s: %d %s", body, rec.Code, rec.Body)
		}
		if got := settings.Load().Searcher; got != "off" {
			t.Fatalf("searcher = %q, want off", got)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"searcher":"missing-provider"}`)))
	if rec.Code != http.StatusBadRequest || settings.Load().Searcher != "off" {
		t.Fatalf("invalid provider changed the choice: %d %s", rec.Code, rec.Body)
	}
}

// The Settings page sends only its own choices. What the settings keep per
// model — every name, level, price and image answer the user gave of a model
// on a page of its own — is set elsewhere, so a save from this page has to
// carry it over. This drives the real handler: POST /api/settings with a body
// naming nothing but the theme.
//
// The tables are the settings' own — settings.PerModelKeys, the walk the
// save itself goes by — each seeded with an entry saying which table it was
// written for, so a table added to the settings later is carried and checked
// here without this test being changed.
func TestSettingsPageSaveCarriesEveryPerModelTable(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))

	seed := settings.Load()
	if seedPerModelTables(t, &seed) == 0 {
		t.Fatal("the settings hold no per-model map: there is nothing here for a save to carry over")
	}
	if err := settings.Save(seed); err != nil {
		t.Fatal(err)
	}
	// what the settings say once written and read back, so what is compared
	// after the request is what really reached the disk, not what was set
	before := perModelTables(t)

	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"theme":"dark"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("saving the theme: %d %s", rec.Code, rec.Body)
	}

	if s := settings.Load(); s.Theme != "dark" {
		t.Fatalf("the theme was saved as %q, not dark", s.Theme)
	}
	now := perModelTables(t)
	for name, was := range before {
		got, ok := now[name]
		if !ok {
			t.Fatalf("%s is not one of the settings' per-model maps any more", name)
		}
		if !reflect.DeepEqual(was.Interface(), got.Interface()) {
			t.Errorf("%s did not survive the Settings page's save:\n\tsaved %v\n\tnow   %v", name, was.Interface(), got.Interface())
		}
	}
}

// CarryPerModel walks the Model* tables only. Which models an agent is shown
// is keyed by the agent, not by "<provider>/<model>", so Visible and
// HiddenModels are not among them and the save has to name them itself — the
// one place this page still lists what it keeps. A table added to that list
// later without a line here is dropped by a save; this says so rather than
// leaving it to be found.
func TestSettingsPageSaveKeepsWhichModelsAnAgentIsShown(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))

	seed := settings.Load()
	seed.Visible = map[string][]string{"claude": {"p/m"}}
	seed.HiddenModels = map[string][]string{"codex": {"p/n", "group/g"}}
	if err := settings.Save(seed); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"theme":"dark"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("saving the theme: %d %s", rec.Code, rec.Body)
	}
	got := settings.Load()
	if !reflect.DeepEqual(got.Visible, map[string][]string{"claude": {"p/m"}}) {
		t.Errorf("Visible after a save of the Settings page: %v; want map[claude:[p/m]]", got.Visible)
	}
	if !reflect.DeepEqual(got.HiddenModels, map[string][]string{"codex": {"p/n", "group/g"}}) {
		t.Errorf("HiddenModels after a save of the Settings page: %v; want map[codex:[p/n group/g]]", got.HiddenModels)
	}
}

// perModelTables are the settings' per-model maps as they stand now, by
// name: the settings' own walk of them (settings.PerModelKeys, which is the
// walk the save goes by too) rather than a list written out here, which a
// table added to the settings later would not be in.
func perModelTables(t *testing.T) map[string]reflect.Value {
	t.Helper()
	s := settings.Load()
	out := map[string]reflect.Value{}
	settings.PerModelKeys(&s, func(name string, m reflect.Value) { out[name] = m })
	return out
}

// seedPerModelTables puts an entry into every per-model map of s, saying
// which table it was written for, so a table that came back empty, or with
// another's entry in it, is told apart. It counts the tables it seeded.
func seedPerModelTables(t *testing.T, s *settings.Settings) int {
	t.Helper()
	var n int
	settings.PerModelKeys(s, func(name string, m reflect.Value) {
		m.Set(reflect.MakeMap(m.Type()))
		m.SetMapIndex(reflect.ValueOf("p/"+name).Convert(m.Type().Key()), perModelValue(m.Type().Elem(), name))
		n++
	})
	return n
}

// perModelValue is a value of a per-model table's own type, saying which
// table it was written for, so a table that came back empty, or with another's
// entry in it, is told apart. A type with nothing said of it is left zero:
// the key alone gives the table away.
func perModelValue(typ reflect.Type, table string) reflect.Value {
	switch typ.Kind() {
	case reflect.String:
		return reflect.ValueOf("said of " + table).Convert(typ)
	case reflect.Bool:
		return reflect.ValueOf(true).Convert(typ)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflect.ValueOf(int64(len(table))).Convert(typ)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return reflect.ValueOf(uint64(len(table))).Convert(typ)
	case reflect.Float32, reflect.Float64:
		return reflect.ValueOf(float64(len(table))).Convert(typ)
	case reflect.Slice:
		out := reflect.MakeSlice(typ, 1, 1)
		out.Index(0).Set(perModelValue(typ.Elem(), table))
		return out
	case reflect.Array:
		out := reflect.New(typ).Elem()
		out.Index(0).Set(perModelValue(typ.Elem(), table))
		return out
	case reflect.Map:
		out := reflect.MakeMap(typ)
		out.SetMapIndex(reflect.ValueOf(table).Convert(typ.Key()), perModelValue(typ.Elem(), table))
		return out
	}
	return reflect.Zero(typ)
}

// How often a refused request is asked again (DD on Discord) is set by the
// Settings page, null for every one left, and kept by a save from a page
// that doesn't send it.
func TestSettingsRefusalRetries(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	handler := Handler(nil, nil)
	for _, x := range []struct {
		body string
		want int // -1 for unset
	}{
		{`{"theme":"dark","refusalRetries":0}`, 0},
		{`{"theme":"light"}`, 0},
		{`{"theme":"light","refusalRetries":2}`, 2},
		{`{"theme":"light","refusalRetries":null}`, -1},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(x.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", x.body, rec.Code, rec.Body)
		}
		got := settings.Load().RefusalRetries
		if x.want < 0 && got != nil || x.want >= 0 && (got == nil || *got != x.want) {
			t.Fatalf("%s: refusalRetries %v", x.body, got)
		}
	}
}

// How long an image is given to be drawn (neighbads on X) is set by the
// Settings page, 0 for the default 5 minutes, kept by a save from a page
// that doesn't send it, and refused past 60 with the saved value kept.
func TestSettingsImageTimeout(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	handler := Handler(nil, nil)
	for _, x := range []struct {
		body string
		code int
		want int
	}{
		{`{"theme":"dark","imageTimeout":30}`, http.StatusOK, 30},
		{`{"theme":"light"}`, http.StatusOK, 30},
		{`{"theme":"light","imageTimeout":61}`, http.StatusBadRequest, 30},
		{`{"theme":"light","imageTimeout":0}`, http.StatusOK, 0},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(x.body)))
		if rec.Code != x.code {
			t.Fatalf("%s: %d %s", x.body, rec.Code, rec.Body)
		}
		if got := settings.Load().ImageTimeout; got != x.want {
			t.Fatalf("%s: imageTimeout %d", x.body, got)
		}
	}
}

// The resolution an image is drawn at (skingstyle48487 on X) is set by
// the Settings page, "" for the model's own, kept by a save that doesn't
// send it (the page's other saves don't), and refused when not a tier.
func TestSettingsImageResolution(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	handler := Handler(nil, nil)
	for _, x := range []struct {
		body string
		code int
		want string
	}{
		{`{"theme":"dark","imageResolution":"4K"}`, http.StatusOK, "4K"},
		{`{"theme":"light"}`, http.StatusOK, "4K"},
		{`{"theme":"light","imageResolution":"8K"}`, http.StatusBadRequest, "4K"},
		{`{"theme":"light","imageResolution":""}`, http.StatusOK, ""},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(x.body)))
		if rec.Code != x.code {
			t.Fatalf("%s: %d %s", x.body, rec.Code, rec.Body)
		}
		if got := settings.Load().ImageResolution; got != x.want {
			t.Fatalf("%s: imageResolution %q", x.body, got)
		}
	}
}

// How long a routing group's classifier is given (#2934) is set by the
// Settings page, 0 for the default 8 seconds, kept by a save from a page
// that doesn't send it, and refused past 60 with the saved value kept.
func TestSettingsClassifyTimeout(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	handler := Handler(nil, nil)
	for _, x := range []struct {
		body string
		code int
		want int
	}{
		{`{"theme":"dark","classifyTimeout":30}`, http.StatusOK, 30},
		{`{"theme":"light"}`, http.StatusOK, 30},
		{`{"theme":"light","classifyTimeout":61}`, http.StatusBadRequest, 30},
		{`{"theme":"light","classifyTimeout":0}`, http.StatusOK, 0},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(x.body)))
		if rec.Code != x.code {
			t.Fatalf("%s: %d %s", x.body, rec.Code, rec.Body)
		}
		if got := settings.Load().ClassifyTimeout; got != x.want {
			t.Fatalf("%s: classifyTimeout %d", x.body, got)
		}
	}
}

func TestSettingsColorblindMode(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)

	getBoot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /boot.js: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if boot := getBoot(); strings.Contains(boot, `"colorblind":true`) {
		t.Fatalf("colorblind off by default, got boot.js: %s", boot)
	}

	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"theme":"dark","colorblind":true}`, true},
		{`{"theme":"dark","colorblind":false}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.body, rec.Code, rec.Body)
		}
		if got := settings.Load().Colorblind; got != tc.want {
			t.Fatalf("%s: Colorblind = %v, want %v", tc.body, got, tc.want)
		}
		if boot := getBoot(); strings.Contains(boot, `"colorblind":true`) != tc.want {
			t.Fatalf("%s: boot.js = %s, want colorblind=%v", tc.body, boot, tc.want)
		}
	}
}

// Masked words in any case is the Privacy page's: a page from before it
// sends no redactWordsAnyCase, and its save leaves the user's choice as it
// was; a page that sends it sets it (ZoeCats on Discord).
func TestSettingsRedactWordsAnyCaseKept(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := Handler(nil, nil)
	for _, c := range []struct {
		body string
		want bool
	}{
		{`{"theme":"dark","redactWords":["Nightjar"],"redactWordsAnyCase":true}`, true},
		{`{"theme":"light","redactWords":["Nightjar"]}`, true},
		{`{"theme":"light","redactWords":["Nightjar"],"redactWordsAnyCase":false}`, false},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(c.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("saving %s: %d %s", c.body, rec.Code, rec.Body)
		}
		if got := settings.Load(); got.RedactWordsAnyCase != c.want || !reflect.DeepEqual(got.RedactWords, []string{"Nightjar"}) {
			t.Fatalf("after %s: any case %v, words %v; want %v", c.body, got.RedactWordsAnyCase, got.RedactWords, c.want)
		}
	}
}

// Whole words only is the Privacy page's too: a page from before it sends
// no redactWordsWhole, and its save leaves the user's choice as it was; a
// page that sends it sets it (acmilan_ on Discord).
func TestSettingsRedactWordsWholeKept(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := Handler(nil, nil)
	for _, c := range []struct {
		body string
		want bool
	}{
		{`{"theme":"dark","redactWords":["ABC"],"redactWordsWhole":true}`, true},
		{`{"theme":"light","redactWords":["ABC"],"redactWordsAnyCase":true}`, true},
		{`{"theme":"light","redactWords":["ABC"],"redactWordsWhole":false}`, false},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(c.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("saving %s: %d %s", c.body, rec.Code, rec.Body)
		}
		if got := settings.Load(); got.RedactWordsWhole != c.want || !reflect.DeepEqual(got.RedactWords, []string{"ABC"}) {
			t.Fatalf("after %s: whole words %v, words %v; want %v", c.body, got.RedactWordsWhole, got.RedactWords, c.want)
		}
	}
}

// Reduce motion (#3813) is saved by the Settings page, handed to the page
// in boot.js so it is still from the first paint, and kept by a save from
// a page from before it, which doesn't send it.
func TestSettingsReduceMotion(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)

	getBoot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /boot.js: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if boot := getBoot(); strings.Contains(boot, `"reduceMotion"`) {
		t.Fatalf("reduceMotion off by default, got boot.js: %s", boot)
	}
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"theme":"dark","reduceMotion":true}`, true},
		{`{"theme":"light"}`, true},
		{`{"theme":"dark","reduceMotion":false}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.body, rec.Code, rec.Body)
		}
		if got := settings.Load().ReduceMotion; got != tc.want {
			t.Fatalf("%s: ReduceMotion = %v, want %v", tc.body, got, tc.want)
		}
		if boot := getBoot(); strings.Contains(boot, `"reduceMotion":true`) != tc.want {
			t.Fatalf("%s: boot.js = %s, want reduceMotion=%v", tc.body, boot, tc.want)
		}
	}
}

// The loading bird's switch (Yayoi_no_yume on X) is on unless turned off:
// boot.js says noBird only when it is, a save that leaves it out keeps it,
// and false brings the bird back.
func TestSettingsNoBird(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)

	getBoot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /boot.js: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if boot := getBoot(); strings.Contains(boot, `"noBird"`) {
		t.Fatalf("the bird is on by default, got boot.js: %s", boot)
	}
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"theme":"dark","noBird":true}`, true},
		{`{"theme":"light"}`, true},
		{`{"theme":"dark","noBird":false}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.body, rec.Code, rec.Body)
		}
		if got := settings.Load().NoBird; got != tc.want {
			t.Fatalf("%s: NoBird = %v, want %v", tc.body, got, tc.want)
		}
		if boot := getBoot(); strings.Contains(boot, `"noBird":true`) != tc.want {
			t.Fatalf("%s: boot.js = %s, want noBird=%v", tc.body, boot, tc.want)
		}
	}
}

// Routing savings off (chen, 12-04): saved through Settings or a small
// card's × (/api/settings/savings), told to the routing plugin's saved.js
// in boot.js so nothing of it is drawn or read, and kept by a save that
// doesn't say it.
func TestSettingsNoSavings(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)

	getBoot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /boot.js: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if boot := getBoot(); strings.Contains(boot, `"noSavings"`) {
		t.Fatalf("shown by default, got boot.js: %s", boot)
	}
	for _, tc := range []struct {
		path, body string
		want       bool
	}{
		{"/api/settings/savings", `{"on":false}`, true},
		{"/api/settings", `{"theme":"light"}`, true},
		{"/api/settings/savings", `{"on":true}`, false},
		{"/api/settings", `{"theme":"dark","noSavings":true}`, true},
		{"/api/settings", `{"theme":"dark","noSavings":false}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
		if settings.Load().NoSavingsCard {
			t.Fatalf("%s %s: the small cards turned off too", tc.path, tc.body)
		}
		if got := settings.Load().NoSavings; got != tc.want {
			t.Fatalf("%s %s: NoSavings = %v, want %v", tc.path, tc.body, got, tc.want)
		}
		if strings.Contains(rec.Body.String(), `"noSavings":true`) != tc.want {
			t.Fatalf("%s %s: answered %s, want noSavings=%v", tc.path, tc.body, rec.Body, tc.want)
		}
		if boot := getBoot(); strings.Contains(boot, `"noSavings":true`) != tc.want {
			t.Fatalf("%s %s: boot.js = %s, want noSavings=%v", tc.path, tc.body, boot, tc.want)
		}
	}
}

// A small card's × (chen, 12-05) hides the small cards alone
// (NoSavingsCard), not Routing savings: the Routing groups page's panel
// is kept. A save that doesn't say noSavings keeps the card's choice,
// Routing savings turned Off keeps it, and On, from Settings or the
// savings route, clears it. A settings.json from before, whose × set
// noSavings, keeps both away.
func TestSettingsNoSavingsCard(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)
	post := func(path, body string, code int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != code {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	boot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	post("/api/settings/savings", `{}`, http.StatusBadRequest)
	for _, tc := range []struct {
		path, body    string
		noSav, noCard bool
	}{
		{"/api/settings/savings", `{"card":false}`, false, true},
		{"/api/settings", `{"theme":"light"}`, false, true},
		{"/api/settings", `{"theme":"dark","noSavings":true}`, true, true},
		{"/api/settings", `{"theme":"dark","noSavings":false}`, false, false},
		{"/api/settings/savings", `{"card":false}`, false, true},
		{"/api/settings/savings", `{"on":false}`, true, true},
		{"/api/settings/savings", `{"on":true}`, false, false},
		{"/api/settings/savings", `{"card":false}`, false, true},
		{"/api/settings/savings", `{"card":true}`, false, false},
	} {
		body := post(tc.path, tc.body, http.StatusOK)
		s := settings.Load()
		if s.NoSavings != tc.noSav || s.NoSavingsCard != tc.noCard {
			t.Fatalf("%s %s: NoSavings %v NoSavingsCard %v, want %v %v", tc.path, tc.body, s.NoSavings, s.NoSavingsCard, tc.noSav, tc.noCard)
		}
		if strings.Contains(body, `"noSavingsCard":true`) != tc.noCard {
			t.Fatalf("%s %s: answered %s, want noSavingsCard=%v", tc.path, tc.body, body, tc.noCard)
		}
		if b := boot(); strings.Contains(b, `"noSavingsCard":true`) != tc.noCard || strings.Contains(b, `"noSavings":true`) != tc.noSav {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
	// what the × of a magpie before it saved: noSavings alone, read as
	// both away
	if err := settings.Save(settings.Settings{NoSavings: true}); err != nil {
		t.Fatal(err)
	}
	if b := boot(); !strings.Contains(b, `"noSavings":true`) || strings.Contains(b, `"noSavingsCard"`) {
		t.Fatalf("an older × kept Routing savings off: boot.js = %s", b)
	}
}

// The Routing groups page's panel's Hide (chen, 12-06) hides that panel
// alone (NoSavingsPanel): Routing savings and the small cards are kept,
// and the card's × leaves the panel be. A save that doesn't say noSavings
// keeps the panel's choice, Routing savings turned Off keeps it, and On,
// from Settings or the savings route, clears it with the card's.
func TestSettingsNoSavingsPanel(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)
	post := func(path, body string, code int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != code {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	boot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	if b := boot(); strings.Contains(b, "noSavingsPanel") {
		t.Fatalf("shown by default, but boot.js = %s", b)
	}
	for _, tc := range []struct {
		path, body             string
		noSav, noCard, noPanel bool
	}{
		{"/api/settings/savings", `{"panel":false}`, false, false, true},
		{"/api/settings", `{"theme":"light"}`, false, false, true},
		{"/api/settings/savings", `{"card":false}`, false, true, true},
		{"/api/settings/savings", `{"card":true}`, false, false, true},
		{"/api/settings", `{"theme":"dark","noSavings":true}`, true, false, true},
		{"/api/settings", `{"theme":"dark","noSavings":false}`, false, false, false},
		{"/api/settings/savings", `{"panel":false}`, false, false, true},
		{"/api/settings/savings", `{"on":false}`, true, false, true},
		{"/api/settings/savings", `{"on":true}`, false, false, false},
		{"/api/settings/savings", `{"panel":false,"card":false}`, false, true, true},
		{"/api/settings/savings", `{"panel":true}`, false, true, false},
	} {
		body := post(tc.path, tc.body, http.StatusOK)
		s := settings.Load()
		if s.NoSavings != tc.noSav || s.NoSavingsCard != tc.noCard || s.NoSavingsPanel != tc.noPanel {
			t.Fatalf("%s %s: NoSavings %v NoSavingsCard %v NoSavingsPanel %v, want %v %v %v", tc.path, tc.body,
				s.NoSavings, s.NoSavingsCard, s.NoSavingsPanel, tc.noSav, tc.noCard, tc.noPanel)
		}
		if strings.Contains(body, `"noSavingsPanel":true`) != tc.noPanel {
			t.Fatalf("%s %s: answered %s, want noSavingsPanel=%v", tc.path, tc.body, body, tc.noPanel)
		}
		if b := boot(); strings.Contains(b, `"noSavingsPanel":true`) != tc.noPanel || strings.Contains(b, `"noSavings":true`) != tc.noSav {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
}

// A group's saving line's Hide this line (chen, 12-07) hides the line
// under each group's Tokens row alone (NoGroupSavings): Routing savings,
// the small cards and the page's panel are kept. A save of the Settings
// page keeps it, even one that sends it; the savings route's {"groups"}
// changes it, and Routing savings turned On, by either route, clears it
// with the panel and the cards: On shows everything Off hid (OnurBennm
// on X, who turned it Off and On and the lines stayed away).
func TestSettingsNoGroupSavings(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)
	boot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	if b := boot(); strings.Contains(b, "noGroupSavings") {
		t.Fatalf("shown by default, but boot.js = %s", b)
	}
	for _, tc := range []struct {
		path, body               string
		noSav, noPanel, noGroups bool
	}{
		{"/api/settings/savings", `{"groups":false}`, false, false, true},
		{"/api/settings", `{"theme":"light"}`, false, false, true},
		{"/api/settings", `{"theme":"light","noGroupSavings":false}`, false, false, true},
		{"/api/settings/savings", `{"panel":false}`, false, true, true},
		{"/api/settings/savings", `{"on":false}`, true, true, true},
		{"/api/settings/savings", `{"on":true}`, false, false, false},
		{"/api/settings/savings", `{"groups":false}`, false, false, true},
		{"/api/settings", `{"theme":"dark","noSavings":true}`, true, false, true},
		{"/api/settings", `{"theme":"dark","noSavings":false}`, false, false, false},
		{"/api/settings/savings", `{"groups":false}`, false, false, true},
		{"/api/settings/savings", `{"groups":true}`, false, false, false},
		{"/api/settings", `{"theme":"dark","noGroupSavings":true}`, false, false, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
		s := settings.Load()
		if s.NoSavings != tc.noSav || s.NoSavingsPanel != tc.noPanel || s.NoGroupSavings != tc.noGroups {
			t.Fatalf("%s %s: NoSavings %v NoSavingsPanel %v NoGroupSavings %v, want %v %v %v", tc.path, tc.body,
				s.NoSavings, s.NoSavingsPanel, s.NoGroupSavings, tc.noSav, tc.noPanel, tc.noGroups)
		}
		if strings.Contains(rec.Body.String(), `"noGroupSavings":true`) != tc.noGroups {
			t.Fatalf("%s %s: answered %s, want noGroupSavings=%v", tc.path, tc.body, rec.Body, tc.noGroups)
		}
		if b := boot(); strings.Contains(b, `"noGroupSavings":true`) != tc.noGroups {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
}

// A group's Tokens row's Hide this line (chen on Discord, 12-09) hides
// every group's Tokens row (NoGroupTokens), in settings.json so another
// window and a restart keep it, and Settings › General › Advanced brings
// it back. A save of the Settings page keeps it, even one that sends it,
// and so does Routing savings turned On, which is about the savings alone.
func TestSettingsNoGroupTokens(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)
	boot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	if b := boot(); strings.Contains(b, "noGroupTokens") {
		t.Fatalf("shown by default, but boot.js = %s", b)
	}
	for _, tc := range []struct {
		path, body string
		off        bool
	}{
		{"/api/settings/group-tokens", `{"on":false}`, true},
		{"/api/settings", `{"theme":"light"}`, true},
		{"/api/settings", `{"theme":"light","noGroupTokens":false}`, true},
		{"/api/settings/savings", `{"on":true}`, true},
		{"/api/settings/group-tokens", `{"on":true}`, false},
		{"/api/settings", `{"theme":"dark","noGroupTokens":true}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
		if s := settings.Load(); s.NoGroupTokens != tc.off {
			t.Fatalf("%s %s: NoGroupTokens %v, want %v", tc.path, tc.body, s.NoGroupTokens, tc.off)
		}
		if strings.Contains(rec.Body.String(), `"noGroupTokens":true`) != tc.off {
			t.Fatalf("%s %s: answered %s, want noGroupTokens=%v", tc.path, tc.body, rec.Body, tc.off)
		}
		if b := boot(); strings.Contains(b, `"noGroupTokens":true`) != tc.off {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
	// a body without "on" changes nothing
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/group-tokens", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("{}: %d %s", rec.Code, rec.Body)
	}
}

// Settings › General › Advanced › Names open their settings (chen on
// Discord, 12-15) is NoNameLinks in settings.json, so it outlives an
// upgrade and is the same in the window and a browser's magpie web. It is
// on (names open) by default; only its own route sets it, and a save of
// the Settings page keeps it, even one that sends it.
func TestSettingsNoNameLinks(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)
	boot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	if b := boot(); strings.Contains(b, "noNameLinks") {
		t.Fatalf("on by default, but boot.js = %s", b)
	}
	for _, tc := range []struct {
		path, body string
		off        bool
	}{
		{"/api/settings/name-links", `{"on":false}`, true},
		{"/api/settings", `{"theme":"light"}`, true},
		{"/api/settings", `{"theme":"light","noNameLinks":false}`, true},
		{"/api/settings/name-links", `{"on":true}`, false},
		{"/api/settings", `{"theme":"dark","noNameLinks":true}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
		if s := settings.Load(); s.NoNameLinks != tc.off {
			t.Fatalf("%s %s: NoNameLinks %v, want %v", tc.path, tc.body, s.NoNameLinks, tc.off)
		}
		raw, err := os.ReadFile(settings.Path())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"noNameLinks": true`) != tc.off {
			t.Fatalf("%s %s: settings.json = %s, want noNameLinks=%v on disk", tc.path, tc.body, raw, tc.off)
		}
		if strings.Contains(rec.Body.String(), `"noNameLinks":true`) != tc.off {
			t.Fatalf("%s %s: answered %s, want noNameLinks=%v", tc.path, tc.body, rec.Body, tc.off)
		}
		if b := boot(); strings.Contains(b, `"noNameLinks":true`) != tc.off {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
	// a body without "on" changes nothing
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/name-links", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("{}: %d %s", rec.Code, rec.Body)
	}
}

// Settings › General › Advanced's Add button under the provider list
// (chen on Discord, 12-16) brings back Add provider at the foot of
// Providers' list (ProvidersFootAdd), in settings.json so another window,
// a restart and an upgrade keep it, and on boot.js for the first paint.
// Off by default; a save of the Settings page keeps it, even one that
// sends it.
func TestSettingsProvidersFootAdd(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)
	boot := func() string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	if b := boot(); strings.Contains(b, "providersFootAdd") {
		t.Fatalf("off by default, but boot.js = %s", b)
	}
	for _, tc := range []struct {
		path, body string
		on         bool
	}{
		{"/api/settings/providers-foot-add", `{"on":true}`, true},
		{"/api/settings", `{"theme":"light"}`, true},
		{"/api/settings", `{"theme":"light","providersFootAdd":false}`, true},
		{"/api/settings/providers-foot-add", `{"on":false}`, false},
		{"/api/settings", `{"theme":"dark","providersFootAdd":true}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
		if s := settings.Load(); s.ProvidersFootAdd != tc.on {
			t.Fatalf("%s %s: ProvidersFootAdd %v, want %v", tc.path, tc.body, s.ProvidersFootAdd, tc.on)
		}
		if strings.Contains(rec.Body.String(), `"providersFootAdd":true`) != tc.on {
			t.Fatalf("%s %s: answered %s, want providersFootAdd=%v", tc.path, tc.body, rec.Body, tc.on)
		}
		if b := boot(); strings.Contains(b, `"providersFootAdd":true`) != tc.on {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
	// a body without "on" changes nothing
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/providers-foot-add", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("{}: %d %s", rec.Code, rec.Body)
	}
}

// "Models that search by themselves" (Settings › Models › Web search) is
// set on its own: the endpoint sets it, and a save of the whole page, which
// doesn't name it, keeps it.
func TestSettingsSearchAllSetOnItsOwn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := Handler(nil, nil)
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
	}
	post("/api/settings/search-all", `{"on":true}`)
	if !settings.Load().SearchAll {
		t.Fatal("search-all didn't set it")
	}
	post("/api/settings", `{"theme":"dark"}`)
	if !settings.Load().SearchAll {
		t.Fatal("a save of the page dropped searchAll")
	}
	post("/api/settings/search-all", `{"on":false}`)
	if settings.Load().SearchAll {
		t.Fatal("search-all didn't turn it off")
	}
}

// Fetch pages in search turns (Settings › Models › Web search, #9030) is
// set on its own: the endpoint sets it, and a save of the rest of the page
// keeps it.
func TestSettingsSearchFetchSetOnItsOwn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := Handler(nil, nil)
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
	}
	if settings.Load().SearchFetch {
		t.Fatal("searchFetch should be off by default")
	}
	post("/api/settings/search-fetch", `{"on":true}`)
	if !settings.Load().SearchFetch {
		t.Fatal("search-fetch didn't set it")
	}
	post("/api/settings", `{"theme":"dark"}`)
	if !settings.Load().SearchFetch {
		t.Fatal("a save of the page dropped searchFetch")
	}
	post("/api/settings/search-fetch", `{"on":false}`)
	if settings.Load().SearchFetch {
		t.Fatal("search-fetch didn't turn it off")
	}
}

// How many results a search is answered with (Settings › Models › Web
// search, #5545) is set on its own: the endpoint sets it and says it
// back, a save of the whole page keeps it, and one out of 1 to 20 is
// refused with nothing written.
func TestSettingsSearchCountSetOnItsOwn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := Handler(nil, nil)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec
	}
	rec := post("/api/settings/search-count", `{"n":12}`)
	if rec.Code != http.StatusOK || settings.Load().SearchCount != 12 {
		t.Fatalf("search-count didn't set it: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"searchCount":12`) {
		t.Errorf("the state sent back doesn't say it: %s", rec.Body)
	}
	if rec := post("/api/settings", `{"theme":"dark"}`); rec.Code != http.StatusOK || settings.Load().SearchCount != 12 {
		t.Fatalf("a save of the page dropped searchCount: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{`{"n":21}`, `{"n":-1}`} {
		if rec := post("/api/settings/search-count", bad); rec.Code == http.StatusOK || settings.Load().SearchCount != 12 {
			t.Errorf("%s: %d, count now %d", bad, rec.Code, settings.Load().SearchCount)
		}
	}
	if rec := post("/api/settings/search-count", `{"n":0}`); rec.Code != http.StatusOK || settings.Load().SearchCount != 0 {
		t.Fatalf("0 didn't put the default back: %d %s", rec.Code, rec.Body)
	}
}
