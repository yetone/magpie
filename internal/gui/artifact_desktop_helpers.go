package gui

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "golang.org/x/image/webp"
)

// Pure-Go desktop window geometry, color, icon, and accelerator helpers shared
// across platforms and unit-tested independently of the native GUI host.

type desktopRect struct {
	X, Y, Width, Height int
}

// computeWindowPlacement returns the top-left (x, y) for a window of size
// (winW, winH) placed at pos inside screen work area wa.
func computeWindowPlacement(pos string, wa desktopRect, winW, winH int) (int, int) {
	if winW <= 0 {
		winW = 800
	}
	if winH <= 0 {
		winH = 600
	}
	cx := wa.X + (wa.Width-winW)/2
	cy := wa.Y + (wa.Height-winH)/2
	const pad = 16
	switch strings.ToLower(strings.TrimSpace(pos)) {
	case "", "center", "centre":
		return cx, cy
	case "top-left", "topleft", "northwest":
		return wa.X + pad, wa.Y + pad
	case "top-right", "topright", "northeast":
		return wa.X + wa.Width - winW - pad, wa.Y + pad
	case "bottom-left", "bottomleft", "southwest":
		return wa.X + pad, wa.Y + wa.Height - winH - pad
	case "bottom-right", "bottomright", "southeast":
		return wa.X + wa.Width - winW - pad, wa.Y + wa.Height - winH - pad
	case "top", "north":
		return cx, wa.Y + pad
	case "bottom", "south":
		return cx, wa.Y + wa.Height - winH - pad
	case "left", "west":
		return wa.X + pad, cy
	case "right", "east":
		return wa.X + wa.Width - winW - pad, cy
	default:
		return cx, cy
	}
}

// parseHexColor parses "#RGB", "#RRGGBB", or "#RRGGBBAA" (also "transparent").
func parseHexColor(s string) (r, g, b, a uint8, ok bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "transparent" {
		return 0, 0, 0, 0, true
	}
	s = strings.TrimPrefix(s, "#")
	switch len(s) {
	case 3:
		rr, e1 := strconv.ParseUint(s[0:1]+s[0:1], 16, 8)
		gg, e2 := strconv.ParseUint(s[1:2]+s[1:2], 16, 8)
		bb, e3 := strconv.ParseUint(s[2:3]+s[2:3], 16, 8)
		if e1 != nil || e2 != nil || e3 != nil {
			return 0, 0, 0, 0, false
		}
		return uint8(rr), uint8(gg), uint8(bb), 255, true
	case 6, 8:
		rr, e1 := strconv.ParseUint(s[0:2], 16, 8)
		gg, e2 := strconv.ParseUint(s[2:4], 16, 8)
		bb, e3 := strconv.ParseUint(s[4:6], 16, 8)
		aa := uint64(255)
		var e4 error
		if len(s) == 8 {
			aa, e4 = strconv.ParseUint(s[6:8], 16, 8)
		}
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			return 0, 0, 0, 0, false
		}
		return uint8(rr), uint8(gg), uint8(bb), uint8(aa), true
	default:
		return 0, 0, 0, 0, false
	}
}

// desktopIconMax is the most pixels an icon has a side.
const desktopIconMax = 1024

