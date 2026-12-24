package redact

import (
	"math/rand"
	"strings"
	"testing"
)

// A YAML anchor stands between a label and its value: the value is what is
// masked. password: &pw hunter2pass9 went to the vendor as written, and of
// password: &dbpass2 hunter2pass9 only the anchor's name was masked.
func TestAnchoredValueMasked(t *testing.T) {
	for _, form := range []string{
		"password: &pw %s", "password: &defaultpw %s", "password: &db_pass \"%s\"", "password: &pw '%s'", "  api_key:   &key.main\t%s", "- token: &tok %s", "DB_PASS: &p %s",
		"密码: &pw %s", "password: &pw %s # the default", "db: {password: &pw %s, user: root}", "\"password\": &pw %s", "user: &u root\npassword: &pw %s\nhost: &h db", "password: &a %s\r\nx: 1",
		"password: &pw %s\nreplica:\n  password: *pw\n", "password: &dbpass2 %s\nreplica:\n  password: *dbpass2\n",
		"db: {password: &pw %s, token: x}", "db: {user: &u root, password: &pw %s}",
		"password: !!str %s", "password: !!str \"%s\"", "  api_key: !!str '%s'", "- token: !!str %s # text", "密码: !!str %s", "db: {password: !!str %s, user: root}", "password: !!str\t%s\nport: !!int 5432",
		"password: &pw !!str %s", "password: !!str &pw %s", "password: !!str  &dbpass2  %s\nold: *dbpass2",
		"password: &pw\n  %s", "password: &pw\n  %s\nuser: root", "db:\n  password: &pw\n    '%s'\n  user: root", "password: &pw \r\n  %s\r\nuser: root", "password: !!str\n  %s\n", "- password: &pw\n    %s\n- x",
	} {
		for _, pw := range []string{"hunter2pass9", "k9#mPq2v17", "$k9#mPq2v1", "*Lk2!pQ9x"} {
			Forget() // a value masked once is masked after any label
			in := strings.Replace(form, "%s", pw, 1)
			if got := markedIn(in); len(got) != 1 || got[0] != pw {
				t.Errorf("%q: found %q, want %q", in, got, pw)
			}
			Forget()
			if raw, n := MaskJSON([]byte(`{"messages":[{"role":"user","content":`+quoteJSON(in)+`}]}`), Options{Secrets: true}); n != 1 || strings.Contains(string(raw), quoteJSON(pw)[1:len(quoteJSON(pw))-1]) {
				t.Errorf("%q in JSON: %d masked in %s", in, n, raw)
			}
		}
	}
	// on the next line a value is judged as it is right after the label
	for _, pw := range []string{"-k9#mPq2v17", "?k9#mPq2v17", ":k9#mPq2v17", "&k9#mPq2v17", "\"k9 #mPq2v17\""} {
		Forget()
		beside := strings.Join(markedIn("password: "+pw), "|")
		Forget()
		if below := strings.Join(markedIn("password: &pw\n  "+pw), "|"); below != beside {
			t.Errorf("%q below its label: found %q, beside it %q", pw, below, beside)
		}
	}
	// the anchor's name is masked too where nothing says it is one
	if got := strings.Join(markedIn("password: &dbpass2 hunter2pass9"), "|"); got != "&dbpass2|hunter2pass9" {
		t.Errorf("an anchor with no alias: found %q", got)
	}
	// a line's braces are its own: a hash on the next line has commas in it
	if got := strings.Join(markedIn("a: {x: &x 1}\npassword: &pw $9$k9mPq2,v1"), "|"); got != "$9$k9mPq2,v1" {
		t.Errorf("after a line in braces: found %q", got)
	}
	// two on one line are each their own
	if got := strings.Join(markedIn("{password: &a k9mPq2v17, token: &b k3Xq9vB2mZ7r}"), "|"); got != "k9mPq2v17|k3Xq9vB2mZ7r" {
		t.Errorf("two on a line: found %q", got)
	}
}

