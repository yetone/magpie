package claudetui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// TestWholeIn: the words Claude Code records of a pasted message are taken
// as whole whatever it trims, wraps, numbers or takes out, and a message
// that lost a block of its words is not (#5205, which lost 1 KB blocks),
// nor one that lost an image.
func TestWholeIn(t *testing.T) {
	long := strings.Repeat("line of words 中文 ", 400)
	cases := []struct {
		name   string
		sent   string
		said   []string
		whole  bool
		images int        // sent
		rows   []heardRow // said, with its images
	}{
		{"as sent", "hello there", []string{"hello there"}, true, 0, nil},
		{"trimmed and wrapped", "\n/command and more\n", []string{"/command and more"}, true, 0, nil},
		{"a long paste's tags", long, []string{"\n<pasted_content id=\"a1\">\n" + long + "\n</pasted_content id=\"a1\">\n"}, true, 0, nil},
		{"image marks", "look at this\n\n", []string{"[Image #1] look at this"}, true, 0, nil},
		{"a zero-width space taken out", "a\u200bb", []string{"ab"}, true, 0, nil},
		{"tabs as spaces", "a\tb", []string{"a    b"}, true, 0, nil},
		{"the user's mark", userMark + "go on", []string{"[user message]\ngo on"}, true, 0, nil},
		{"a later row is its", "the message", []string{"another row", "the message"}, true, 0, nil},
		{"no row read", "the message", nil, true, 0, nil},
		{"a block lost", long, []string{long[:1024] + long[2048:]}, false, 0, nil},
		{"its end lost", long, []string{long[:len(long)/2]}, false, 0, nil},
		{"taken as many pastes", long, []string{"<pasted_content id=\"a1\">\n" + long[:990] + "\n</pasted_content id=\"a1\">\n<pasted_content id=\"a2\">\n" + long[990:] + "\n</pasted_content id=\"a2\">"}, false, 0, nil},
		{"other words", "the message", []string{"another row"}, false, 0, nil},
		{"its images", "look\n", nil, true, 2, []heardRow{{"[Image #1] [Image #2] look", 2}}},
		{"an image lost", "look\n", nil, false, 2, []heardRow{{"[Image #1] look", 1}}},
		{"an image alone", "", nil, true, 1, []heardRow{{"[Image #1]", 1}}},
		{"a queued row says no images", "look\n", nil, true, 1, []heardRow{{"look", -1}}},
		{"images, but a word lost", "look here\n", nil, false, 1, []heardRow{{"look", 1}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows := c.rows
			for _, w := range c.said {
				rows = append(rows, heardRow{w, 0})
			}
			err := wholeIn(c.sent, c.images, rows)
			if (err == nil) != c.whole {
				t.Fatalf("wholeIn = %v, want whole %v", err, c.whole)
			}
			var cut *messageCut
			if err != nil && !errors.As(err, &cut) {
				t.Fatalf("wholeIn = %#v, want a messageCut", err)
			}
		})
	}
}

