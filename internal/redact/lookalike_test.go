package redact

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

// misread is p's body as a model may read it off an image: each letter of
// its hash that has a digit look-alike written as that digit, and the
// kind's O as a 0 when withKind.
func misread(p string, withKind bool) string {
	body := p[2 : len(p)-2]
	kind, hash := body[:len(body)-9], body[len(body)-8:]
	digit := map[byte]byte{'l': '1', 'i': '1', 'o': '0', 'z': '2', 's': '5', 'b': '8', 'g': '9', 'q': '9'}
	h := []byte(hash)
	for i, c := range h {
		if d, ok := digit[c]; ok {
			h[i] = d
		}
	}
	if withKind {
		kind = strings.ReplaceAll(kind, "O", "0")
	}
	return kind + "_" + string(h)
}

// imagePassword masks a password as an image's text is masked, one whose
// placeholder has a letter a model reads as a digit, and says it and the
// placeholder.
func imagePassword(t *testing.T) (v, p string) {
	t.Helper()
	Forget()
	t.Cleanup(Forget)
	for i := 0; ; i++ {
		v = fmt.Sprint("radxa-", i)
		p = tag("PASSWORD", v)
		if misread(p, false) != p[2:len(p)-2] {
			return v, placeholder("PASSWORD", v)
		}
	}
}

// rigentei on X: the model read {{PASSWORD_duypn1n2}} off the masked
// image, a 1 for an l, and the answer reached the agent with it in place
// of the password, on every protocol, whole or streamed.
func TestImageReadPlaceholderPutBack(t *testing.T) {
	v, p := imagePassword(t)
	for _, read := range []string{misread(p, false), misread(p, true)} {
		text := "IP：192.168.31.192\n账号：radxa\n密码：被黑色遮挡，遮挡条上显示为 {{" + read + "}}"
		want := strings.Replace(text, "{{"+read+"}}", v, 1)
		if got := Restore(text, false); got != want {
			t.Fatalf("Restore(%q) = %q, want %q", read, got, want)
		}
		if got := Restore("密码 "+strings.ToUpper(read)+" 。", false); got != "密码 "+v+" 。" {
			t.Errorf("no braces, upper case: %q", got)
		}
		for name, body := range map[string]string{
			"anthropic": `{"type":"message","role":"assistant","content":[{"type":"text","text":` + j(text) + `}]}`,
			"chat":      `{"object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":` + j(text) + `}}]}`,
			"responses": `{"object":"response","output":[{"type":"message","content":[{"type":"output_text","text":` + j(text) + `}]}]}`,
			"gemini":    `{"candidates":[{"content":{"role":"model","parts":[{"text":` + j(text) + `}]}}]}`,
			"tool args": `{"choices":[{"message":{"tool_calls":[{"function":{"name":"ssh","arguments":` + j(j(map[string]string{"password": "{{" + read + "}}"})) + `}}]}}]}`,
		} {
			got := string(RestoreJSON([]byte(body)))
			if strings.Contains(got, read) || !strings.Contains(got, v) {
				t.Errorf("%s, %s: %s", read, name, got)
			}
		}
		// streamed, with its braces and without
		bare := "密码是 " + read + " 。"
		r := rand.New(rand.NewSource(1))
		for _, pr := range protos(r) {
			for _, c := range [][2]string{{text, want}, {bare, "密码是 " + v + " 。"}} {
				in, out := c[0], c[1]
				if strings.HasSuffix(pr.name, "tool") {
					in, out = j(map[string]any{"note": in}), j(map[string]any{"note": out})
				}
				for k := 1; k <= 7; k++ {
					if got := runStream(pr, runeSplits(in, k)); got != out {
						t.Fatalf("%s, %s in pieces of %d: %q", read, pr.name, k, got)
					}
				}
				for i := 1; i < len(in); i++ {
					if !utf8.RuneStart(in[i]) {
						continue
					}
					if got := runStream(pr, []string{in[:i], in[i:]}); got != out {
						t.Fatalf("%s, %s cut at %d: %q", read, pr.name, i, got)
					}
				}
			}
		}
	}
}