// An anchor and its alias are names: both stay where a text has both. A name
// without the other half could be a password that starts with the sign, and is
// masked.
func TestAnchorsLeft(t *testing.T) {
	for _, in := range []string{
		"a: &dbpass2 1\npassword: *dbpass2", "password: *dbpass2\na: &dbpass2 1", "x: [&dbpass2 1, 2]\ndb: {password: *dbpass2, user: root}", "a: &api-token-2 1\r\ntoken: *api-token-2\r\n",
		"password: &dbpass2\n  - 1\nold:\n  password: *dbpass2", "a: &dbpass2 1\n密码: *dbpass2",
		"password: &pw ${DB_PASS2}", "password: &pw required", "password: &pw\nuser: step2next", "password: &pw\nstep2next", "password: &pw\n\n  step2next", "password: &pw\n  - step2next", "password: &pw\n  user: step2next", "password: &pw\n  step2next:\n    x: 1",
		"password: &pw\n  step2next\n  step3next", "password: &pw\n  see step2next", "password: &pw\n  step2next see", "password: &pw\n  #step2next", "password: &pw\n  [step2next]", "password: &pw\n  step2next:", "password: &pw\n  !step2next", "password: &pw\n  ? step2next", "password: &pw\n  *step2next", "password: &pw\n  !Ref step2next", "password: &pw\n  |\n  step2next", "  password: &pw\n  step2next", "password: &pw\n  required",
		"password: !!str", "密码: !!str", "password: !!str\nuser: step2next", "password: !!str required", "password: !!str ${DB_PASS2}", "password: !!null", "password: !secret db_password2", "password: !Ref DbPassword2", "user: !!str step2next",
		"user: &u step2next", "password: &nbsp; step2next", "echo password & step2next",
	} {
		Forget()
		if got := markedIn(in); len(got) != 0 {
			t.Errorf("%q: found %q", in, got)
		}
	}
	for in, want := range map[string]string{
		"password: *dbpass2":                        "*dbpass2",
		"password: *dbpass2\na: &dbpass3 1":         "*dbpass2",
		"password: *dbpass2\na = b&dbpass2":         "*dbpass2",
		"password: *dbpass2\na: &dbpass2x 1":        "*dbpass2",
		"password: \"*dbpass2\"\na: &dbpass2 1":     "*dbpass2",
		"password: *dbpass2!\na: &dbpass2 1":        "*dbpass2!",
		"password: *dbpass2\nscan(x, &dbpass2);":    "*dbpass2",
		"password: &k9mPq2v17":                      "&k9mPq2v17",
		"password: &k9mPq2v17 is\nthe one of *root": "&k9mPq2v17",
	} {
		if got := strings.Join(markedIn(in), "|"); got != want {
			t.Errorf("%q: found %q, want %q", in, got, want)
		}
	}
	// what the user asked to have masked is, wherever it is
	const in = "a: &dbpass2 1\npassword: *dbpass2"
	if out, n := Mask(in, Options{Secrets: true, Words: []string{"dbpass2"}}); n != 2 {
		t.Errorf("the user's own word: %d masked in %q", n, out)
	}
}

// The local model finds a name after a secret's label too: an alias stays all
// the same.
func TestAnchorsLeftByEveryFinder(t *testing.T) {
	const in = "a: &dbpass2 1\npassword: *dbpass2"
	at := strings.LastIndex(in, "dbpass2")
	for _, f := range []span{{start: at, end: at + 7, kind: "SECRET", by: ByModel}, {start: at - 1, end: at + 7, kind: "SECRET", by: ByModel}, {start: 4, end: 11, kind: "SECRET", by: ByModel}} {
		if got := noAnchors(in, []span{f}); len(got) != 0 {
			t.Errorf("%q stays masked", in[f.start:f.end])
		}
	}
	for _, f := range []span{{start: at, end: at + 7, kind: "TERM", by: ByWord}, {start: 0, end: 1, kind: "SECRET", by: ByModel}, {start: 11, end: 12, kind: "SECRET", by: ByModel}} {
		if got := noAnchors(in, []span{f}); len(got) != 1 {
			t.Errorf("%q isn't masked any more", in[f.start:f.end])
		}
	}
}

// The anchor and its aliases are the same names in what the vendor reads, and
// the password comes back after the anchor, whole or in any pieces.
func TestAnchorsRestored(t *testing.T) {
	const pw = "Rw7#tQz4mK1x"
	const in = "main:\n  password: &dbpass2 " + pw + "\nreplica:\n  password: *dbpass2\nold: {password: *dbpass2, token: &tok2 \"" + pw + "\"}\nnew: {token: *tok2}\n"
	out, n := Mask(in, Options{Secrets: true})
	if n != 2 || placeholderRe.ReplaceAllString(out, "X") != strings.ReplaceAll(in, pw, "X") {
		t.Fatalf("%d masked: %q", n, out)
	}
	if back := Restore(out, false); back != in {
		t.Fatalf("restored %q, want %q", back, in)
	}
	for _, p := range protos(rand.New(rand.NewSource(1))) {
		for k := 1; k <= 40; k++ {
			if got := runStream(p, runeSplits(out, k)); got != in {
				t.Fatalf("%s in pieces of %d: %q", p.name, k, got)
			}
		}
	}
}

// Each anchor's line is read up to the next anchor: ten times as many are ten
// times the reading, not a hundred, and what other lines have isn't read.
func TestAnchorsReadOnce(t *testing.T) {
	read := func(s string) uint64 {
		before := labelledBytes.Load()
		anchoredSpans(s)
		return labelledBytes.Load() - before
	}
	if n := read("password: &pw hunter2pass9\n" + strings.Repeat("host: db-1\n", 1000)); n == 0 || n > 64 {
		t.Errorf("%d bytes read for one line", n)
	}
	for _, s := range []string{"key: &a b, ", "pin: &a &; ", "key: &a ", "password: &pw hunter2pass9\n", "token: &t " + strings.Repeat("x", 200) + " "} {
		few, many := read(strings.Repeat(s, 100)), read(strings.Repeat(s, 1000))
		if few == 0 || many > 11*few+2*maxMarked || many > uint64(2*1000*len(s))+maxMarked {
			t.Errorf("%.30q: %d bytes read for 100, %d for 1000 (%d bytes)", s, few, many, 1000*len(s))
		}
	}
}
