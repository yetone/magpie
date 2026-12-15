package gui

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"slices"
	"strings"
	"sync"

	_ "golang.org/x/image/webp"

	"github.com/yetone/magpie/internal/settings"
)

// Text over a background image (258a14 on X): the veil keeps the
// theme's background over most of the picture, but a light picture under
// the dark theme lifts the page under the words, and a dark one under the
// light theme sinks it, so a help line in --faint or --muted that reads
// at 4.5:1 on the plain page read at 3:1 there. wallInkCSS inks the
// theme's text again, each colour only as far as it takes to read at
// 4.5:1 on the page over this picture's own light or dark end: a picture
// that keeps to the theme's side leaves every colour as app.css draws it.

// wallTone is a picture's light and dark ends: the colours 2% of its
// samples are lighter, or darker, than.
type wallTone struct{ light, dark rgb }

// wallInks are the text colours app.css draws on the window's pages
// without an accent or Increase contrast, light theme then dark
// (TestWallInksAreAppCSS keeps them app.css's).
var wallInks = []struct {
	name        string
	light, dark rgb
}{
	{"--fg", rgb{0x1c, 0x1c, 0x21}, rgb{0xed, 0xed, 0xf1}},
	{"--fg-2", rgb{0x4b, 0x4b, 0x53}, rgb{0xb9, 0xb9, 0xc1}},
	{"--ctl-fg", rgb{0x63, 0x63, 0x6b}, rgb{0xa1, 0xa1, 0xaa}},
	{"--muted", rgb{0x68, 0x68, 0x6f}, rgb{0x9c, 0x9c, 0xa6}},
	{"--faint", rgb{0x6e, 0x6e, 0x76}, rgb{0x90, 0x90, 0x9a}},
	// a code comment in an editor, --faint's colour as its own token
	{"--tk-c", rgb{0x6e, 0x6e, 0x76}, rgb{0x90, 0x90, 0x9a}},
}

// wallToneOf reads a picture's ends from a grid of up to 96×96 of its
// pixels, the picture as a whole, as cover may show any part of it.
func wallToneOf(img image.Image) wallTone {
	b := img.Bounds()
	const n = 96
	sx, sy := max(1, b.Dx()/n), max(1, b.Dy()/n)
	var px []rgb
	for y := b.Min.Y + sy/2; y < b.Max.Y; y += sy {
		for x := b.Min.X + sx/2; x < b.Max.X; x += sx {
			r, g, bl, a := img.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			// a see-through pixel shows the page's own colour, which the
			// theme draws under it: counted as its colour alone
			px = append(px, rgb{float64(r*0xffff/a) / 257, float64(g*0xffff/a) / 257, float64(bl*0xffff/a) / 257})
		}
	}
	if len(px) == 0 {
		return wallTone{light: white, dark: black}
	}
	slices.SortFunc(px, func(p, q rgb) int {
		lp, lq := p.luminance(), q.luminance()
		switch {
		case lp < lq:
			return -1
		case lp > lq:
			return 1
		}
		return 0
	})
	k := len(px) / 50
	return wallTone{light: px[len(px)-1-k], dark: px[k]}
}

// wallTones caches the picture's ends by its stamp and its file's size
// and time: the look is drawn on every page load, the picture read once.
var wallTones struct {
	sync.Mutex
	key  string
	tone wallTone
	ok   bool
}

// wallToneFile is the ends of the picture at path, saved at stamp
// (settings.Wallpaper), false when it can't be read as a picture: then
// nothing is inked again.
func wallToneFile(path string, stamp int64) (wallTone, bool) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return wallTone{}, false
	}
	key := fmt.Sprint(path, stamp, fi.Size(), fi.ModTime().UnixNano())
	wallTones.Lock()
	defer wallTones.Unlock()
	if wallTones.key == key {
		return wallTones.tone, wallTones.ok
	}
	wallTones.key, wallTones.ok = key, false
	f, err := os.Open(path)
	if err != nil {
		return wallTone{}, false
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return wallTone{}, false
	}
	wallTones.tone, wallTones.ok = wallToneOf(img), true
	return wallTones.tone, true
}

// wallInkOn is inkOn judged on the colour as it is written, in whole
// hex steps: a mix that read at 4.5:1 could round to 4.49:1.
func wallInkOn(c, toward, ground rgb) rgb {
	out := c
	for p := 0.0; p <= 1 && contrast(out, ground) < accentInk; p += 0.02 {
		out, _ = parseHex(c.mix(toward, p).hex())
	}
	return out
}

// wallInkCSS is the text colours each theme draws over a picture whose
// ends are tone, shown at s's share: each moved toward black (light
// theme) or white (dark theme) only as far as it takes to read at 4.5:1
// on the theme's page veiled over the picture's dark or light end. With
// Increase contrast on, its own colours hold (the veil is magpie's own
// share at most there); left to the system, these are drawn only while
// the system doesn't ask for more.
func wallInkCSS(s settings.Settings, tone wallTone) string {
	if s.Contrast == settings.ContrastMore {
		return ""
	}
	show := float64(wallShow(s)) / 100
	vars := func(dark bool) string {
		var parts []string
		for _, k := range wallInks {
			c, page, toward, end := k.light, lightBg, black, tone.dark
			if dark {
				c, page, toward, end = k.dark, darkBg, white, tone.light
			}
			if o := wallInkOn(c, toward, page.mix(end, show)); o != c {
				parts = append(parts, k.name+":"+o.hex())
			}
		}
		return strings.Join(parts, ";")
	}
	const body = "html:not(.omarchy)%s body:not(.panel){%s}\n"
	var b strings.Builder
	if v := vars(false); v != "" {
		fmt.Fprintf(&b, "@media (prefers-color-scheme: light){"+body+"}\n", `:root:not([data-theme="dark"])`, v)
		fmt.Fprintf(&b, body, `:root[data-theme="light"]`, v)
	}
	if v := vars(true); v != "" {
		fmt.Fprintf(&b, "@media (prefers-color-scheme: dark){"+body+"}\n", `:root:not([data-theme="light"])`, v)
		fmt.Fprintf(&b, body, `:root[data-theme="dark"]`, v)
	}
	if b.Len() == 0 || s.Contrast == settings.ContrastNormal {
		return b.String()
	}
	return "@media not (prefers-contrast: more){\n" + b.String() + "}\n"
}
