package redact

import (
	"math/rand/v2"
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

// apartSpans finds as much with the names that can't end in a label passed over,
// up to the first of its commands, as with every name looked at.
func TestApartSpansPassOverNoName(t *testing.T) {
	const value = "hunter22Xq9"
	var lines []string
	for _, name := range []string{
		"key", "KEYS", "token", "db_password", "DB_PASSWD", "pwd", "Secrets", "pass", "passphrase", "passcode", "credential", "密码", "密碼s", "パスワード",
		"storepass", "keypass", "srcstorepass", "deststorepass", "srckeypass", "destkeypass", "REQUIREPASS", "masterauth", "passin", "passout",
	} {
		for _, pre := range []string{"", "--", "x ", `a\n`, "/"} {
			for _, post := range []string{" ", " '", " is ", `", "`, "</td><td>", "x "} {
				lines = append(lines, pre+name+post+value+"'")
			}
		}
	}
	for name, f := range apartFlags {
		flag := " -" + string(f.letter) + value
		if f.after != 0 {
			flag = " -" + string(f.letter) + " me" + string(f.after) + value
		}
		for _, pre := range []string{"", "/usr/bin/", "x", `\n`, "a;"} {
			lines = append(lines, pre+name+flag, pre+name+" login"+flag, pre+name+"x"+flag, pre+name+" \\\n "+flag, pre+name+"\n"+flag)
		}
	}
	lines = append(lines, "create user a identified by '"+value+"'", "IDENTIFIED BY '"+value+"'", "ALTER USER a Identified By '"+value+"'",
		"ConvertTo-SecureString '"+value+"'", "$p = convertto-securestring '"+value+"' -AsPlainText")

	texts := append(spotTexts(t), lines...)
	for _, a := range lines {
		for _, b := range []string{"--password " + value, "mysql -p" + value, "a secret", "ConvertTo-SecureString '" + value + "'"} {
			texts = append(texts, a+"\n"+b, b+"\n"+a, b+" "+a)
		}
	}
	had, over := 0, 0
	for _, s := range texts {
		var w textWords
		w.read(s)
		got, want := apartSpans(s, w.apart), apartSpans(s, 0)
		if !slices.Equal(got, want) {
			t.Fatalf("%.300q from %d on: %v, want %v", s, w.apart, got, want)
		}
		had += len(want)
		if len(want) > 0 && want[0].end < w.apart {
			over++
		}
	}
	if had < 5000 || over < 2000 {
		t.Errorf("only %d values, in %d texts before a command", had, over)
	}
	t.Logf("%d values in %d texts, in %d before a command", had, len(texts), over)

	// and nextEnd stops at each name that apartEnd knows
	names := 0
	for _, s := range texts {
		for at := 0; at < len(s); {
			if !codeNames[s[at]] {
				at++
				continue
			}
			to := at
			for to < len(s) && codeNames[s[to]] {
				to++
			}
			if to < len(s) && apartEnd(s[at:to]) {
				names++
				if got := nextEnd(s, at, len(s)); got != to {
					t.Fatalf("%.200q is passed over, to %d", s[at:to], got-at)
				}
			}
			at = to
		}
	}
	if names < 5000 {
		t.Errorf("only %d names", names)
	}
}

// wordsOf is s with its words read.
func wordsOf(s string) *textWords {
	var w textWords
	w.read(s)
	return &w
}

// emphases goes from mark to mark: what it finds is what reading s a byte at a
// time does.
func TestEmphasesAreAsReadByByte(t *testing.T) {
	byByte := func(s string) (out []emphasis) {
		var e emphasis
		opened := false
		for i := 0; i < len(s); i++ {
			if s[i] == '\n' || s[i] == '\r' {
				opened = false
			}
			if s[i] != '*' && s[i] != '_' {
				continue
			}
			at := i
			for i < len(s) && (s[i] == '*' || s[i] == '_') {
				i++
			}
			marks := s[at:i]
			before, after := byte(' '), byte(' ')
			if at > 0 {
				before = s[at-1]
			}
			if i < len(s) {
				after = s[i]
			}
			i--
			switch {
			case opened && before > ' ' && at-e.from <= maxLabel && marks == mirror(s[e.open:e.from]) &&
				!(alnumByte(after) && (len(marks) == 1 || marks[0] == '_')):
				e.to, e.end = at, at+len(marks)
				out = append(out, e)
				opened = false
			case after > ' ' && !alnumByte(before) && len(marks) <= 3:
				e.open, e.from = at, at+len(marks)
				opened = true
			}
		}
		return out
	}
	texts := spotTexts(t)
	parts := []string{"*", "**", "***", "_", "__", "**_", "_**", "****", " ", "a", "key", "\n", "\r", ": ", "é",
		strings.Repeat("x", maxLabel-1), strings.Repeat("y", maxLabel), strings.Repeat("z", maxLabel+1)}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var b strings.Builder
		for range 1 + rnd.IntN(9) {
			b.WriteString(parts[rnd.IntN(len(parts))])
		}
		texts = append(texts, b.String())
	}
	n := 0
	for _, s := range texts {
		want := byByte(s)
		if got := emphases(s); !slices.Equal(got, want) {
			t.Fatalf("%.200q: %v, want %v", s, got, want)
		}
		n += len(want)
	}
	if t.Logf("%d pairs in %d texts", n, len(texts)); n < 1000 { // under -race spotTexts are fewer
		t.Errorf("only %d pairs", n)
	}
}

// A rule's windows that none of its matches can start in aren't read, and it
// finds what it does when each is.
func TestRuleStartsMissNoMatch(t *testing.T) {
	texts := spotTexts(t)
	rnd := rand.New(rand.NewPCG(3, 4))
	befores := []string{"", " ", "x", "_", "-", ".", "9", "é", "\n", "the disk's ", "it isn't a snapshot "}
	words := []string{"serial", "Serial", "SERIAL", "s/n", "S/N", "sn", "SN", "序列号", "序列號", "シリアル番号", "seriennummer", "Seriennummer"}
	mids := []string{"", "number", " Number", "_no", "-num", "no.", "#", " #", " (system)", "(a)", "\"", "'", "ize", "ap", "'t"}
	seps := []string{"", ":", ": ", " = ", "#", "：", " : \"", "='", " "}
	for range 40000 {
		var b strings.Builder
		for range 1 + rnd.IntN(3) {
			for _, of := range [][]string{befores, words, mids, seps} {
				b.WriteString(of[rnd.IntN(len(of))])
			}
			b.WriteString("C02XG2JHJGH5")
		}
		texts = append(texts, b.String())
	}
	checked := 0
	for _, r := range rules {
		if r.starts == nil {
			continue
		}
		checked++
		each := r
		each.starts = nil
		n := 0
		for _, s := range texts {
			lower := lowerASCII(s)
			want := each.matches(s, lower)
			if got := r.matches(s, lower); !slices.EqualFunc(got, want, slices.Equal[[]int]) {
				t.Fatalf("%s in %.200q: %v, want %v", r.kind, s, got, want)
			}
			n += len(want)
		}
		if t.Logf("%s: %d in %d texts", r.kind, n, len(texts)); n < 5000 {
			t.Errorf("%s: only %d matches", r.kind, n)
		}
	}
	if checked == 0 {
		t.Error("no rule tells where its matches start")
	}
}