// Words recorded with their letters composed, or without what shows as
// nothing, are the message's, whole. Two characters that only look alike
// are two, and a mark that is part of a letter is a word's own: a row
// without it is this message's, cut.
func TestWholeInAsRead(t *testing.T) {
	for _, c := range []struct {
		name, sent, row string
		whole, its      bool
	}{
		{"composed", norm.NFD.String("Tiếng Việt, déjà vu"), "Tiếng Việt, déjà vu", true, false},
		{"a long one, composed", norm.NFD.String(strings.Repeat("한국어\n", 400)), "\n<pasted_content id=\"a1\">\n" + strings.Repeat("한국어\n", 400) + "</pasted_content id=\"a1\">\n", true, false},
		{"what shows as nothing left out", "auto\u00admatic", "automatic", true, false},
		{"both", "cafe\u2060\u0301", "café", true, false},
		{"marks lost", "नमस्ते क्षत्रिय", "नमसत कषतरय", false, true},
		{"an accent lost", norm.NFD.String("déjà vu"), "deja vu", false, false},
		{"a word lost", norm.NFD.String("déjà vu ici"), "déjà vu", false, false},
		{"another's", norm.NFD.String("déjà vu"), "voilà", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := wholeIn(c.sent, 0, []heardRow{{c.row, 0}})
			var cut *messageCut
			if (err == nil) != c.whole || err != nil && (!errors.As(err, &cut) || cut.its != c.its) {
				t.Fatalf("wholeIn = %#v, want whole %v, its own %v", err, c.whole, c.its)
			}
		})
	}
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		s := string(r)
		k := norm.NFKC.String(s)
		if k == norm.NFC.String(s) || strings.TrimFunc(k, unread) == "" || unread(r) {
			continue
		}
		var cut *messageCut
		if err := wholeIn("see "+s+" here", 0, []heardRow{{"see " + k + " here", 0}}); !errors.As(err, &cut) || cut.its {
			t.Errorf("%q is taken for %q: %v", s, k, err)
		}
	}
}

// What Claude Code takes out of a message on Enter (takenOut2_1_358) is not
// missing from it, and nothing else is let go: a row short of any one
// other character is a cut message's (#9629).
func TestWholeInTakenOut(t *testing.T) {
	n := 0
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		out := takenOut2_1_358(r)
		if takenOut(r) != out {
			t.Errorf("takenOut(%U) = %v, want %v", r, !out, out)
		}
		// format characters were nothing already, in a rule wider than
		// Claude Code's
		if !out && (!unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S) || unicode.Is(unicode.Cf, r)) {
			continue
		}
		n++
		if err := wholeIn("see a"+string(r)+"b here", 0, []heardRow{{"see ab here", 0}}); (err == nil) != out {
			t.Errorf("a row without %U: %v, want it whole %v", r, err, out)
		}
	}
	if n < 100_000 {
		t.Fatalf("only %d characters were tried", n)
	}
	// one it leaves after a picture is no difference either
	if err := wholeIn("done ✓\ufe0f ❤\ufe0f", 0, []heardRow{{"done ✓ ❤\ufe0f", 0}}); err != nil {
		t.Error(err)
	}
}

// A cut message's error says what kind of characters its row is short of:
// those that show counted together, one that shows as nothing or is part of
// a letter by its code point, and never a word of the message.
func TestCutSaysWhatIsMissing(t *testing.T) {
	long := strings.Repeat("SECRET words 中文\n", 300)
	tags := "" // a hidden text, written in tag characters
	for _, r := range "SECRET" {
		tags += string(0xe0000 + r)
	}
	for _, c := range []struct{ name, sent, row, want string }{
		{"words", long + "the END", long, "; missing: 6 that show"},
		{"marks", "नमस्ते क्षत्रिय", "नमसत कषतरय", "; missing: 3 U+094D, 1 U+093F, 1 U+0947"},
		{"an accent", norm.NFD.String("déjà vu là"), "déja vu la", "; missing: 2 that show; 3 composed"},
		{"both", "a\u200bb\ufe0f c SECRET", "ab c", "; missing: 1 U+200B, 1 U+FE0F, 6 that show"},
		{"more kinds than are named", "a\u200b\u200c\u200d\u2060\u2060 b", "a", "; missing: 2 U+2060, 1 U+200B, 1 U+200C, 1 like them, 1 that show"},
		{"tag characters", "a" + tags + "\U000e0101\U000e0102 b", "a", "; missing: 6 U+E00xx, 2 U+E01xx, 1 that show"},
		{"private ones", "a \ue0b0\ue0b0", "a", "; missing: 2 that show"},
		{"in a paste's wrapper", long + "END", "\n<pasted_content id=\"a1\">\n" + long + "\n</pasted_content id=\"a1\">\n", "; missing: 3 that show"},
		{"other words", "abc", "abcSECRET", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := wholeIn(c.sent, 0, []heardRow{{"x", 0}, {c.row, 0}})
			var cut *messageCut
			if !errors.As(err, &cut) {
				t.Fatalf("wholeIn = %v, want a cut message", err)
			}
			if cut.missing != c.want {
				t.Errorf("missing = %q, want %q", cut.missing, c.want)
			}
			if said := err.Error(); !strings.Contains(said, cut.missing) || strings.Contains(said, "SECRET") || strings.Contains(said, "中") {
				t.Errorf("the error is %q", said)
			}
		})
	}
}

