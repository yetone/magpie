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
// panelparts.js to read once wanted. The window's own page does so with the
// scripts of the Library's and Routing's pages, for windowparts.js. Either
// is otherwise index.html, to the byte.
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
	own := func(name string) *regexp.Regexp {
		return regexp.MustCompile(`<script src="lateparts\.js\?v=[0-9a-f]{12}"></script>\n<script src="` + name + `\.js\?v=[0-9a-f]{12}"></script>\n`)
	}
	panels, windows := own("panelparts"), own("windowparts")
	follows := func(re *regexp.Regexp, page, tag string) bool {
		at := re.FindStringIndex(page)
		return at != nil && regexp.MustCompile(tag+`\?v=[0-9a-f]{12}"></script>\n$`).MatchString(page[:at[0]])
	}
	every := regexp.MustCompile(`(?m)^\s*<(?:script src|link rel="stylesheet" href)="([^"?]+)`)
	index, err := fs.ReadFile(assets, "assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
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
		for _, p := range []struct {
			name, page      string
			own, other      *regexp.Regexp
			scripts, styles []string
		}{
			{"window", whole, windows, panels, pageScripts, pageStyles},
			{"panel", page, panels, windows, windowScripts, windowStyles},
		} {
			if got := names(late, p.page); !slices.Equal(got, p.scripts) {
				t.Errorf("%s: the %s's late scripts are %q, want %q", lang, p.name, got, p.scripts)
			}
			if got := names(off, p.page); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(p.styles))) {
				t.Errorf("%s: the %s's late stylesheets are %q, want %q", lang, p.name, got, p.styles)
			}
			if p.other.MatchString(p.page) || strings.Count(p.page, `src="lateparts.js`) != 1 {
				t.Errorf("%s: the %s's page has the other's parts", lang, p.name)
			}
		}
		// after app.js, whose show it takes over, and before start.js
		if !follows(panels, page, `<script src="app\.js`) {
			t.Errorf("%s: panelparts.js doesn't follow app.js", lang)
		}
		// after the scripts it may have run where they stood, before app.js
		if !follows(windows, whole, `<script type="late" src="plugins/routing/client\.js`) || windows.FindStringIndex(whole)[0] > strings.Index(whole, `<script src="app.js`) {
			t.Errorf("%s: windowparts.js doesn't stand between its scripts and app.js", lang)
		}
		// all else is the page to the byte
		back := func(page string) string {
			page = windows.ReplaceAllString(panels.ReplaceAllString(page, ""), "")
			page = strings.ReplaceAll(page, `<script type="late" src=`, `<script src=`)
			return strings.ReplaceAll(page, `<link rel="late" href=`, `<link rel="stylesheet" href=`)
		}
		if back(page) != back(whole) {
			t.Errorf("%s: the panel's page differs from the window's by more than their late parts", lang)
		}
		if got, want := names(every, back(whole)), names(every, string(index)); len(want) < 50 || !slices.Equal(got, want) {
			t.Errorf("%s: the page has %d scripts and stylesheets, index.html %d", lang, len(got), len(want))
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

// A name of a script a page leaves for later is not used as it stands by
// one it keeps: the page would have no such name, and nothing but the click
// that needs it would tell. The pages' own tests read index.html whole, so
// they don't see it.
func TestPanelPageKeepsWhatItUses(t *testing.T) {
	// where one is used all the same, and why it is there by then
	keepsWhatItUses(t, "panel", windowScripts, map[string]string{
		"maskMatches masktry.js":                "Masking's page imports it",
		"maskOneOpen plugins/redact/client.js":  "the page, which show waits for",
		"maskPageLoad plugins/redact/client.js": "the page, which show waits for",
		"maskPageOpen plugins/redact/client.js": "the page, which show waits for",
		"routingOpenGroup finder.js":            "a group found, which that script gave",
		"savedShare plugins/routing/saved.js":   "the Routing page's card",
	})
}

func TestWindowPageKeepsWhatItUses(t *testing.T) {
	keepsWhatItUses(t, "window", pageScripts, map[string]string{
		"editorBack app.js":                         "the way back to a Routing page, which was open then",
		"liveRoute plugins/routing/names.js":        "a route that page has at hand, else the day's file is read",
		"panelRoutingShown app.js":                  "the tray panel's tab",
		"routingFind finder.js":                     "what the search has read first (routingRead)",
		"routingGroupsHome app.js":                  "a switch turned with that page open; it looks by itself as it is made",
		"routingNameLinks plugins/routing/saved.js": "names that page has drawn",
	})
}

// app.js keeps the buttons that hide the accounts alike from its start on,
// so the Routing page's is there before the page is: the page's own to the
// byte, whose place it takes.
func TestWindowPageHasRoutingsAccountsButton(t *testing.T) {
	button := regexp.MustCompile(`<button [^>]*\bid="rtMask"[^\n]*?</button>`)
	var got [2]string
	for i, name := range []string{"plugins/routing/client.js", "windowparts.js"} {
		b, err := fs.ReadFile(assets, "assets/"+name)
		if err != nil {
			t.Fatal(err)
		}
		all := button.FindAll(b, -1)
		if len(all) != 1 {
			t.Fatalf("%s has %d buttons rtMask, want one", name, len(all))
		}
		got[i] = string(all[0])
	}
	if got[0] != got[1] {
		t.Errorf("the Routing page's button is\n%s\nand the one that stands for it\n%s", got[0], got[1])
	}
}

func keepsWhatItUses(t *testing.T, page string, scripts []string, fine map[string]string) {
	top := regexp.MustCompile(`(?m)^(?:async )?(?:function|const|let|class) (\w+)`)
	onWindow := regexp.MustCompile(`(?m)^\s*window\.(\w+) = `)
	comment := regexp.MustCompile(`(?m)(^|\s)//.*$`)
	late, kept, has := map[string]string{}, map[string]string{}, map[string]bool{}
	assets := os.DirFS("assets")
	// what windowparts.js answers for until the script is here
	if page == "window" {
		b, err := fs.ReadFile(assets, "windowparts.js")
		if err != nil {
			t.Fatal(err)
		}
		stand := regexp.MustCompile(`for \(const name of \[([^\]]+)\]\)`).FindSubmatch(b)
		if stand == nil {
			t.Fatal("windowparts.js names nothing it stands in for")
		}
		for _, m := range regexp.MustCompile(`"(\w+)"`).FindAllSubmatch(stand[1], -1) {
			has[string(m[1])] = true
		}
	}
	if err := fs.WalkDir(assets, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".js") || strings.Contains(name, "i18n") {
			return err
		}
		b, err := fs.ReadFile(assets, name)
		if err != nil {
			return err
		}
		s := comment.ReplaceAllString(string(b), "$1")
		if slices.Contains(scripts, name) {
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
	if len(late) < 5 || len(kept) < 50 {
		t.Fatalf("%d names of %d scripts looked for: the test reads nothing", len(late), len(kept))
	}
	seen := map[string]bool{}
	for name, from := range late {
		if has[name] {
			continue
		}
		use := regexp.MustCompile(`(?:^|[^\w.$'"\x60-]|\.\.\.)` + name + `\(`)
		own := regexp.MustCompile(`(?:function|const|let) ` + name + `\b`)
		if page == "window" {
			// window.x?.() goes by without a word where x isn't there
			use = regexp.MustCompile(use.String() + `|\bwindow\.` + name + `\b(?: ?[^\w =]| ==)`)
		}
		for file, s := range kept {
			if !strings.Contains(s, name) || !use.MatchString(s) || own.MatchString(s) || page == "window" && file == "windowparts.js" {
				continue
			}
			seen[name+" "+file] = true
			if fine[name+" "+file] == "" {
				t.Errorf("%s uses %s of %s, which the %s's page starts without: move it to a script it keeps", file, name, from, page)
			}
		}
	}
	for k := range fine {
		if !seen[k] {
			t.Errorf("%s is not used there any more: take it off the list", k)
		}
	}
}
