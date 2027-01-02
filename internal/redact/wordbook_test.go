package redact

import (
	"slices"
	"strings"
	"testing"
)

// A word of the book is met wherever it stands: alone, at a text's start, at
// its end, beside letters and across others; and met in no text without it.
func TestWordBookMeetsItsWords(t *testing.T) {
	type list struct {
		words []string
		fold  bool
	}
	lists := []list{{assignFold, true}, {saidWords(), true}, {labelWords(), true}}
	for _, r := range rules {
		lists = append(lists, list{r.markers, false}, list{r.fold, true})
	}
	for _, r := range markLabels {
		lists = append(lists, list{r.fold, true})
	}
	// and some of no book, as a user's own rule has
	lists = append(lists, list{[]string{"acme_", "Acme-"}, false}, list{[]string{"my-own"}, true})
	lists = slices.DeleteFunc(lists, func(l list) bool { return len(l.words) == 0 })

	texts := []string{"", "a", "ke", "my-Own key", "the acme_1 Acme", "Acme-x"}
	for _, l := range lists {
		for _, x := range l.words {
			up := strings.ToUpper(x)
			texts = append(texts, x, "x"+x, x+"x", " "+x+" ", x[:len(x)-1]+x, up, "\n"+up+"=", lowerASCII(x), x[:len(x)-1], x[1:])
		}
	}
	slices.Sort(texts)
	texts = slices.Compact(texts)
	had := 0
	for _, s := range texts {
		lower := lowerASCII(s)
		var w textWords
		w.read(s)
		for _, l := range lists {
			in, got := s, w.any(l.words)
			if l.fold {
				in, got = lower, w.anyFold(l.words)
			}
			want := containsAny(in, l.words)
			if got != want {
				t.Fatalf("%q has one of %q: %v, want %v", s, l.words, got, want)
			}
			if want {
				had++
			}
			if !l.fold {
				continue
			}
			of := slices.DeleteFunc(slices.Clone(l.words), func(x string) bool { return !strings.Contains(lower, x) })
			if got := w.ofFold(l.words); !slices.Equal(got, of) {
				t.Fatalf("%q has %q, want %q", s, got, of)
			}
		}
	}
	if len(texts) < 800 || had < 2000 {
		t.Errorf("%d texts with %d lists' words: too few", len(texts), had)
	}
}

// endsInOne tells by a word's last two letters what its whole end says.
func TestEndsInOneKnowsEachEnd(t *testing.T) {
	ends := []string{"key", "token", "password", "secret", "pass", "passwd", "pwd", "passphrase", "passcode", "credential",
		" is", " to", " was", " as", " of"}
	plain := func(s string) bool {
		return slices.ContainsFunc(ends, func(w string) bool { return strings.HasSuffix(lowerASCII(s), w) })
	}
	var texts []string
	for _, w := range ends {
		texts = append(texts, w, "my"+w, "my "+strings.ToUpper(w), w+"s", w[1:], "x"+w[1:], w[:len(w)-1], "é"+w)
	}
	for _, s := range spotTexts(t)[:12_000] {
		for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ':' || r == '=' }) {
			if f[len(f)-1] < 0x80 {
				texts = append(texts, f)
			}
		}
	}
	one := 0
	for _, s := range texts {
		got := endsInOne(s)
		if got != plain(s) {
			t.Fatalf("%.200q ends in one: %v", s, got)
		}
		if got {
			one++
		}
	}
	if one < 200 || one > len(texts)/2 {
		t.Errorf("%d of %d texts end in one", one, len(texts))
	}
}

// apartEnd tells a flag that names a password by its last two letters, and
// apartLens a command by its first letter and its length.
func TestApartEndKnowsEachName(t *testing.T) {
	plain := func(run string) bool {
		return endsInLabel(run) || passFlag(run[strings.LastIndexByte(run, '-')+1:])
	}
	pass := []string{"storepass", "keypass", "srcstorepass", "deststorepass", "srckeypass", "destkeypass", "requirepass", "masterauth", "passin", "passout"}
	var runs []string
	for _, w := range pass {
		if !passFlag(w) {
			t.Errorf("%s names no password", w)
		}
		runs = append(runs, w, "-"+w, "--"+w, "-"+strings.ToUpper(w), "x"+w, w[1:], w+"-x", w[:len(w)-1])
	}
	for _, s := range spotTexts(t)[:12_000] {
		runs = append(runs, strings.FieldsFunc(s, func(r rune) bool { return r >= 0x80 || !codeNamed(byte(r)) })...)
	}
	for _, run := range runs {
		if apartEnd(run) != plain(run) {
			t.Fatalf("%.200q names a value: %v", run, !plain(run))
		}
	}
	for c := range 256 {
		if codeNames[c] != codeNamed(byte(c)) {
			t.Errorf("byte %d is of a name: %v", c, codeNames[c])
		}
		if tokenBytes[c] != tokenByte(byte(c)) {
			t.Errorf("byte %d is of a key: %v", c, tokenBytes[c])
		}
	}
	for name := range apartFlags {
		if len(name) > 13 || apartLens[name[0]&0x7f]>>len(name)&1 == 0 {
			t.Errorf("%s is passed over", name)
		}
	}
}
