package gui

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// wallInks are the colours app.css draws: the light theme's on :root, the
// dark theme's in the picked dark block.
func TestWallInksAreAppCSS(t *testing.T) {
	raw, err := os.ReadFile("assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	block := func(sel string) string {
		i := strings.Index(css, sel+" {")
		if i < 0 {
			t.Fatalf("no %q in app.css", sel)
		}
		return css[i : i+strings.IndexByte(css[i:], '}')]
	}
	light, dark := block(":root"), block(`:root[data-theme="dark"]`)
	for _, k := range wallInks {
		for _, th := range []struct {
			name, block string
			want        rgb
		}{{"light", light, k.light}, {"dark", dark, k.dark}} {
			m := regexp.MustCompile(`(?:^|[\s;{])` + regexp.QuoteMeta(k.name) + `:\s*(#[0-9a-f]{6})`).FindStringSubmatch(th.block)
			if m == nil {
				t.Errorf("%s: no %s in app.css", th.name, k.name)
				continue
			}
			if c, _ := parseHex(m[1]); c != th.want {
				t.Errorf("%s %s: app.css %s, wallInks %s", th.name, k.name, m[1], th.want.hex())
			}
		}
	}
}

// inksOf reads wallInkCSS's colours for one theme back from its rules:
// the theme's own where a colour isn't given.
func inksOf(t *testing.T, css string, dark bool) map[string]rgb {
	t.Helper()
	sel := `:root[data-theme="light"] body:not(.panel){`
	if dark {
		sel = `:root[data-theme="dark"] body:not(.panel){`
	}
	out := map[string]rgb{}
	for _, k := range wallInks {
		out[k.name] = k.light
		if dark {
			out[k.name] = k.dark
		}
	}
	i := strings.Index(css, sel)
	if i < 0 {
		return out
	}
	rule := css[i+len(sel):]
	rule = rule[:strings.IndexByte(rule, '}')]
	for _, kv := range strings.Split(rule, ";") {
		name, v, _ := strings.Cut(kv, ":")
		c, ok := parseHex(v)
		if !ok {
			t.Fatalf("%q in %s", kv, rule)
		}
		out[name] = c
	}
	return out
}

// Text over a background image reads at 4.5:1 on the page veiled over the
// picture's light end under the dark theme and its dark end under the
// light one, at every share the slider offers (258a14 on X: a light
// picture). A picture on the theme's own side leaves app.css's colours
// as they are, and a colour moves only as far as it has to.
func TestWallInkReadsOverThePicture(t *testing.T) {
	pictures := map[string]rgb{"white": white, "light grey": {0xe8, 0xe8, 0xea}, "mid grey": {0x80, 0x80, 0x80}, "dark grey": {0x26, 0x26, 0x26}, "black": black, "sky": {0x9c, 0xc8, 0xf0}}
	for name, pic := range pictures {
		for show := settings.WallpaperShowMin; show <= settings.WallpaperShowSafe; show++ {
			s := settings.Settings{Wallpaper: 1, WallpaperShow: show, Contrast: settings.ContrastNormal}
			css := wallInkCSS(s, wallTone{light: pic, dark: pic})
			for _, dark := range []bool{false, true} {
				page := lightBg
				if dark {
					page = darkBg
				}
				ground := page.mix(pic, float64(show)/100)
				inks := inksOf(t, css, dark)
				for _, k := range wallInks {
					c, own := inks[k.name], k.light
					if dark {
						own = k.dark
					}
					if r := contrast(c, ground); r < 4.5 {
						t.Errorf("%s at %d%%, dark %v: %s %s reads at %.2f:1", name, show, dark, k.name, c.hex(), r)
					}
					// no further than it has to
					if c != own && contrast(c, ground) >= 5 {
						t.Errorf("%s at %d%%, dark %v: %s moved to %s, past where it reads", name, show, dark, k.name, c.hex())
					}
					// a picture on the theme's side: as app.css draws it
					if (!dark && pic.luminance() >= lightBg.luminance()) || (dark && pic.luminance() <= darkBg.luminance()) {
						if c != own {
							t.Errorf("%s at %d%%, dark %v: %s moved to %s for a picture on the theme's side", name, show, dark, k.name, c.hex())
						}
					}
				}
			}
		}
	}
	// above WallpaperShowSafe up to WallpaperShowMax (100%, 0% veil), pictures on
	// the theme's side still keep app.css's own colours and opposite pictures get
	// valid hex overrides without panicking
	for _, pic := range []rgb{white, black} {
		css := wallInkCSS(settings.Settings{Wallpaper: 1, WallpaperShow: settings.WallpaperShowMax, Contrast: settings.ContrastNormal}, wallTone{light: pic, dark: pic})
		for _, dark := range []bool{false, true} {
			inks := inksOf(t, css, dark)
			if (!dark && pic == white) || (dark && pic == black) {
				for _, k := range wallInks {
					own := k.light
					if dark {
						own = k.dark
					}
					if inks[k.name] != own {
						t.Errorf("at 100%%, dark %v: %s moved to %s for a picture on the theme's side", dark, k.name, inks[k.name].hex())
					}
				}
			}
		}
	}
	// the system's dark and light are inked as the picked ones are
	css := wallInkCSS(settings.Settings{Wallpaper: 1, Contrast: settings.ContrastNormal}, wallTone{light: white, dark: black})
	for _, sel := range []string{`@media (prefers-color-scheme: light){html:not(.omarchy):root:not([data-theme="dark"]) body:not(.panel){`, `@media (prefers-color-scheme: dark){html:not(.omarchy):root:not([data-theme="light"]) body:not(.panel){`} {
		if !strings.Contains(css, sel) {
			t.Errorf("no %s in %s", sel, css)
		}
	}
	// Increase contrast keeps its own colours: on, nothing is inked;
	// left to the system, only while it doesn't ask for more
	if got := wallInkCSS(settings.Settings{Wallpaper: 1, Contrast: settings.ContrastMore}, wallTone{light: white, dark: black}); got != "" {
		t.Errorf("Increase contrast on: %s", got)
	}
	if got := wallInkCSS(settings.Settings{Wallpaper: 1}, wallTone{light: white, dark: black}); !strings.HasPrefix(got, "@media not (prefers-contrast: more){") {
		t.Errorf("Increase contrast left to the system: %s", got)
	}
}

