package imgmask

import (
	"strings"
	"testing"
)

// A key or an email read with a letter's Cyrillic or Greek look-alike is
// still found by its rule and covered (#9954: Vision read the key's a as
// Cyrillic а on macOS CI, and the API_KEY rule missed it). A word written
// in Russian or Greek is left as read.
func TestMaskLookAlikeLetters(t *testing.T) {
	cyrA := strings.Replace(fakeKey, "Da7a", "Da7а", 1)
	greekO := strings.Replace(fakeMail, ".io", ".iο", 1)
	f := &fake{}
	t.Cleanup(SetEngine(f))
	for _, c := range []struct {
		word, kind string
	}{
		{cyrA, "API_KEY"},
		{greekO, "EMAIL"},
		{strings.Replace(fakeKey, "proj", "prоj", 1), "API_KEY"},
	} {
		purge()
		f.lines = []Line{words(10, "export", "KEY="+c.word), words(45, "Build", "passed")}
		png1 := blank(t, "png", 600, 80)
		r := Mask("image/png", png1, both)
		if r.Unread != nil {
			t.Fatal(r.Unread)
		}
		kinds := map[string]bool{}
		for _, h := range r.Hits {
			kinds[h.Kind] = true
		}
		if !kinds[c.kind] {
			t.Errorf("%q: found %v, want %s", c.word, kinds, c.kind)
			continue
		}
		if !filled(decoded64(t, r.Data), f.lines[0][1].Box) {
			t.Errorf("%q: its word isn't covered", c.word)
		}
	}
	for in, want := range map[string]string{
		"sk-proj-Da7аPr3f": "sk-proj-Da7aPr3f",
		"СОРЕ":             "СОРЕ",   // СОРЕ, Russian alone
		"Пароль":           "Пароль", // Пароль
		"ανο":              "ανο",    // Greek alone
		"Prож":             "Proж",   // ж has no look-alike
		"sk—proj":          "sk-proj",
	} {
		if got := asTyped(in); got != want {
			t.Errorf("asTyped(%q) = %q, want %q", in, got, want)
		}
	}
}
