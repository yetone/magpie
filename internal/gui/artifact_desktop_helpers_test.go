package gui

import (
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
	b, ok := decodeDesktopIcon("data:image/png;base64,aGVsbG8=")
	if !ok || string(b) != "hello" {
		t.Fatalf("data url decode failed: %q %v", b, ok)
	}
	if _, ok := decodeDesktopIcon("not-base64!!!"); ok {
		t.Fatal("expected invalid base64 to fail")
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
