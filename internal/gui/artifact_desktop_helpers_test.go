package gui

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"maps"
	"slices"
	"testing"
)

func TestComputeWindowPlacement(t *testing.T) {
	wa := desktopRect{X: 100, Y: 50, Width: 1600, Height: 900}
	cases := []struct {
		pos  string
		x, y int
	}{
		{"center", 100 + 400, 50 + 150},
		{"top-left", 100 + 16, 50 + 16},
		{"top-right", 100 + 1600 - 800 - 16, 50 + 16},
		{"bottom-left", 100 + 16, 50 + 900 - 600 - 16},
		{"bottom-right", 100 + 1600 - 800 - 16, 50 + 900 - 600 - 16},
		{"top", 100 + 400, 50 + 16},
		{"bottom", 100 + 400, 50 + 900 - 600 - 16},
		{"left", 100 + 16, 50 + 150},
		{"right", 100 + 1600 - 800 - 16, 50 + 150},
	}
	for _, tc := range cases {
		x, y := computeWindowPlacement(tc.pos, wa, 800, 600)
		if x != tc.x || y != tc.y {
			t.Errorf("place(%q) = (%d,%d), want (%d,%d)", tc.pos, x, y, tc.x, tc.y)
		}
	}
}

func TestParseHexColor(t *testing.T) {
	if r, g, b, a, ok := parseHexColor("#f0a"); !ok || r != 255 || g != 0 || b != 170 || a != 255 {
		t.Fatalf("short hex failed: %d %d %d %d %v", r, g, b, a, ok)
	}
	if r, g, b, a, ok := parseHexColor("#11223380"); !ok || r != 0x11 || g != 0x22 || b != 0x33 || a != 0x80 {
		t.Fatalf("8-digit hex failed: %d %d %d %d %v", r, g, b, a, ok)
	}
	if _, _, _, a, ok := parseHexColor("transparent"); !ok || a != 0 {
		t.Fatalf("transparent failed: %d %v", a, ok)
	}
	if _, _, _, _, ok := parseHexColor("#zzzzzz"); ok {
		t.Fatal("expected invalid hex to fail")
	}
}

