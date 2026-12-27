package gui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The tray's panel starts without the scripts and stylesheets only the
// window's pages need: they came to a tenth of its process's memory. Its
// page keeps each in its place, by the address of its content, for
// panelparts.js to read once wanted, and is otherwise the window's.
func TestPanelPageLeavesTheWindowsPartsForLater(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webPageHandler(t, webHost{}, nil)
	get := func(path, lang, had string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Accept-Language", lang)
		if had != "" {
			req.Header.Set("If-None-Match", had)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}
	late := regexp.MustCompile(`<script type="late" src="([^"?]+)\?v=[0-9a-f]{12}"></script>\n`)
	off := regexp.MustCompile(`<link rel="late" href="([^"?]+)\?v=[0-9a-f]{12}">\n`)
	own := regexp.MustCompile(`<script src="panelparts\.js\?v=[0-9a-f]{12}"></script>\n`)
	names := func(re *regexp.Regexp, page string) (out []string) {
		for _, m := range re.FindAllStringSubmatch(page, -1) {
			out = append(out, m[1])
		}
		return out
	}
	for _, lang := range []string{"en", "zh-CN", "ja"} {
		window, panel := get("/", lang, ""), get("/?mode=panel&theme=dark", lang, "")
		if window.Code != http.StatusOK || panel.Code != http.StatusOK {
			t.Fatalf("%s: the window's page answered %d, the panel's %d", lang, window.Code, panel.Code)
		}
		whole, page := window.Body.String(), panel.Body.String()
		if late.MatchString(whole) || off.MatchString(whole) || own.MatchString(whole) {
			t.Errorf("%s: the window's page leaves parts for later", lang)
		}
		if got := names(late, page); !slices.Equal(got, windowScripts) {
			t.Errorf("%s: the panel's late scripts are %q, want %q", lang, got, windowScripts)
		}
		if got := names(off, page); !slices.Equal(got, windowStyles) {
			t.Errorf("%s: the panel's late stylesheets are %q, want %q", lang, got, windowStyles)
		}
		// after app.js, whose show it takes over, and before start.js
		at := own.FindStringIndex(page)
		if at == nil || !regexp.MustCompile(`<script src="app\.js\?v=[0-9a-f]{12}"></script>\n$`).MatchString(page[:at[0]]) {
			t.Errorf("%s: panelparts.js doesn't follow app.js", lang)
		}
		// all else is the window's page to the byte
		back := own.ReplaceAllString(page, "")
		back = strings.ReplaceAll(back, `<script type="late" src=`, `<script src=`)
		back = strings.ReplaceAll(back, `<link rel="late" href=`, `<link rel="stylesheet" href=`)
		if back != whole {
			t.Errorf("%s: the panel's page differs from the window's by more than its late parts", lang)
		}
		tag, had := panel.Header().Get("ETag"), window.Header().Get("ETag")
		if tag == "" || tag == had {
			t.Errorf("%s: the panel's page has the ETag %q, the window's %q", lang, tag, had)
		}
		if again := get("/?mode=panel&theme=dark", lang, tag); again.Code != http.StatusNotModified {
			t.Errorf("%s: the panel's page asked for again answered %d", lang, again.Code)
		}
		if other := get("/?mode=panel&theme=dark", lang, had); other.Code != http.StatusOK {
			t.Errorf("%s: the panel took the window's page for its own: %d", lang, other.Code)
		}
	}
}

// A name of a script the panel leaves for later is not used as it stands by
// one it keeps: the panel's page would have no such name, and nothing but
// the click that needs it would tell. The pages' own tests read index.html
// whole, so they don't see it.
func TestPanelPageKeepsWhatItUses(t *testing.T) {
	// where one is used all the same, and why it is there by then
	fine := map[string]string{
		"libHidden agentsmanager.js":            "asks typeof first",
		"maskMatches masktry.js":                "Masking's page imports it",
		"maskOneOpen plugins/redact/client.js":  "the page, which show waits for",
		"maskPageLoad plugins/redact/client.js": "the page, which show waits for",
		"maskPageOpen plugins/redact/client.js": "the page, which show waits for",
		"purposeOptions plugins/usage/page.js":  "Requests, in the window's Usage page",
		"routingOpenGroup finder.js":            "a group found, which that script gave",
		"savedShare plugins/routing/saved.js":   "the Routing page's card",
	}
	top := regexp.MustCompile(`(?m)^(?:async )?(?:function|const|let|class) (\w+)`)
	onWindow := regexp.MustCompile(`(?m)^\s*window\.(\w+) = `)
	comment := regexp.MustCompile(`(?m)(^|\s)//.*$`)
	late, kept, has := map[string]string{}, map[string]string{}, map[string]bool{}
	assets := os.DirFS("assets")
	if err := fs.WalkDir(assets, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".js") || strings.Contains(name, "i18n") {
			return err
		}
		b, err := fs.ReadFile(assets, name)
		if err != nil {
			return err
		}
		s := comment.ReplaceAllString(string(b), "$1")
		if slices.Contains(windowScripts, name) {
			for _, re := range []*regexp.Regexp{top, onWindow} {
				for _, m := range re.FindAllStringSubmatch(s, -1) {
					late[m[1]] = name
				}
			}
			return nil
		}
		kept[name] = s
		for _, m := range top.FindAllStringSubmatch(s, -1) {
			has[m[1]] = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(late) < 50 || len(kept) < 50 {
		t.Fatalf("%d names of %d scripts looked for: the test reads nothing", len(late), len(kept))
	}
	seen := map[string]bool{}
	for name, from := range late {
		if has[name] {
			continue
		}
		use := regexp.MustCompile(`(?:^|[^\w.$'"\x60-]|\.\.\.)` + name + `\(`)
		own := regexp.MustCompile(`(?:function|const|let) ` + name + `\b`)
		for file, s := range kept {
			if !strings.Contains(s, name) || !use.MatchString(s) || own.MatchString(s) {
				continue
			}
			seen[name+" "+file] = true
			if fine[name+" "+file] == "" {
				t.Errorf("%s uses %s of %s, which the panel's page starts without: move it to a script the panel keeps", file, name, from)
			}
		}
	}
	for k := range fine {
		if !seen[k] {
			t.Errorf("%s is not used there any more: take it off the list", k)
		}
	}
}