// BenchmarkWholeIn: a 256 KB message checked against its record, a long
// paste's, read in place.
func BenchmarkWholeIn(b *testing.B) {
	sent := strings.Repeat("line of words 中文 and more\n", 256<<10/30)
	said := []heardRow{{"\n<pasted_content id=\"a1\">\n" + sent + "</pasted_content id=\"a1\">\n", 0}}
	b.SetBytes(int64(len(sent)))
	b.ReportAllocs()
	for b.Loop() {
		if wholeIn(sent, 0, said) != nil {
			b.Fatal("not whole")
		}
	}
}

// TestWordsSkipRange: words reads U+3001 to U+FEFE as letters without
// asking unicode, as none of them is white space or a format character.
func TestWordsSkipRange(t *testing.T) {
	for r := rune(0x3001); r < 0xfeff; r++ {
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			t.Fatalf("%U is white space or a format character", r)
		}
	}
}

// TestHold: what Claude Code answers while its message is checked is let
// out after the check when the message was whole, and never when it
// wasn't, the check's error alone told.
func TestHold(t *testing.T) {
	var b strings.Builder
	s := &shim{out: &b, sid: "s1"}
	s.hold()
	s.emit(map[string]any{"type": "stream_event"})
	if b.Len() > 0 {
		t.Fatal("an answer got out while its message was checked")
	}
	if s.unhold(nil) != nil || !strings.Contains(b.String(), "stream_event") {
		t.Fatalf("a whole message's answer wasn't let out: %q", b.String())
	}
	s.emit(map[string]any{"type": "assistant"})
	if !strings.Contains(b.String(), "assistant") {
		t.Fatal("held after the check")
	}
	b.Reset()
	s.hold()
	s.emit(map[string]any{"type": "stream_event"})
	err := s.unhold(&messageCut{got: 1, sent: 2})
	s.emit(map[string]any{"type": "result", "subtype": "success"})
	s.tell(map[string]any{"type": "result", "is_error": true, "result": Unpastable + err.Error()})
	if strings.Contains(b.String(), "stream_event") || strings.Contains(b.String(), "success") ||
		!strings.Contains(b.String(), Unpastable) {
		t.Fatalf("a cut message's answer got out: %q", b.String())
	}
}

// TestWholeInImageNotSent: a message recorded with an image nobody sent is
// not the caller's, whatever became of its words: Claude Code read a file
// of this computer, or its clipboard, into it. A row of it without one,
// recorded later, is.
func TestWholeInImageNotSent(t *testing.T) {
	a := `C:\s\a.png`
	for _, c := range []struct {
		name   string
		sent   string
		images int
		rows   []heardRow
		added  int
		its    bool
	}{
		{"a file's name taken", "fix this\n" + a + "\nand this", 0, []heardRow{{"[Image #1]fix this\nand this", 1}}, 1, false},
		{"beside its words", "look", 0, []heardRow{{"[Image #1]look", 1}}, 1, true},
		{"beside an image sent", "look", 1, []heardRow{{"[Image #1] [Image #2]look", 2}}, 2, true},
		{"a queued row, which says no images", "look", 0, []heardRow{{"[Image #1]look", -1}}, 1, true},
		{"after another row", "look", 0, []heardRow{{"caveat", 0}, {"[Image #1]look", 1}}, 1, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := wholeIn(c.sent, c.images, c.rows)
			var cut *messageCut
			if !errors.As(err, &cut) || cut.gotImages != c.added || cut.sentImages != c.images || cut.its != c.its {
				t.Fatalf("wholeIn = %#v, want %d images of %d sent, its own %v", err, c.added, c.images, c.its)
			}
			if !strings.Contains(cut.Error(), fmt.Sprintf("recorded %d images of a message with %d", c.added, c.images)) {
				t.Fatalf("said %q", cut)
			}
			if err := wholeIn(c.sent, c.images, append(c.rows, heardRow{c.sent, c.images})); err != nil {
				t.Fatalf("wholeIn = %v, want the later row", err)
			}
		})
	}
	// words of the caller's that look like an image's mark are words
	if err := wholeIn("see [Image #1]", 0, []heardRow{{"see [Image #1]", -1}}); err != nil {
		t.Fatalf("wholeIn = %v, want whole", err)
	}
}