// decodeDesktopIcon is the picture of a data:image/...;base64,... URL or of
// plain base64, up to 2 MiB, as a PNG. Any page may set one, so it is read
// here: the system's own reader takes dozens of formats, in magpie's process,
// at whatever size their header names.
func decodeDesktopIcon(raw string) ([]byte, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 3<<20 {
		return nil, false
	}
	if strings.HasPrefix(raw, "data:") {
		idx := strings.Index(raw, ";base64,")
		if idx < 0 {
			return nil, false
		}
		raw = raw[idx+len(";base64,"):]
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(b) == 0 || len(b) > 2<<20 {
		return nil, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > desktopIconMax || cfg.Height > desktopIconMax {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, false
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, false
	}
	return out.Bytes(), true
}

// Carbon modifier masks (match <Carbon/Carbon.h> Events.h).
const (
	carbonCmdKey     uint32 = 1 << 8
	carbonShiftKey   uint32 = 1 << 9
	carbonOptionKey  uint32 = 1 << 11
	carbonControlKey uint32 = 1 << 12
)

var macKeyCodes = map[string]uint32{
	"a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9,
	"b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17,
	"1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26,
	"-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35,
	"return": 36, "enter": 36, "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42,
	",": 43, "/": 44, "n": 45, "m": 46, ".": 47, "tab": 48, "space": 49, "`": 50,
	"backspace": 51, "delete": 51, "escape": 53, "esc": 53,
	"f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97,
	"f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111,
	"left": 123, "right": 124, "down": 125, "up": 126,
	"home": 115, "end": 119, "pageup": 116, "pagedown": 121,
}

// parseMacAccelerator parses an Electron/Claude shortcut string such as
// "CommandOrControl+Shift+K" into a macOS Carbon virtual keycode and modifier mask.
// It needs Command, Control or Option, or is a function key.
func parseMacAccelerator(accel string) (keyCode uint32, mods uint32, ok bool) {
	parts := strings.Split(accel, "+")
	if len(parts) == 0 {
		return 0, 0, false
	}
	var keyPart string
	for _, raw := range parts {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		switch p {
		case "cmd", "command", "commandorcontrol", "cmdorctrl", "meta", "super":
			mods |= carbonCmdKey
		case "ctrl", "control":
			mods |= carbonControlKey
		case "alt", "option", "opt":
			mods |= carbonOptionKey
		case "shift":
			mods |= carbonShiftKey
		default:
			if keyPart != "" {
				return 0, 0, false
			}
			keyPart = p
		}
	}
	if keyPart == "" {
		return 0, 0, false
	}
	code, found := macKeyCodes[keyPart]
	if !found {
		return 0, 0, false
	}
	// A shortcut works in every app, and takes the key from the one in front.
	// A key that types something, with Shift or alone, is not one: a page
	// with all of them would read, and swallow, whatever is typed.
	if mods&(carbonCmdKey|carbonControlKey|carbonOptionKey) == 0 && !functionKey(keyPart) {
		return 0, 0, false
	}
	return code, mods, true
}

// Win32 RegisterHotKey modifier masks.
const (
	winModAlt      uint32 = 0x0001
	winModControl  uint32 = 0x0002
	winModShift    uint32 = 0x0004
	winModWin      uint32 = 0x0008
	winModNoRepeat uint32 = 0x4000
)

var winSpecialVK = map[string]uint32{
	"backspace": 0x08, "tab": 0x09, "return": 0x0D, "enter": 0x0D,
	"escape": 0x1B, "esc": 0x1B, "space": 0x20,
	"pageup": 0x21, "pagedown": 0x22, "end": 0x23, "home": 0x24,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"delete": 0x2E,
	"f1":     0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75,
	"f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
	";": 0xBA, "=": 0xBB, ",": 0xBC, "-": 0xBD, ".": 0xBE, "/": 0xBF,
	"`": 0xC0, "[": 0xDB, "\\": 0xDC, "]": 0xDD, "'": 0xDE,
}

// parseWinAccelerator parses an Electron/Claude shortcut string such as
// "CommandOrControl+Shift+K" into a Win32 virtual-key code and RegisterHotKey
// modifier flags.
func parseWinAccelerator(accel string) (vk uint32, mods uint32, ok bool) {
	parts := strings.Split(accel, "+")
	if len(parts) == 0 {
		return 0, 0, false
	}
	var keyPart string
	for _, raw := range parts {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		switch p {
		case "commandorcontrol", "cmdorctrl", "ctrl", "control":
			mods |= winModControl
		case "cmd", "command", "meta", "super":
			mods |= winModWin
		case "alt", "option", "opt":
			mods |= winModAlt
		case "shift":
			mods |= winModShift
		default:
			if keyPart != "" {
				return 0, 0, false
			}
			keyPart = p
		}
	}
	if keyPart == "" {
		return 0, 0, false
	}
	// as parseMacAccelerator: never a key that types something
	if mods&(winModControl|winModAlt|winModWin) == 0 && !functionKey(keyPart) {
		return 0, 0, false
	}
	if len(keyPart) == 1 {
		c := keyPart[0]
		if c >= 'a' && c <= 'z' {
			return uint32(c - 'a' + 'A'), mods | winModNoRepeat, true
		}
		if c >= '0' && c <= '9' {
			return uint32(c), mods | winModNoRepeat, true
		}
	}
	if code, exists := winSpecialVK[keyPart]; exists {
		return code, mods | winModNoRepeat, true
	}
	return 0, 0, false
}

// functionKey is whether key is F1 to F12.
func functionKey(key string) bool {
	n, err := strconv.Atoi(strings.TrimPrefix(key, "f"))
	return err == nil && key[0] == 'f' && n >= 1 && n <= 12
}

// the least an artifact's window is: its shell's bar and a whole question fit
const artifactWindowMinWidth, artifactWindowMinHeight = 360, 280

// artifactPageLook is opts, a page's options, with what it left out as a new
// window has it: how one held plain gets the page's look back.
func artifactPageLook(opts map[string]any) map[string]any {
	out := map[string]any{"alwaysOnTop": false, "opacity": 1.0}
	for _, k := range []string{"alwaysOnTop", "opacity", "transparent", "backgroundColor"} {
		if v, ok := opts[k]; ok {
			out[k] = v
		}
	}
	return out
}

// artifactPlainOptions is opts with nothing the page behind a question of its
// shell's could hide the question with, or read a click through.
func artifactPlainOptions(opts map[string]any) map[string]any {
	out := maps.Clone(opts)
	for k, v := range map[string]any{"alwaysOnTop": false, "opacity": 1.0, "transparent": false} {
		if _, ok := out[k]; ok {
			out[k] = v
		}
	}
	if bg, ok := out["backgroundColor"].(string); ok {
		if _, _, _, a, ok := parseHexColor(bg); ok && a < 255 {
			delete(out, "backgroundColor")
			out["transparent"] = false
		}
	}
	return out
}

// windowInside is win, moved and if need be made smaller to be whole in area.
func windowInside(win, area desktopRect) desktopRect {
	if area.Width <= 0 || area.Height <= 0 {
		return win
	}
	win.Width, win.Height = min(win.Width, area.Width), min(win.Height, area.Height)
	win.X = min(max(win.X, area.X), area.X+area.Width-win.Width)
	win.Y = min(max(win.Y, area.Y), area.Y+area.Height-win.Height)
	return win
}

// zenityMenuArgs asks zenity for one of labels, the page's own words: after
// "--", where one like --gtk-module=… is a label and no option.
func zenityMenuArgs(labels []string) []string {
	return append([]string{"--list", "--hide-header", "--column=Action", "--"}, labels...)
}

// desktopDragRect is one CSS app-region: drag / no-drag rectangle in client px.
type desktopDragRect struct {
	X, Y, Width, Height int
	Draggable           bool
}

// The rectangles are the page's own words, and each move of the mouse over its
// window looks through them on magpie's own UI thread: no more than
// maxDragRects are kept, with numbers a C int adds up without overflow.
const (
	maxDragRects = 256
	maxDragPx    = 1 << 20
)

func parseDragRects(regs []map[string]any) []desktopDragRect {
	regs = regs[:min(len(regs), maxDragRects)]
	out := make([]desktopDragRect, 0, len(regs))
	for _, r := range regs {
		x, _ := anyToInt(r["x"])
		y, _ := anyToInt(r["y"])
		w, _ := anyToInt(r["width"])
		h, _ := anyToInt(r["height"])
		if w <= 0 || h <= 0 {
			continue
		}
		x, y = max(-maxDragPx, min(x, maxDragPx)), max(-maxDragPx, min(y, maxDragPx))
		w, h = min(w, maxDragPx), min(h, maxDragPx)
		drag, _ := r["draggable"].(bool)
		out = append(out, desktopDragRect{X: x, Y: y, Width: w, Height: h, Draggable: drag})
	}
	return out
}

func anyToInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	}
	return 0, false
}

