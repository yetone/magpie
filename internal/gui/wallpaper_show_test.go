package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// mirror960896 on X: with a background image set, the cards over the
// middle of the page hid it whole. The cards now let it through, and the
// Background image row sets how much shows: saved on the picture's route,
// kept by a Settings save, refused out of its range, and drawn by boot.js.
// Increase contrast keeps the cards whole and the veil at magpie's own.
func TestWallpaperShow(t *testing.T) {
	srv := appearanceHome(t)
	body, _ := json.Marshal(map[string][]byte{"data": tinyPNG(t)})
	if rec := lookServe(srv, "POST", "/api/appearance/wallpaper", string(body)); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	stamp := settings.Load().Wallpaper
	css := func() string {
		var r struct{ CSS string }
		json.Unmarshal(lookServe(srv, "GET", "/api/appearance/css", "").Body.Bytes(), &r)
		return r.CSS
	}
	// magpie's own: the veil it always had, and see-through cards
	got := css()
	for _, want := range []string{
		"--wall-veil:color-mix(in srgb,var(--bg) 84%,transparent)",
		":is(.view,.sidebar .sv-side){--card:color-mix(in srgb,var(--wall-card) 40%,transparent);--card-2:color-mix(in srgb,var(--wall-card-2) 40%,transparent);--qt-sub-bg:linear-gradient(var(--card),var(--card)),var(--ground);--lit-bg:color-mix(in srgb,var(--green) 24%,transparent)}",
		"@supports (color:color-mix(",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("magpie's own look has no %q:\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, wallSupports) {
		t.Fatalf("the picture's rules are drawn where color-mix isn't known:\n%s", got)
	}
	if rec := lookServe(srv, "POST", "/api/appearance/wallpaper", `{"show":28}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var answered struct {
		WallpaperShow int   `json:"wallpaperShow"`
		Wallpaper     int64 `json:"wallpaper"`
	}
	if rec := lookServe(srv, "GET", "/api/settings", ""); json.Unmarshal(rec.Body.Bytes(), &answered) != nil || answered.WallpaperShow != 28 {
		t.Fatalf("settings say %d: %s", answered.WallpaperShow, rec.Body)
	}
	if s := settings.Load(); s.WallpaperShow != 28 || s.Wallpaper != stamp {
		t.Fatalf("saved %d, stamp %d (was %d)", s.WallpaperShow, s.Wallpaper, stamp)
	}
	if got := css(); !strings.Contains(got, "--wall-veil:color-mix(in srgb,var(--bg) 72%,transparent)") {
		t.Fatalf("28%% shown, drawn as:\n%s", got)
	}
	if boot := lookServe(srv, "GET", "/boot.js", "").Body.String(); !strings.Contains(boot, "var(--bg) 72%") {
		t.Fatalf("boot.js draws another veil: %s", boot)
	}
	// a Settings save, which never sends it, keeps it
	if rec := lookServe(srv, "POST", "/api/settings", `{"theme":"dark","lang":"en","wallpaperShow":32}`); rec.Code != http.StatusOK || settings.Load().WallpaperShow != 28 {
		t.Fatalf("Settings' save changed it: %d %d", rec.Code, settings.Load().WallpaperShow)
	}
	for _, bad := range []string{`{"show":7}`, `{"show":101}`, `{"show":-16}`, `{"show":"x"}`} {
		if rec := lookServe(srv, "POST", "/api/appearance/wallpaper", bad); rec.Code == http.StatusOK || settings.Load().WallpaperShow != 28 {
			t.Fatalf("%s was taken: %d", bad, rec.Code)
		}
	}
	// magpie's own is kept as unset, so it follows magpie's
	if rec := lookServe(srv, "POST", "/api/appearance/wallpaper", `{"show":16}`); rec.Code != http.StatusOK || settings.Load().WallpaperShow != 0 {
		t.Fatalf("16: %d %d", rec.Code, settings.Load().WallpaperShow)
	}
	if rec := lookServe(srv, "POST", "/api/appearance/wallpaper", `{"show":100}`); rec.Code != http.StatusOK || settings.Load().WallpaperShow != 100 {
		t.Fatalf("100: %d %d", rec.Code, settings.Load().WallpaperShow)
	}
	// Increase contrast: whole cards and magpie's own veil, on or as the
	// system asks; turned off, what the reader set
	const whole = ":is(.view,.sidebar .sv-side){--card:var(--wall-card);--card-2:var(--wall-card-2);--lit-bg:var(--green-soft)}"
	const own = "--wall-veil:color-mix(in srgb,var(--bg) 84%,transparent)"
	for _, c := range []struct{ contrast, media string }{{"more", ""}, {"", "@media (prefers-contrast: more){"}, {"normal", "-"}} {
		s := settings.Load()
		s.Contrast = c.contrast
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		got := css()
		if !strings.Contains(got, "var(--bg) 0%") {
			t.Fatalf("contrast %q: 100%% isn't drawn:\n%s", c.contrast, got)
		}
		if c.media == "-" {
			if strings.Contains(got, whole) || strings.Contains(got, own) {
				t.Fatalf("contrast off still draws whole cards:\n%s", got)
			}
			continue
		}
		i := strings.Index(got, whole)
		if i < 0 || !strings.Contains(got, own) || strings.Index(got, own) < strings.Index(got, "var(--bg) 0%") {
			t.Fatalf("contrast %q: the cards aren't whole after the reader's veil:\n%s", c.contrast, got)
		}
		if c.media != "" && !strings.Contains(got[:i], c.media) {
			t.Fatalf("contrast %q isn't left to the system:\n%s", c.contrast, got)
		}
	}
	// removed, nothing is drawn and the amount waits for the next picture
	lookServe(srv, "POST", "/api/appearance/wallpaper", `{"remove":true}`)
	if got := css(); strings.Contains(got, "--wall-") {
		t.Fatalf("drawn without a picture:\n%s", got)
	}
}

// Whatever the stylesheets draw in --card over other things on a page
// (position absolute, fixed or sticky) keeps the card's whole colour over a
// background image, or the page reads through it as it scrolls under.
// A new one fails here until it is in wallOpaque.
func TestWallOverlaysStayOpaque(t *testing.T) {
	// drawn outside a page (.view), where --card stays whole
	outside := []string{
		"body.side-nav #nav > .nav-top-hl:not([hidden])",
		"body.window .foot .status:not(:empty):not(.lift)",
		// a menu is put on body by openProtoMenu, not in a page
		".proto-menu .pm-item.pm-go",
		// What's new's pinned heading, in the sheet (#modal), not a page
		".whatsnew .wn-pin > div",
		// paints translucent --card over opaque fixed --ground (--qt-sub-bg),
		// hiding scrolling table cells while matching .qt-wrap (chen A12)
		".qt .qt-sub",
	}
	files, _ := filepath.Glob("assets/*.css")
	more, _ := filepath.Glob("assets/plugins/*/*.css")
	files = append(files, more...)
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	rule := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	card := regexp.MustCompile(`background(-color)?\s*:[^;]*var\(--(ged-bg, var\(--)?card(-2)?\b`)
	over := regexp.MustCompile(`position\s*:\s*(absolute|fixed|sticky)`)
	pseudo := regexp.MustCompile(`::(before|after)$`)
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "omarchy.css") {
			continue // Omarchy draws no picture
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range rule.FindAllStringSubmatch(comment.ReplaceAllString(string(b), ""), -1) {
			if !card.MatchString(m[2]) || !over.MatchString(m[2]) {
				continue
			}
			for _, sel := range strings.Split(m[1], ",") {
				sel = strings.Join(strings.Fields(sel), " ")
				found++
				// a ::before or ::after can't be in wallCSS's :is(); it
				// takes --card from the element it is drawn on
				sel = pseudo.ReplaceAllString(sel, "")
				if !slices.Contains(wallOpaque, sel) && !slices.Contains(wallGlass, sel) && !slices.Contains(outside, sel) {
					t.Errorf("%s: %q is drawn in --card over the page; add it to wallOpaque", f, sel)
				}
			}
		}
	}
	if found < 20 {
		t.Fatalf("found only %d overlays: the stylesheets moved", found)
	}
}

// Antony Starr on Discord: with a picture behind the pages, the Providers
// page's add bar was a dark band over it. What a page paints over itself
// to hide what scrolls under it (a bar at its foot, a stuck head) paints
// the page's ground, --ground or --frost, which wallCSS makes the picture
// under its veil; a positioned rule still painting the theme's --bg is a
// band of the theme's colour over the picture.
func TestWallGroundsFollowThePicture(t *testing.T) {
	// the sidebar, which wallCSS makes transparent
	cleared := []string{".sidebar"}
	css := wallCSS(settings.Settings{Wallpaper: 1, Contrast: settings.ContrastNormal})
	for _, want := range []string{"--ground:linear-gradient(var(--wall-veil),var(--wall-veil)),url(", " fixed ", "--frost:var(--ground)", "background:var(--ground)"} {
		if !strings.Contains(css, want) {
			t.Errorf("wallCSS has no %q:\n%s", want, css)
		}
	}
	files, _ := filepath.Glob("assets/*.css")
	more, _ := filepath.Glob("assets/plugins/*/*.css")
	files = append(files, more...)
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	rule := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	paint := regexp.MustCompile(`background(-color)?\s*:\s*([^;]*)`)
	over := regexp.MustCompile(`position\s*:\s*(absolute|fixed|sticky)`)
	ground := regexp.MustCompile(`^var\(--(ground|frost)\b`)
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "omarchy.css") {
			continue // Omarchy draws no picture
		}
		if strings.HasSuffix(filepath.ToSlash(f), "plugins/skydive/window.css") {
			continue // a window of its own with a .panel body, which wallCSS leaves out
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range rule.FindAllStringSubmatch(comment.ReplaceAllString(string(b), ""), -1) {
			if !over.MatchString(m[2]) {
				continue
			}
			for _, p := range paint.FindAllStringSubmatch(m[2], -1) {
				v := strings.TrimSpace(p[2])
				if ground.MatchString(v) {
					found++
					continue
				}
				if !strings.Contains(v, "var(--bg)") {
					continue
				}
				for _, sel := range strings.Split(m[1], ",") {
					if sel = strings.Join(strings.Fields(sel), " "); !slices.Contains(cleared, sel) {
						t.Errorf("%s: %q paints --bg over the page (%s); paint var(--ground), or var(--frost, …) for a frosted strip", f, sel, v)
					}
				}
			}
		}
	}
	if found < 7 {
		t.Fatalf("found only %d grounds: the stylesheets moved", found)
	}
}

// TestWallFixture keeps tests/fixtures/look-wallpaper.json wallCSS's own,
// so wallpaper-see.test.cjs draws the picture as appearance.go does: each
// share the slider offers, with Increase contrast off, and on at the most.
func TestWallFixture(t *testing.T) {
	want := map[string]string{}
	for _, w := range []int{10, 16, 20, 25, 30, 32, 35, 40, 45, 50, 55, 60, 65, 70, 75, 80, 85, 90, 95, 100} {
		want[strconv.Itoa(w)] = wallCSS(settings.Settings{Wallpaper: 1, WallpaperShow: w, Contrast: settings.ContrastNormal})
	}
	want["more"] = wallCSS(settings.Settings{Wallpaper: 1, WallpaperShow: settings.WallpaperShowMax, Contrast: settings.ContrastMore})
	b, _ := json.MarshalIndent(want, "", "  ")
	b = append(b, '\n')
	const path = "tests/fixtures/look-wallpaper.json"
	if os.Getenv("UPDATE") == "1" {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, b) {
		t.Fatalf("%s is not wallCSS's (UPDATE=1 go test -run TestWallFixture writes it): %v", path, err)
	}
}