// Two placeholders that look alike are put back as neither, since which
// one the model meant is unknown; one of another kind, or with a letter
// that looks like no letter of the hash, is no misreading.
func TestLookalikeNeedsOneThatLooksAlike(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	mu.Lock()
	for p, v := range map[string]string{"{{PASSWORD_duypnln2}}": "one", "{{PASSWORD_duypnin2}}": "two", "{{SECRET_kq3ab7xy}}": "three"} {
		values[p], kinds[p[2:len(p)-11]] = v, true
		addLook(p)
	}
	mu.Unlock()
	for _, s := range []string{
		"{{PASSWORD_duypn1n2}}",  // l or i: both are held
		"{{TOKEN_kq3a87xy}}",     // a hash of SECRET's, of another kind
		"{{SECRET_kq3ab7xw}}",    // w looks like no y
		"MAX_RETRY_10000000",     // a word of text
		"{{PASSWORD_duypnln2x}}", // longer than a hash
	} {
		if got := Restore(s, false); got != s {
			t.Errorf("Restore(%q) = %q", s, got)
		}
	}
	if got := Restore("{{SECRET_kq3a87xy}}", false); got != "three" {
		t.Errorf("8 for b: %q", got)
	}
	if got := Restore("{{SECRET_KQ3A87XY}}", false); got != "three" {
		t.Errorf("upper case: %q", got)
	}
}

// What is let go of for room is no longer looked alike: the index is made
// again from what is kept.
func TestLookalikeLetGoWithItsValue(t *testing.T) {
	_, p := imagePassword(t)
	read := misread(p, false)
	mu.Lock()
	delete(values, p)
	reindexLooks()
	n := len(looks)
	mu.Unlock()
	if n != 0 {
		t.Fatalf("looks keeps %d after its value went", n)
	}
	if got := Restore("{{"+read+"}}", false); got != "{{"+read+"}}" {
		t.Fatalf("put back a value let go: %q", got)
	}
}

// heldAs has values hold v as p, just used.
func heldAs(t testing.TB, vs map[string]string) {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	for p, v := range vs {
		values[p], kinds[p[2:len(p)-11]] = v, true
		addLook(p)
		touch(p)
	}
}

// Small models read {{PHONE_asqtskr7}} off a masked screenshot with a letter
// wrong, left out or put in, and typed that into a form instead of the
// number: it is put back on every protocol, whole or streamed.
func TestMiscopiedPlaceholderPutBack(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const v = "+49 40 5550 0119"
	heldAs(t, map[string]string{"{{PHONE_asqtskr7}}": v, "{{PHONE_k3v9x2mq}}": "other", "{{PERSON_asqtskr7}}": "Ilse"})
	for _, read := range []string{
		"{{PHONE_asqtska7}}",   // one wrong
		"{{PHONE_sqtskr7}}",    // one left out
		"{{PHONE_asqtskm}}",    // two of them one
		"{{PHONE_asqtskrr7}}",  // one put in
		"{{PHONE_asqqtskr77}}", // two put in
		"{{PHONE_sqtskr}}",     // two left out
		"{{PH0NE_ASQT5KA7}}",   // one wrong, and what looks alike
		"{{ PHONE_sqtskr7 }}",
	} {
		in, want := "Phone: "+read+" .", "Phone: "+v+" ."
		var missed int
		if got := restore(in, false, nil, &missed); got != want || missed != 0 {
			t.Errorf("Restore(%q) = %q, %d without a value", in, got, missed)
			continue
		}
		body := `{"type":"message","role":"assistant","content":[{"type":"tool_use","id":"a","name":"act","input":{"text":` + j(in) + `}}]}`
		if got := string(RestoreJSON([]byte(body))); !strings.Contains(got, v) {
			t.Errorf("a whole reply: %s", got)
		}
		r := rand.New(rand.NewSource(1))
		for _, pr := range protos(r) {
			in, want := in, want
			if strings.HasSuffix(pr.name, "tool") {
				in, want = j(map[string]any{"note": in}), j(map[string]any{"note": want})
			}
			for i := 1; i < len(in); i++ {
				if got := runStream(pr, []string{in[:i], in[i:]}); got != want {
					t.Fatalf("%s, %s cut at %d: %q", read, pr.name, i, got)
				}
			}
			if got := runStream(pr, runeSplits(in, 1)); got != want {
				t.Fatalf("%s, %s letter by letter: %q", read, pr.name, got)
			}
		}
	}
}