// hitTestDragRegion reports whether client coordinate (x, y) lies inside an
// active draggable region and is not excluded by a no-drag region.
func hitTestDragRegion(x, y int, regs []desktopDragRect) bool {
	inDrag := false
	for _, r := range regs {
		if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
			if !r.Draggable {
				return false
			}
			inDrag = true
		}
	}
	return inDrag
}

// artifactOpacity is how much of a page's window shows for the opacity it
// asks for: always a little, or a window no one sees takes the clicks meant
// for what is under it.
func artifactOpacity(opacity float64) float64 {
	return min(max(opacity, 0.05), 1)
}

// formatPortalAccelerator converts an Electron-style accelerator such as
// "CommandOrControl+Shift+K" into an XDG Desktop Portal GlobalShortcuts
// preferred_trigger string (e.g. "<Control><Shift>k").
func formatPortalAccelerator(accel string) (string, bool) {
	parts := strings.Split(accel, "+")
	var mods []string
	var keyPart string
	hasPrimary := false
	for _, raw := range parts {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		switch p {
		case "commandorcontrol", "cmdorctrl", "ctrl", "control":
			mods = append(mods, "<Control>")
			hasPrimary = true
		case "cmd", "command", "meta", "super":
			mods = append(mods, "<Super>")
			hasPrimary = true
		case "alt", "option", "opt":
			mods = append(mods, "<Alt>")
			hasPrimary = true
		case "shift":
			mods = append(mods, "<Shift>")
		default:
			if keyPart != "" {
				return "", false
			}
			keyPart = p
		}
	}
	if keyPart == "" || (!hasPrimary && !functionKey(keyPart)) {
		return "", false
	}
	return strings.Join(mods, "") + keyPart, true
}

