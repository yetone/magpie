package skydive

import (
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// Mod is a set of modifier keys held down.
type Mod uint8

const (
	ModCmd Mod = 1 << iota
	ModShift
	ModOption
	ModControl
	ModFn
)

// modNames are the modifiers as the model is told them, in a fixed order.
var modNames = []struct {
	mod  Mod
	name string
	code uint16
}{
	{ModCmd, "cmd", 55}, {ModShift, "shift", 56}, {ModOption, "option", 58}, {ModControl, "ctrl", 59}, {ModFn, "fn", 63},
}

// Names lists the modifiers held, as the results report them.
func (m Mod) Names() []string {
	out := []string{}
	for _, n := range modNames {
		if m&n.mod != 0 {
			out = append(out, n.name)
		}
	}
	return out
}

// Key is one key of the keyboard: its virtual key code, or the modifier it
// is.
type Key struct {
	Code uint16
	Mod  Mod
	// Shift says that the character asked for is the key's with Shift, as +
	// is on a US keyboard.
	Shift bool
}

// bare is the key itself, whatever character was asked for.
func (k Key) bare() Key { k.Shift = false; return k }

var modAliases = map[string]Mod{
	"cmd": ModCmd, "command": ModCmd, "meta": ModCmd, "super": ModCmd, "win": ModCmd, "windows": ModCmd,
	"leftcmd": ModCmd, "leftcommand": ModCmd, "leftmeta": ModCmd, "rightcmd": ModCmd, "rightcommand": ModCmd, "rightmeta": ModCmd,
	"shift": ModShift, "leftshift": ModShift, "rightshift": ModShift,
	"option": ModOption, "opt": ModOption, "alt": ModOption, "leftalt": ModOption, "leftoption": ModOption, "rightalt": ModOption, "rightoption": ModOption,
	"control": ModControl, "ctrl": ModControl, "leftctrl": ModControl, "leftcontrol": ModControl, "rightctrl": ModControl, "rightcontrol": ModControl,
	"fn": ModFn, "function": ModFn, "globe": ModFn,
}

// namedKeys are the keys with a name, by the Mac's virtual key codes, which
// don't move with the keyboard's layout.
var namedKeys = map[string]uint16{
	"return": 36, "enter": 36, "tab": 48, "space": 49, "spacebar": 49,
	"backspace": 51, "delete": 117, // the server names both, so its delete is the forward one
	"escape": 53, "esc": 53, "capslock": 57,
	"forwarddelete": 117, "del": 117, "help": 114, "insert": 114,
	"home": 115, "end": 119, "pageup": 116, "pagedown": 121, "pgup": 116, "pgdn": 121,
	"left": 123, "right": 124, "down": 125, "up": 126,
	"arrowleft": 123, "arrowright": 124, "arrowdown": 125, "arrowup": 126,
	"leftarrow": 123, "rightarrow": 124, "downarrow": 125, "uparrow": 126,
	"f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97, "f7": 98, "f8": 100, "f9": 101, "f10": 109,
	"f11": 103, "f12": 111, "f13": 105, "f14": 107, "f15": 113, "f16": 106, "f17": 64, "f18": 79, "f19": 80, "f20": 90,
	"volumeup": 72, "volumedown": 73, "mute": 74,
	"numpadenter": 76, "keypadenter": 76, "clear": 71,
	"minus": 27, "equal": 24, "equals": 24, "comma": 43, "period": 47, "dot": 47, "slash": 44, "backslash": 42,
	"semicolon": 41, "quote": 39, "apostrophe": 39, "grave": 50, "backquote": 50, "backtick": 50, "bracketleft": 33, "bracketright": 30,
	"leftbracket": 33, "rightbracket": 30,
}

// usKeys are the character keys of the US layout, for a keyboard whose own
// layout has no key for a character.
var usKeys = map[rune]uint16{
	'a': 0, 's': 1, 'd': 2, 'f': 3, 'h': 4, 'g': 5, 'z': 6, 'x': 7, 'c': 8, 'v': 9, 'b': 11, 'q': 12, 'w': 13, 'e': 14, 'r': 15,
	'y': 16, 't': 17, '1': 18, '2': 19, '3': 20, '4': 21, '6': 22, '5': 23, '=': 24, '9': 25, '7': 26, '-': 27, '8': 28, '0': 29,
	']': 30, 'o': 31, 'u': 32, '[': 33, 'i': 34, 'p': 35, 'l': 37, 'j': 38, '\'': 39, 'k': 40, ';': 41, '\\': 42, ',': 43, '/': 44,
	'n': 45, 'm': 46, '.': 47, '`': 50, ' ': 49,
}

// foldKey is a key's name as the tables hold it: "Page_Up" and "page up"
// are both pageup, "KeyA" is a, "Digit1" is 1. A single character is
// itself.
func foldKey(s string) string {
	if utf8.RuneCountInString(s) == 1 {
		return strings.ToLower(s)
	}
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("_", "", "-", "", " ", "").Replace(s)
	for _, p := range []string{"key", "digit"} {
		if len(s) == len(p)+1 && strings.HasPrefix(s, p) {
			return s[len(p):]
		}
	}
	return s
}

// usShifted are the characters of the US layout that take Shift, each
// before the one its key has without.
const usShifted = "~`!1@2#3$4%5^6&7*8(9)0_-+={[}]|\\:;\"'<,>.?/"

// KeyNamed is the key called name. layout finds a character's key on the
// keyboard in use, and whether it takes Shift there, and may be nil. A
// letter is its key in either case: Cmd+S is not Cmd+Shift+S.
func KeyNamed(name string, layout func(rune) (code uint16, shift, ok bool)) (Key, bool) {
	if name == "" {
		return Key{}, false
	}
	n := foldKey(name)
	if n == "plus" {
		n = "+"
	}
	if m, ok := modAliases[n]; ok {
		for _, x := range modNames {
			if x.mod == m {
				return Key{Code: x.code, Mod: m}, true
			}
		}
	}
	if c, ok := namedKeys[n]; ok {
		return Key{Code: c}, true
	}
	if r, size := utf8.DecodeRuneInString(n); size == len(n) && r != utf8.RuneError {
		if layout != nil {
			if c, shift, ok := layout(r); ok {
				// a shortcut's digit is its key alone, on a keyboard that
				// has digits with Shift too
				return Key{Code: c, Shift: shift && (r < '0' || r > '9')}, true
			}
		}
		if c, ok := usKeys[r]; ok {
			return Key{Code: c}, true
		}
		if i := strings.IndexRune(usShifted, r); i >= 0 { // the others are found by now
			return Key{Code: usKeys[rune(usShifted[i+1])], Shift: true}, true
		}
	}
	return Key{}, false
}

// chord is a key pressed with modifiers held.
type chord struct {
	mods Mod
	key  string
}

// hotkeys are the shortcuts the model may ask for by name, as macOS sets
// them. The names it was told (HotkeyNames) are these.
var hotkeys = map[string]chord{
	"mission_control":            {ModControl, "up"},
	"application_windows":        {ModControl, "down"},
	"space_left":                 {ModControl, "left"},
	"space_right":                {ModControl, "right"},
	"show_desktop":               {0, "f11"},
	"spotlight":                  {ModCmd, "space"},
	"look_up_word":               {ModCmd | ModControl, "d"},
	"character_viewer":           {ModCmd | ModControl, "space"},
	"focus_menu_bar":             {ModControl, "f2"},
	"focus_dock":                 {ModControl, "f3"},
	"focus_next_window":          {ModCmd, "`"},
	"focus_toolbar":              {ModControl, "f5"},
	"focus_floating_window":      {ModControl, "f6"},
	"focus_next_control":         {ModControl, "f7"},
	"focus_status_items":         {ModControl, "f8"},
	"next_input_source":          {ModControl | ModOption, "space"},
	"previous_input_source":      {ModControl, "space"},
	"screenshot":                 {ModCmd | ModShift, "3"},
	"screenshot_selection":       {ModCmd | ModShift, "4"},
	"screenshot_options":         {ModCmd | ModShift, "5"},
	"copy":                       {ModCmd, "c"},
	"cut":                        {ModCmd, "x"},
	"paste":                      {ModCmd, "v"},
	"undo":                       {ModCmd, "z"},
	"redo":                       {ModCmd | ModShift, "z"},
	"select_all":                 {ModCmd, "a"},
	"save":                       {ModCmd, "s"},
	"find":                       {ModCmd, "f"},
	"new_tab":                    {ModCmd, "t"},
	"close_window":               {ModCmd, "w"},
	"quit":                       {ModCmd, "q"},
	"switch_application":         {ModCmd, "tab"},
	"previous_application":       {ModCmd | ModShift, "tab"},
	"force_quit":                 {ModCmd | ModOption, "escape"},
	"hide_application":           {ModCmd, "h"},
	"minimize_window":            {ModCmd, "m"},
	"toggle_dock":                {ModCmd | ModOption, "d"},
	"toggle_fullscreen":          {ModCmd | ModControl, "f"},
	"application_settings":       {ModCmd, ","},
	"focus_application_window":   {ModControl, "f4"},
	"show_notification_center":   {ModFn, "n"},
	"show_application_launchpad": {ModFn, "a"},
}

// deniedQ are the modifiers that with Q lock, log out or shut the Mac,
// which ends the session with the user locked out of it: never pressed for
// the model.
var deniedQ = []Mod{ModCmd | ModControl, ModCmd | ModShift, ModCmd | ModShift | ModOption}

// HotkeyNames are the names of every shortcut the model may ask for.
func HotkeyNames() []string {
	out := make([]string, 0, len(hotkeys))
	for n := range hotkeys {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// hotkeyChord reads a shortcut: one of hotkeys' names, or keys joined by +
// ("cmd+shift+4"), as keys lists them too.
func hotkeyChord(name string, keys []string) (chord, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	if h, ok := hotkeys[strings.NewReplacer("-", "_", " ", "_").Replace(n)]; ok && len(keys) <= 1 {
		return h, true
	}
	parts := keys
	if len(parts) <= 1 {
		parts = strings.Split(n, "+")
		if strings.HasSuffix(n, "++") { // the + key itself
			parts = append(strings.Split(strings.TrimSuffix(n, "++"), "+"), "+")
		}
	}
	var c chord
	for _, p := range parts {
		if m, ok := modAliases[foldKey(p)]; ok {
			c.mods |= m
			continue
		}
		if c.key != "" || strings.TrimSpace(p) == "" {
			return chord{}, false
		}
		c.key = foldKey(p)
	}
	return c, c.key != ""
}

// keystroke is one key's press while text is typed: a key by its name, or a
// character, in UTF-16.
type keystroke struct {
	key  string
	text []uint16
}

// units is the text to set on the key's event and its length: nil and 0 for a
// key by its name, which has none.
func (k keystroke) units() (*uint16, int) { return unsafe.SliceData(k.text), len(k.text) }

// keystrokes are the presses that type text, one for each character: an event
// can hold more, but an app that reads its keys one by one, as Calculator
// does, takes the first of them and drops the rest. A new line and a tab
// are their keys, which is what an app looks for.
func keystrokes(text string) []keystroke {
	var out []keystroke
	for _, r := range text {
		switch r {
		case '\r':
		case '\n':
			out = append(out, keystroke{key: "return"})
		case '\t':
			out = append(out, keystroke{key: "tab"})
		default:
			out = append(out, keystroke{text: utf16.AppendRune(nil, r)})
		}
	}
	return out
}

// pressed is how long a key that is pressed stays down: a game looks once a
// frame at what is.
const pressed = 20 * time.Millisecond

// An app that has the user's input method takes up the plain keyboard a
// moment after it is switched to: of a text typed at once the first
// characters were lost or came twice, up to 5ms after and not 10ms after.
const plainTaken = 50 * time.Millisecond

// typeText types the text with the plain keyboard. plain switches to it, and
// back, and says whether the user had another.
func typeText(text string, plain func(on bool) bool, press func(keystroke), wait func(time.Duration)) {
	switched := plain(true)
	defer plain(false)
	if switched {
		wait(plainTaken)
	}
	for _, k := range keystrokes(text) {
		press(k)
		wait(time.Millisecond)
	}
}