// What isn't near one placeholder of its kind, and one only, stays as the
// model wrote it: a value put in its place would be somebody else's.
func TestMiscopiedNeedsOneThatIsNear(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	heldAs(t, map[string]string{
		"{{PHONE_asqtskr7}}": "one",
		"{{TOKEN_kq3ab7xy}}": "two", "{{TOKEN_kq3ac7xw}}": "three",
	})
	for _, s := range []string{
		"{{PHONE_sqtsksr}}",     // three slips
		"{{PHONE_mnpqrtvw}}",    // of a value not held
		"{{PHONE_verified}}",    // a template's own
		"{{TOKEN_kq3ad7xy}}",    // near two
		"{{TOKEN_asqtska7}}",    // near one of another kind
		"{{OFFICE_asqtskr7}}",   // of no kind there is
		"PHONE_asqtska7",        // in no braces
		"{PHONE_asqtska7}",      // in one
		"{{PHONE_asqtska7} on",  // in one on a side
		"or {PHONE_asqtska7}}",  // or the other
		"{{PHONE_asqtskr7abc}}", // more letters than two too many
	} {
		if got := Restore(s, false); got != s {
			t.Errorf("Restore(%q) = %q", s, got)
		}
		body := `{"content":[{"type":"text","text":` + j(s) + `}]}`
		if got := string(RestoreJSON([]byte(body))); got != body {
			t.Errorf("a whole reply with %q: %s", s, got)
		}
	}
	var missed int
	restore("{{PHONE_mnpqrtvw}} {{PHONE_asqtska7}}", false, nil, &missed)
	if missed != 1 {
		t.Errorf("%d counted as without a value, want 1", missed)
	}

	// one no longer used lately is what no model has before it
	mu.Lock()
	clock += lately
	mu.Unlock()
	if got := Restore("{{PHONE_asqtska7}}", false); got != "{{PHONE_asqtska7}}" {
		t.Errorf("one used long ago is put back: %q", got)
	}
	if got := Restore("{{PHONE_asqtskr7}}", false); got != "one" {
		t.Errorf("one copied right is put back however long ago it was used: %q", got)
	}

	// nor is one whose value was let go
	heldAs(t, map[string]string{"{{PHONE_asqtskr7}}": "one"})
	mu.Lock()
	delete(values, "{{PHONE_asqtskr7}}")
	mu.Unlock()
	if got := Restore("{{PHONE_asqtska7}}", false); got != "{{PHONE_asqtska7}}" {
		t.Errorf("one let go of is put back: %q", got)
	}
}

// BenchmarkMiscopied is a miscopied placeholder looked for with as many
// values held as there can be.
func BenchmarkMiscopied(b *testing.B) {
	Forget()
	b.Cleanup(Forget)
	mu.Lock()
	for i := range maxValues {
		p := fmt.Sprintf("{{PHONE_%08d}}", i)
		values[p] = p
		touch(p)
	}
	mu.Unlock()
	heldAs(b, map[string]string{"{{PHONE_asqtskr7}}": "one"})
	for b.Loop() {
		if Restore("{{PHONE_asqtska7}}", false) != "one" {
			b.Fatal("not put back")
		}
	}
}