// The recorded spellings here come from Claude Code 2.1.334's offline
// paste expansion. The surrounding paste tags are Claude Code's own.
func TestWholeInNeutralizedPaste(t *testing.T) {
	const open = "<pasted_content id=\"a123\">\n"
	const close = "\n</pasted_content id=\"a123\">"
	const literal = "<pasted_content id=\"doc\">\nexample\n</pasted_content id=\"doc\">"
	for _, tc := range []struct {
		name, sent, got string
		ok              bool
	}{
		{"bare", "中文 <pasted_content> 😀", `中文 <\pasted_content> 😀`, true},
		{"closing", "</pasted_content>", `<\/pasted_content>`, true},
		{"nested ids", `<pasted_content id="ab"><pasted_content>x</pasted_content></pasted_content id="ab">`, `<\pasted_content id="ab"><\pasted_content>x<\/pasted_content><\/pasted_content id="ab">`, true},
		{"literal pair inside wrapper", literal, literal, true},
		{"literal pair with wrapper id", open + "example" + close, open + "example" + close, true},
		{"changed inner id", literal, strings.ReplaceAll(literal, "doc", "other"), false},
		{"lost inner tags", literal, "example", false},
		{"lost inner text", literal, strings.ReplaceAll(literal, "example", ""), false},
		{"mixed", `typed <pasted_content> and <pasted_content id="abc">`, `typed <pasted_content> and <\pasted_content id="abc">`, true},
		{"already escaped", `<\pasted_content> <pasted_content>`, `<\pasted_content> <\pasted_content>`, true},
		{"extra slash", `<\pasted_content>`, `<\\pasted_content>`, false},
		{"slash removed", `<\pasted_content>`, `<pasted_content>`, false},
		{"uppercase", "<PASTED_CONTENT>", `<\PASTED_CONTENT>`, true},
		{"hyphen", "<pasted-content>", `<\pasted-content>`, true},
		{"spaced close", "< /pasted_content>", `<\ /pasted_content>`, true},
		{"punctuation", "<pasted_content.foo>", `<\pasted_content.foo>`, true},
		{"wide", "＜ｐａｓｔｅｄ＿ｃｏｎｔｅｎｔ＞", `<\ｐａｓｔｅｄ＿ｃｏｎｔｅｎｔ＞`, true},
		{"format inside name", "〈p\u200basted–content>", "<\\p\u200basted–content>", true},
		{"nonbreaking space", "<pasted_content\u00a0id=x>", "<\\pasted_content\u00a0id=x>", true},
		{"colon", "<pasted_content:abc>", `<\pasted_content:abc>`, true},
		{"deleted literal", `before <pasted_content id="a"> after`, "before after", false},
		{"changed literal id", `<pasted_content id="a">`, `<pasted_content id="b">`, false},
		{"spurious marker", "hello", `hello </pasted_content id="b">`, false},
		{"ordinary angle quote", "《pasted_content>", `<\pasted_content>`, false},
		{"longer hyphenated name", "<pasted_content-x>", `<\pasted_content-x>`, false},
		{"space inside name", "<p asted_content>", `<\p asted_content>`, false},
		{"different id", `<pasted_content id="ab">`, `<\pasted_content id="ac">`, false},
		{"missing word", `a <pasted_content> b`, `a <\pasted_content>`, false},
		{"different word", `a <pasted_content> b`, `a <\pasted_content> c`, false},
		{"unrelated slash", `a\b <pasted_content>`, `ab <\pasted_content>`, false},
		{"other tag", `<pasted_contentx>`, `<\pasted_contentx>`, false},
		{"changed Unicode suffix", `<pasted_content文>`, `<\pasted_content字>`, false},
		{"partial name", `<pasted_conten`, `<\pasted_conten`, false},
		{"truncated tag", `<pasted_content>`, `<\pasted_content`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := wholeIn(tc.sent, 0, []heardRow{{open + tc.got + close, 0}})
			if (err == nil) != tc.ok {
				t.Fatalf("wholeIn = %v, want accepted %v", err, tc.ok)
			}
		})
	}
	const sent = "look at it <pasted_content>"
	row := heardRow{open + `look at it <\pasted_content>` + close, 1}
	if err := wholeIn(sent, 1, []heardRow{row}); err != nil {
		t.Fatal(err)
	}
	for _, row.images = range []int{0, 2} {
		if err := wholeIn(sent, 1, []heardRow{row}); err == nil {
			t.Fatalf("accepted %d images of 1", row.images)
		}
	}
}

