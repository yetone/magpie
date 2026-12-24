package skydive

import (
	"fmt"
	"slices"
	"testing"
	"time"
	"unicode/utf16"
)

func TestKeyNamed(t *testing.T) {
	azerty := func(r rune) (uint16, bool, bool) {
		switch r {
		case 'a':
			return 12, false, true
		case '1', '?':
			return map[rune]uint16{'1': 18, '?': 46}[r], true, true
		}
		return 0, false, false
	}
	for _, c := range []struct {
		name   string
		layout func(rune) (uint16, bool, bool)
		want   Key
		ok     bool
	}{
		{"Return", nil, Key{Code: 36}, true},
		{"Page_Up", nil, Key{Code: 116}, true},
		{"ArrowLeft", nil, Key{Code: 123}, true},
		{"KeyC", nil, Key{Code: 8}, true},
		{"Digit1", nil, Key{Code: 18}, true},
		{"A", nil, Key{Code: 0}, true},
		{"a", azerty, Key{Code: 12}, true}, // where the user's keyboard has it
		{"b", azerty, Key{Code: 11}, true},
		{"+", nil, Key{Code: 24, Shift: true}, true},
		{"plus", nil, Key{Code: 24, Shift: true}, true},
		{"=", nil, Key{Code: 24}, true},
		{"~", nil, Key{Code: 50, Shift: true}, true},
		{"?", nil, Key{Code: 44, Shift: true}, true},
		{"\\", nil, Key{Code: 42}, true},
		{"|", nil, Key{Code: 42, Shift: true}, true},
		{"?", azerty, Key{Code: 46, Shift: true}, true},
		{"1", azerty, Key{Code: 18}, true},
		{"command", nil, Key{Code: 55, Mod: ModCmd}, true},
		{"Alt", nil, Key{Code: 58, Mod: ModOption}, true},
		{" ", nil, Key{Code: 49}, true},
		{"屏", nil, Key{}, false},
		{"hyper", nil, Key{}, false},
		{"", nil, Key{}, false},
	} {
		if k, ok := KeyNamed(c.name, c.layout); k != c.want || ok != c.ok {
			t.Errorf("%q: %+v %v", c.name, k, ok)
		}
	}
}

func TestHotkeys(t *testing.T) {
	for name, want := range map[string]chord{
		"mission_control": {ModControl, "up"},
		"Mission Control": {ModControl, "up"},
		"cmd+shift+4":     {ModCmd | ModShift, "4"},
		"ctrl+Page_Down":  {ModControl, "pagedown"},
		"cmd++":           {ModCmd, "+"},
	} {
		if c, ok := hotkeyChord(name, nil); !ok || c != want {
			t.Errorf("%s: %+v %v", name, c, ok)
		}
	}
	if c, ok := hotkeyChord("", []string{"cmd", "c"}); !ok || c != (chord{ModCmd, "c"}) {
		t.Errorf("keys: %+v %v", c, ok)
	}
	for _, bad := range []string{"cmd+", "a+b", "cmd+shift", "", "nonsense thing"} {
		if c, ok := hotkeyChord(bad, nil); ok {
			if _, real := KeyNamed(c.key, nil); real {
				t.Errorf("%q was taken as %+v", bad, c)
			}
		}
	}
	// every name the model is told is one the keyboard can press
	names := HotkeyNames()
	if !slices.IsSorted(names) || len(names) != len(hotkeys) {
		t.Error("the names aren't all of them, in order")
	}
	for _, n := range names {
		c, ok := hotkeyChord(n, nil)
		if !ok {
			t.Errorf("%s isn't read back", n)
			continue
		}
		if _, ok := KeyNamed(c.key, nil); !ok {
			t.Errorf("%s has no key %q", n, c.key)
		}
		if c.key == "q" && slices.Contains(deniedQ, c.mods) {
			t.Errorf("%s is offered and never pressed", n)
		}
	}
}

// An app that reads its keys one by one takes the first character of an
// event and drops the rest: Calculator made 1 of "14.90+23.75=".
func TestTypedACharacterAnEvent(t *testing.T) {
	got := keystrokes("4.9+é😀\r\n\t=")
	want := []keystroke{
		{text: []uint16{'4'}}, {text: []uint16{'.'}}, {text: []uint16{'9'}}, {text: []uint16{'+'}}, {text: []uint16{'é'}},
		{text: []uint16{0xD83D, 0xDE00}}, // one character, in two halves
		{key: "return"}, {key: "tab"}, {text: []uint16{'='}},
	}
	if !slices.EqualFunc(got, want, func(a, b keystroke) bool { return a.key == b.key && slices.Equal(a.text, b.text) }) {
		t.Errorf("%v, want %v", got, want)
	}
	for _, k := range got {
		if _, ok := namedKeys[k.key]; k.key != "" && !ok {
			t.Errorf("no key %q", k.key)
		}
		// a key by its name has no text, and asking for it is no crash
		if p, n := k.units(); n != len(k.text) || (n == 0) != (p == nil) || n > 0 && *p != k.text[0] {
			t.Errorf("%v: units %v, %d", k, p, n)
		}
	}
}

// An app with the user's input method takes up the plain keyboard a moment
// after the switch: "ilse.baumgart@…" typed at once came out without its
// "au", in one of six runs of a form. Nothing is waited for without one.
func TestTypedOnceTheKeyboardIsTaken(t *testing.T) {
	for _, other := range []bool{true, false} {
		var did []string
		typeText("a\n", func(on bool) bool {
			did = append(did, fmt.Sprint("plain ", on))
			return other
		}, func(k keystroke) {
			did = append(did, "press "+k.key+string(utf16.Decode(k.text)))
		}, func(d time.Duration) {
			if d >= 10*time.Millisecond {
				did = append(did, "wait")
			}
		})
		want := []string{"plain true", "wait", "press a", "press return", "plain false"}
		if !other {
			want = slices.Delete(want, 1, 2)
		}
		if !slices.Equal(did, want) {
			t.Errorf("another keyboard %v: %q, want %q", other, did, want)
		}
	}
}
