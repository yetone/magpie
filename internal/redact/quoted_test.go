package redact

import (
	"encoding/json"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

// besideNewlines are values of every kind as they stand at the start of a
// line; the part that must not go is after the |, or all of it.
func besideNewlines() []string {
	return []string{
		openaiKey, ghToken, "AIza" + wordKey(35), "AKIA" + strings.ToUpper(hexKey(16)), "tvly-dev-" + wordKey(32),
		"7123456789:AA" + wordKey(33), "eyJ" + wordKey(30) + ".eyJ" + wordKey(40) + "." + wordKey(43),
		"api_key=|" + wordKey(32), "password: |hunter2-Correct9", "OPENAI_API_KEY=|" + wordKey(40), "key = |" + wordKey(32),
		"Authorization: Bearer |" + wordKey(40),
		"13800138000", "4111111111111111", "|jane.roe@corp-mail.cn", "11010519491231002X", "52.14.201.77",
		"ssn: |536-90-4399", "passport no. |E12345678", "date of birth: |1987-03-14", "/Users/|janeroe42/work",
		"ssh |janeroe42@build-7.corp.internal",
	}
}

// What a tool printed holds JSON text more often than not, and the n of a
// newline written \n in it was read as the first letter of the word after
// it: a key, a phone number or a name at the start of a line went to the
// vendor as it was, while the same line with a space there was masked.
func TestValuesAfterAnEscapeAreMasked(t *testing.T) {
	t.Cleanup(Forget)
	o := Options{Secrets: true, Personal: true, Kinds: map[string]bool{"home": true, "userhost": true, "ip": true}}
	for _, v := range besideNewlines() {
		tried := 0
		name, value, ok := strings.Cut(v, "|")
		if !ok {
			name, value = "", v
		}
		in := name + value
		// the part of a path or a login that is the value
		if i := strings.Index(value, "/work"); i > 0 {
			value = value[:i]
		}
		if i := strings.Index(value, "@build"); i > 0 {
			value = value[:i]
		}
		for _, sep := range []string{"\n", "\t", "\r\n", "<", "\x1b[1;32m"} {
			for _, deep := range []int{1, 2} {
				Forget()
				text := "first line" + sep + in + "\nlast line"
				if n := masked(t, text, value, o); !n {
					continue // not one this rule takes there even with a real newline
				}
				tried++
				Forget()
				quoted := text
				for range deep {
					b, _ := json.Marshal(map[string]string{"text": quoted})
					quoted = string(b)
				}
				for where, body := range map[string]map[string]any{
					"a tool message": {"role": "tool", "tool_call_id": "call_1", "content": "ran it: " + quoted},
					"a tool_result": {"role": "user", "content": []any{map[string]any{
						"type": "tool_result", "tool_use_id": "toolu_1", "content": quoted}}},
					"a message": {"role": "user", "content": "I got " + quoted},
				} {
					raw, _ := json.Marshal(map[string]any{"messages": []any{body}})
					out, _ := MaskJSON(raw, o)
					if strings.Contains(unmarked(string(out)), value) {
						t.Errorf("%q after %q, %d deep, in %s: went unmasked", v, sep, deep, where)
					}
					if got := RestoreJSON(out); string(got) != string(raw) {
						t.Errorf("%q after %q in %s: put back as %.300s", v, sep, where, got)
					}
				}
			}
		}
		if tried < 4 {
			t.Errorf("%q is masked after a real newline, tab or colour %d times of 10: the test's value isn't shaped as a real one", v, tried)
		}
	}
}

// masked says value is masked in text as it is.
func masked(t *testing.T, text, value string, o Options) bool {
	t.Helper()
	out, _ := Mask(text, o)
	return !strings.Contains(unmarked(out), value)
}

// A value known from an earlier message, and a word the user asked for,
// are found after an escaped newline too.
func TestKnownValuesAndWordsAfterAnEscape(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	secret := wordKey(24)
	Mask("password: "+secret, Options{Secrets: true})
	quoted := `{"text":"a\n` + secret + `\nb"}`
	if out, _ := Mask(quoted, Options{Secrets: true}); strings.Contains(out, secret) {
		t.Errorf("known before, went as %q", out)
	}
	out, _ := Mask(`{"text":"a\nBluebird\nb, Bluebirds"}`, Options{Words: []string{"Bluebird"}, WordsWhole: true})
	if strings.Contains(out, `\nBluebird\n`) || !strings.Contains(out, "Bluebirds") {
		t.Errorf("the user's word: %q", out)
	}
}

// Letters that only look like an escape's end nothing.
func TestAfterEscape(t *testing.T) {
	for in, want := range map[string]bool{
		`\n|x`: true, `\\n|x`: true, `\t|x`: true, `\u003c|x`: true, `\x0a|x`: true, `a%0A|x`: true,
		"\x1b[0m|x": true, `\u001b[1;32m|x`: true, `\x1b[38;5;1m|x`: true, `\033[m|x`: true,
		`n|x`: false, `an|x`: false, `|x`: false, `\d|x`: false, `\u00zz|x`: false, `003c|x`: false,
		`[0m|x`: false, `arr[0m|x`: false, `m|x`: false, `5%0|x`: false, `%zz|x`: false,
	} {
		a := strings.IndexByte(in, '|')
		if got := afterEscape(in[:a]+in[a+1:], a); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

// The other ways a value is written for a program to read: its name in
// \u escapes, as Python's json.dumps writes 密码; its = as \u003d, as Gson
// does; its slashes as \/, as PHP does; an address in an address; a
// colour between a name and its value.
func TestValuesInEscapedTextAreMasked(t *testing.T) {
	t.Cleanup(Forget)
	k := wordKey(32)
	for _, c := range []struct{ in, value string }{
		{`{"text": "\u5bc6\u7801\uff1ahunter2pass"}`, "hunter2pass"},
		{`{"text":"api_key\u003d` + k + `"}`, k},
		{`{"dsn":"postgres:\/\/app:hunter2pass@db.corp.internal\/main"}`, "hunter2pass"},
		{"https://sso.example.com/login?next=https%3A%2F%2Fapi.example.com%2Fcb%3Faccess_token%3D" + k + "%26state%3D1", k},
		{"https://sso.example.com/login?next=https%3A%2F%2Fapi.example.com%2Fcb%3Fkey%3D" + openaiKey, openaiKey},
		{"\x1b[33mDB_PASSWORD\x1b[0m=\x1b[32mhunter2pass\x1b[0m", "hunter2pass"},
		{`\x1b[33mDB_PASSWORD\x1b[0m=\x1b[32mhunter2pass\x1b[0m`, "hunter2pass"},
		{`{"env":"{\"a\":\"{\\\"client_secret\\\":\\\"` + k + `\\\"}\"}"}`, k},
	} {
		Forget()
		out, n := Mask(c.in, Options{Secrets: true, Personal: true})
		if n == 0 || strings.Contains(unmarked(out), c.value) {
			t.Errorf("%q: %d masked, %q", c.in, n, out)
		}
		if got := Restore(out, false); got != c.in {
			t.Errorf("%q: put back as %q", c.in, got)
		}
	}
}

// What only looks escaped is read as it stands: a home folder that starts
// as a newline does, a batch file's variable, a format, a regexp.
func TestTextThatLooksEscaped(t *testing.T) {
	t.Cleanup(Forget)
	o := Options{Secrets: true, Personal: true, Kinds: map[string]bool{"home": true}}
	Forget()
	if out, _ := Mask(`dir C:\Users\nkato\temp`, o); strings.Contains(out, "nkato") || !strings.HasSuffix(out, `\temp`) {
		t.Errorf("a home folder: %q", out)
	}
	for _, in := range []string{
		"set P=%DB_PASS2%", `printf("%02x%02x\n", a, b)`, `C:\temp\new\table.txt`, `\d{4}-\d{2}\b`, "100% sure", `\`, "%", "\x1b", `\u12`, `\x`,
	} {
		if out, n := Mask("run "+in, o); n != 0 {
			t.Errorf("%q: %d masked, %q", in, n, out)
		}
	}
}

// Places in the view are the same places in the text.
func TestQuotedViewPlaces(t *testing.T) {
	in := `a\nbc\\\"d\u5bc6e%3Df` + "\x1b[1;31mg"
	view, at := quotedView(in)
	if want := "a\nbc\"d密e=f g"; view != want {
		t.Fatalf("read as %q, want %q", view, want)
	}
	for _, c := range "abcdefg" {
		p, want := strings.IndexRune(view, c), strings.LastIndexByte(in, byte(c))
		if c == 'b' {
			want = strings.Index(in, "bc")
		}
		if c == 'c' {
			want = strings.Index(in, "bc") + 1
		}
		if got := at.raw(p); got != want {
			t.Errorf("%c: at %d, want %d", c, got, want)
		}
	}
	if view, at := quotedView("no escape: 100% of C:\\dir"); at != nil {
		t.Errorf("read as %q", view)
	}
}

func BenchmarkQuotedText(b *testing.B) {
	lines, _ := json.Marshal(strings.Repeat("func main() { fmt.Println(\"hello\") }\n", 6000))
	s := string(lines)
	b.SetBytes(int64(len(s)))
	for i := range b.N {
		Mask(s+strings.Repeat(" ", i%7), Options{Secrets: true, Personal: true})
	}
}

// TestManyValuesInEscapedText: a text of four times the values takes about
// four times as long, not sixteen. A tool that prints a megabyte of them held
// the request for twenty seconds.
func TestManyValuesInEscapedText(t *testing.T) {
	took := func(n int) time.Duration {
		defer Forget()
		text := strings.Repeat(`-----BEGIN PRIVATE KEY----- MIIEvQIBADANBgkqhkiG\n`, n)
		began := time.Now()
		if _, found := Mask(text, Options{Secrets: true}); found != n {
			t.Fatalf("%d of %d masked", found, n)
		}
		return time.Since(began)
	}
	var few, many time.Duration
	for range 6 { // a busy computer holds one of them up, not all
		few, many = took(5_000), took(20_000)
		if many < 9*few {
			return
		}
	}
	t.Errorf("5,000 values took %v, 20,000 took %v", few, many)
}

// quotedSpansReference is quotedSpans as it was first written: every value
// found held against every other.
func quotedSpansReference(raw string, found []span, o Options, escaped bool) []span {
	view, at := quotedView(raw)
	if at == nil {
		return found
	}
	more := at.inText(notSecrets(view, slices.Clone(ruleSpans(view, o))))
	if len(more) == 0 {
		return found
	}
	if escaped {
		more = inStrings(raw, outsideEscapes(raw, more))
	}
	edge := func(p int) int {
		if i, ok := slices.BinarySearch(at.raws, p); ok {
			return at.heads[i] + 1
		}
		return p
	}
	more = slices.DeleteFunc(more, func(m span) bool {
		return slices.ContainsFunc(found, func(f span) bool { return m.start == f.start && !slices.Contains(at.heads, f.end) })
	})
	found = slices.DeleteFunc(slices.Clone(found), func(f span) bool {
		return slices.ContainsFunc(more, func(m span) bool { return m.start > f.start && m.end >= f.end && edge(m.start) <= f.start })
	})
	return append(found, more...)
}

func TestQuotedSpansMatchesReference(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	parts := []string{`\n`, `\\n`, `\t`, `\u0026`, `\u003c`, `\`, `"`, ` `, `n`, `jane@corp.cn`, `13912345678`, `ghp_16C7e42F292c6912E7710c838347Ae178B4a`, `password=Xk29fLmQ81`, `password=`, `Xk29fLmQ81`, `https://u:Xk29fLmQ81@h.cn/`, `-----BEGIN PRIVATE KEY-----`, `MIIEvQIBADANBgkqhkiG`, `-----END PRIVATE KEY-----`, `{"a":"`, `"}`, `\"`, `C:\Users\nick`, `token: `, `AKIAIOSFODNN7EXAMPLQ`, `,`, "\n"}
	o := Options{Secrets: true, Personal: true}
	added, replaced := 0, 0
	for range 20_000 {
		var b strings.Builder
		for range 2 + r.Intn(9) {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		s := b.String()
		for _, esc := range []bool{false, true} {
			f := notSecrets(s, slices.Clone(ruleSpans(s, o)))
			x, y := quotedSpans(s, slices.Clone(f), o, esc), quotedSpansReference(s, slices.Clone(f), o, esc)
			if len(x) > len(f) {
				added++
			}
			if len(f) > 0 && len(x) > 0 && !slices.Contains(x, f[0]) {
				replaced++
			}
			if !slices.Equal(x, y) {
				t.Fatalf("%q %v\nnew %v\nold %v", s, esc, x, y)
			}
		}
	}
	if added < 5_000 || replaced < 300 {
		t.Errorf("only %d texts had a value added, %d one replaced", added, replaced)
	}
}