func TestDecodeDesktopIcon(t *testing.T) {
	pic := func(w, h int) image.Image {
		m := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Transparent, color.Black})
		m.SetColorIndex(0, 0, 1)
		return m
	}
	enc := func(f func(b *bytes.Buffer) error) string {
		var b bytes.Buffer
		if err := f(&b); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	asPNG := func(w, h int) string {
		return enc(func(b *bytes.Buffer) error { return png.Encode(b, pic(w, h)) })
	}
	for what, s := range map[string]string{
		"a PNG":        "data:image/png;base64," + asPNG(16, 16),
		"plain base64": asPNG(1024, 1024),
		"a JPEG":       "data:image/jpeg;base64," + enc(func(b *bytes.Buffer) error { return jpeg.Encode(b, pic(16, 16), nil) }),
		"a GIF":        "data:image/gif;base64," + enc(func(b *bytes.Buffer) error { return gif.Encode(b, pic(16, 16), nil) }),
		"a WebP":       "data:image/webp;base64,UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA",
	} {
		b, ok := decodeDesktopIcon(s)
		if !ok {
			t.Errorf("%s isn't taken", what)
			continue
		}
		if _, err := png.Decode(bytes.NewReader(b)); err != nil {
			t.Errorf("%s doesn't reach the system as a PNG: %v", what, err)
		}
	}
	// a header that says 60000 x 60000 over no pixels at all
	bomb, _ := base64.StdEncoding.DecodeString(asPNG(16, 16))
	binary.BigEndian.PutUint32(bomb[16:], 60000)
	binary.BigEndian.PutUint32(bomb[20:], 60000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	short, _ := base64.StdEncoding.DecodeString(asPNG(16, 16))
	raw := func(b string) string { return base64.StdEncoding.EncodeToString([]byte(b)) }
	for what, s := range map[string]string{
		"no base64":        "not-base64!!!",
		"no picture":       raw("hello"),
		"a TIFF":           raw("II*\x00\x08\x00\x00\x00\x00\x00"),
		"a PDF":            raw("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"),
		"an SVG":           raw(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"a side too long":  asPNG(1025, 1),
		"a height too big": asPNG(1, 1025),
		"a PNG bomb":       base64.StdEncoding.EncodeToString(bomb),
		"half a PNG":       base64.StdEncoding.EncodeToString(short[:len(short)-20]),
	} {
		if _, ok := decodeDesktopIcon(s); ok {
			t.Errorf("%s is handed to the system", what)
		}
	}
}

func TestParseMacAccelerator(t *testing.T) {
	code, mods, ok := parseMacAccelerator("CommandOrControl+Shift+K")
	if !ok || code != 40 || mods != (carbonCmdKey|carbonShiftKey) {
		t.Fatalf("CommandOrControl+Shift+K -> code=%d mods=%d ok=%v", code, mods, ok)
	}
	code, mods, ok = parseMacAccelerator("Ctrl+Option+Space")
	if !ok || code != 49 || mods != (carbonControlKey|carbonOptionKey) {
		t.Fatalf("Ctrl+Option+Space -> code=%d mods=%d ok=%v", code, mods, ok)
	}
	if _, _, ok := parseMacAccelerator("Command+NonexistentKey"); ok {
		t.Fatal("expected invalid key to fail")
	}
}

func TestParseWinAccelerator(t *testing.T) {
	vk, mods, ok := parseWinAccelerator("CommandOrControl+Shift+K")
	if !ok || vk != 'K' || mods != (winModControl|winModShift|winModNoRepeat) {
		t.Fatalf("CommandOrControl+Shift+K -> vk=0x%x mods=0x%x ok=%v", vk, mods, ok)
	}
	vk, mods, ok = parseWinAccelerator("Alt+F12")
	if !ok || vk != 0x7B || mods != (winModAlt|winModNoRepeat) {
		t.Fatalf("Alt+F12 -> vk=0x%x mods=0x%x ok=%v", vk, mods, ok)
	}
	if _, _, ok := parseWinAccelerator("Ctrl+BogusKey"); ok {
		t.Fatal("expected invalid key to fail")
	}
}

// A global shortcut is taken in every app, before the app in front sees the
// key. With plain keys a page could have the whole keyboard: what the user
// types anywhere, passwords too.
func TestShortcutIsNoPlainKey(t *testing.T) {
	win := slices.Collect(maps.Keys(winSpecialVK))
	for c := '0'; c <= 'z'; c++ {
		if c <= '9' || c >= 'a' {
			win = append(win, string(c))
		}
	}
	for _, o := range []struct {
		os    string
		keys  []string
		parse func(string) (uint32, uint32, bool)
	}{
		{"macOS", slices.Collect(maps.Keys(macKeyCodes)), parseMacAccelerator},
		{"Windows", win, parseWinAccelerator},
	} {
		if len(o.keys) < 40 {
			t.Fatalf("%s: %d keys", o.os, len(o.keys))
		}
		for _, key := range o.keys {
			isF := slices.Contains([]string{"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12"}, key)
			for _, accel := range []string{key, "Shift+" + key} {
				if _, _, ok := o.parse(accel); ok != isF {
					t.Errorf("%s: %q as a shortcut everywhere: %v, want %v", o.os, accel, ok, isF)
				}
			}
			for _, mod := range []string{"Cmd", "Ctrl", "Alt", "CmdOrCtrl+Shift"} {
				if _, _, ok := o.parse(mod + "+" + key); !ok {
					t.Errorf("%s: %s+%s is refused", o.os, mod, key)
				}
			}
		}
	}
}

// Held under a question of its shell's, a window is none of what its page
// made it that hides the question or lets a click through, and is whole on
// the screen; what the page set comes back after.
func TestArtifactWindowHeldPlain(t *testing.T) {
	page := map[string]any{"title": "Mine", "alwaysOnTop": true, "opacity": 0.05, "transparent": true, "backgroundColor": "#11223300", "minWidth": 400.0}
	plain := artifactPlainOptions(artifactPageLook(page))
	want := map[string]any{"alwaysOnTop": false, "opacity": 1.0, "transparent": false}
	if !maps.Equal(plain, want) {
		t.Errorf("held as %v, not %v", plain, want)
	}
	// a page that sets one of them while it is held
	if got := artifactPlainOptions(map[string]any{"opacity": 0.1, "title": "New"}); !maps.Equal(got, map[string]any{"opacity": 1.0, "title": "New"}) {
		t.Errorf("opacity set under a question: %v", got)
	}
	if got := artifactPlainOptions(map[string]any{"backgroundColor": "transparent"}); !maps.Equal(got, map[string]any{"transparent": false}) {
		t.Errorf("a see-through colour set under a question: %v", got)
	}
	if got := artifactPlainOptions(map[string]any{"backgroundColor": "#fff"}); got["backgroundColor"] != "#fff" {
		t.Errorf("a plain colour under a question: %v", got)
	}
	if back := artifactPageLook(page); back["opacity"] != 0.05 || back["alwaysOnTop"] != true || back["transparent"] != true {
		t.Errorf("after the question: %v", back)
	}
	if back := artifactPageLook(nil); back["opacity"] != 1.0 || back["alwaysOnTop"] != false {
		t.Errorf("after the question, of a page that set nothing: %v", back)
	}

	area := desktopRect{X: 0, Y: 25, Width: 1440, Height: 875}
	for _, c := range []struct{ win, want desktopRect }{
		{desktopRect{100, 100, 800, 600}, desktopRect{100, 100, 800, 600}},
		{desktopRect{-700, 850, 800, 600}, desktopRect{0, 300, 800, 600}},
		{desktopRect{1400, -500, 800, 600}, desktopRect{640, 25, 800, 600}},
		{desktopRect{-2000, -2000, 9000, 9000}, area},
	} {
		if got := windowInside(c.win, area); got != c.want {
			t.Errorf("%v is moved to %v, not %v", c.win, got, c.want)
		}
	}
	if got := windowInside(desktopRect{5, 5, 50, 50}, desktopRect{}); got != (desktopRect{5, 5, 50, 50}) {
		t.Errorf("no screen known: %v", got)
	}
}

// GTK reads its own options from zenity's command line too, and
// --gtk-module loads a library.
func TestZenityMenuLabelIsNoOption(t *testing.T) {
	labels := []string{"--gtk-module=/tmp/x.so", "Copy", "--help"}
	args := zenityMenuArgs(labels)
	end := slices.Index(args, "--")
	if end < 0 || !slices.Equal(args[end+1:], labels) {
		t.Fatalf("zenity reads a page's label as an option: %q", args)
	}
	for _, a := range args[:end] {
		if slices.Contains(labels, a) {
			t.Fatalf("a page's label is before the end of the options: %q", args)
		}
	}
}