// TestWholeInCutPasteCount: a paste Claude Code wrapped and recorded cut
// is told as the characters it lost, its wrapper's tags not counted as the
// message's: they were left out of the count before the wrapper was read
// by its pairs, and the error's "N of M characters" says what was lost.
func TestWholeInCutPasteCount(t *testing.T) {
	long := strings.Repeat("line of words 中文 ", 400)
	row := "\n\n<pasted_content id=\"a1b2\">\n" + long[:len(long)-20] + "\n</pasted_content id=\"a1b2\">\n"
	err := wholeIn(long, 0, []heardRow{{row, 0}})
	var cut *messageCut
	if !errors.As(err, &cut) {
		t.Fatalf("wholeIn = %v, want a messageCut", err)
	}
	if cut.got >= cut.sent || cut.got != letters(long[:len(long)-20], nil) {
		t.Fatalf("got %d of %d characters, want the paste's own %d", cut.got, cut.sent, letters(long[:len(long)-20], nil))
	}
}

// TestWholeInEscapedWrapper: a caller that is Claude Code itself sends a
// paste it was given, wrapper and all, and Claude Code 2.1.334 escapes
// that wrapper's tags as its own paste's text, typed or pasted (#8631).
// The rows are what 2.1.334's own neutralizer and wrapper make of it, run
// on the sent bytes; a word lost inside is still a cut message.
func TestWholeInEscapedWrapper(t *testing.T) {
	const sent = "look at this:\n<pasted_content id=\"a1b2\">\nhello there\n</pasted_content id=\"a1b2\">\nand answer"
	const typed = "look at this:\n<\\pasted_content id=\"a1b2\">\nhello there\n<\\/pasted_content id=\"a1b2\">\nand answer"
	pasted := "\n\n<pasted_content id=\"c3d4\">\n" + typed + "\n</pasted_content id=\"c3d4\">\n"
	for _, c := range []struct {
		name, row string
		whole     bool
	}{
		{"typed", typed, true},
		{"pasted", pasted, true},
		{"typed, a word lost", strings.Replace(typed, "there", "", 1), false},
		{"pasted, a word lost", strings.Replace(pasted, "there", "", 1), false},
		{"pasted, its end lost", pasted[:strings.Index(pasted, "and answer")] + "\n</pasted_content id=\"c3d4\">\n", false},
		{"pasted, the inner id changed", strings.Replace(pasted, "a1b2", "a1b3", 1), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := wholeIn(sent, 0, []heardRow{{c.row, 0}}); (err == nil) != c.whole {
				t.Fatalf("wholeIn = %v, want whole %v", err, c.whole)
			}
		})
	}
}