// A picture's ends are read from its pixels: a mostly mid-grey picture
// with a white band has a white light end, and see-through pixels count
// as their colour.
func TestWallToneOf(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			c := color.NRGBA{0x80, 0x80, 0x80, 0xff}
			switch {
			case y < 30:
				c = color.NRGBA{0xff, 0xff, 0xff, 0xff}
			case y >= 290:
				c = color.NRGBA{0x10, 0x10, 0x10, 0x80}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	tone := wallToneOf(img)
	if tone.light != white {
		t.Errorf("light end %s, want white", tone.light.hex())
	}
	if d := tone.dark.hex(); d != "#101010" {
		t.Errorf("dark end %s, want #101010", d)
	}
	if one := wallToneOf(image.NewNRGBA(image.Rect(0, 0, 1, 1))); one.light != white || one.dark != black {
		t.Errorf("a see-through picture: %+v", one)
	}
}

// The look boot.js draws inks the text for the picture saved: a white
// picture lifts the dark theme's quiet text, a picture that isn't one
// inks nothing, and a new picture is read again.
func TestLookInksForThePictureSaved(t *testing.T) {
	appearanceHome(t)
	save := func(c color.Color) {
		img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
		for y := range 64 {
			for x := range 64 {
				img.Set(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		if err := setWallpaper(b.Bytes(), false); err != nil {
			t.Fatal(err)
		}
	}
	setShow := func(show int) {
		s := settings.Load()
		s.WallpaperShow, s.Contrast = show, settings.ContrastNormal
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	save(color.White)
	setShow(16)
	css := lookCSS(settings.Load())
	dark := inksOf(t, css, true)
	ground := darkBg.mix(white, 0.16)
	for _, k := range wallInks {
		if r := contrast(dark[k.name], ground); r < 4.5 {
			t.Errorf("white picture, dark theme: %s %s reads at %.2f:1", k.name, dark[k.name].hex(), r)
		}
	}
	if !strings.Contains(css, wallSupports+"@media (prefers-color-scheme: dark)") {
		t.Errorf("the inks are not drawn with the picture: %s", css)
	}
	if light := inksOf(t, css, false); light["--faint"] != wallInks[4].light {
		t.Errorf("a white picture moved the light theme's --faint to %s", light["--faint"].hex())
	}
	// a black picture: the light theme's text is inked, the dark one's not
	save(color.Black)
	css = lookCSS(settings.Load())
	if inksOf(t, css, false)["--faint"] == wallInks[4].light || inksOf(t, css, true)["--faint"] != wallInks[4].dark {
		t.Errorf("a black picture was not read again: %s", css)
	}
	// a file that isn't a picture any more: nothing inked
	if err := os.WriteFile(settings.WallpaperPath(), []byte("not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if css := lookCSS(settings.Load()); strings.Contains(css, "--faint:") {
		t.Errorf("an unreadable picture inked text: %s", css)
	}
}

// TestWallInkFixture keeps tests/fixtures/look-wall-ink.json wallInkCSS's
// own, so dim-text-contrast.test.cjs draws text over a picture as
// appearance.go inks it: at magpie's own share, for each picture it
// draws.
func TestWallInkFixture(t *testing.T) {
	want := map[string]string{}
	for _, c := range []string{"#ffffff", "#f2f2f2", "#808080", "#262626", "#000000"} {
		p, _ := parseHex(c)
		want[c] = wallInkCSS(settings.Settings{Wallpaper: 1, Contrast: settings.ContrastNormal}, wallTone{light: p, dark: p})
	}
	want["veil"] = strconv.Itoa(100 - settings.WallpaperShowSelf)
	b, _ := json.MarshalIndent(want, "", "  ")
	b = append(b, '\n')
	const path = "tests/fixtures/look-wall-ink.json"
	if os.Getenv("UPDATE") == "1" {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, b) {
		t.Fatalf("%s is not wallInkCSS's (UPDATE=1 go test -run TestWallInkFixture writes it): %v", path, err)
	}
}