// buildICOFromPNG wraps raw PNG bytes inside a minimal 1-entry Windows ICO
// container (PNG-in-ICO, natively accepted by CreateIconFromResourceEx on
// Windows Vista+). Returns the PNG frame payload (or error if invalid PNG).
func buildICOFromPNG(pngBytes []byte) (ico []byte, w, h int, err error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("invalid png icon: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 512 || cfg.Height > 512 {
		return nil, 0, 0, fmt.Errorf("icon dimensions out of range: %dx%d", cfg.Width, cfg.Height)
	}
	var bw, bh byte
	if cfg.Width < 256 {
		bw = byte(cfg.Width)
	}
	if cfg.Height < 256 {
		bh = byte(cfg.Height)
	}
	var buf bytes.Buffer
	// ICONDIR header (6 bytes) + 1 ICONDIRENTRY (16 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // type = ICO
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // count = 1
	buf.WriteByte(bw)
	buf.WriteByte(bh)
	buf.WriteByte(0) // color count
	buf.WriteByte(0) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngBytes)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(22))
	buf.Write(pngBytes)
	return buf.Bytes(), cfg.Width, cfg.Height, nil
}

// isPNGBytes reports whether b begins with a valid PNG header and decodes as
// an image within sane desktop icon dimensions (1..512 px).
func isPNGBytes(b []byte) bool {
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 512 && cfg.Height <= 512
}

// writeLinuxThemeDockIcon writes a validated PNG icon into the user's XDG
// hicolor icon theme directory and returns the icon theme name for GTK4's
// gtk_window_set_default_icon_name. Passing empty bytes removes the custom
// icon and returns the default "magpie" icon name.
func writeLinuxThemeDockIcon(pngBytes []byte) (string, error) {
	base := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "magpie", fmt.Errorf("cannot locate user home for icon dir")
		}
		base = filepath.Join(home, ".local", "share")
	}
	iconDir := filepath.Join(base, "icons", "hicolor", "256x256", "apps")
	iconPath := filepath.Join(iconDir, "magpie-artifact.png")
	if len(pngBytes) == 0 {
		_ = os.Remove(iconPath)
		return "magpie", nil
	}
	if !isPNGBytes(pngBytes) {
		return "", fmt.Errorf("invalid png icon")
	}
	if err := os.MkdirAll(iconDir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(iconPath, pngBytes, 0o600); err != nil {
		return "", err
	}
	return "magpie-artifact", nil
}
