package redact

import (
	"fmt"
	"math/rand"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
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
	asked := []string{p}
	for _, read := range []string{misread(p, false), misread(p, true)} {
		text := "IP：192.168.31.192\n账号：radxa\n密码：被黑色遮挡，遮挡条上显示为 {{" + read + "}}"
		want := strings.Replace(text, "{{"+read+"}}", v, 1)
		if got := restore(givenOf(asked), text, false, nil, nil); got != want {
			t.Fatalf("Restore(%q) = %q, want %q", read, got, want)
		}
		if got := restore(givenOf(asked), "密码 "+strings.ToUpper(read)+" 。", false, nil, nil); got != "密码 "+v+" 。" {
			t.Errorf("no braces, upper case: %q", got)
		}
		for name, body := range map[string]string{
			"anthropic": `{"type":"message","role":"assistant","content":[{"type":"text","text":` + j(text) + `}]}`,
			"chat":      `{"object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":` + j(text) + `}}]}`,
			"responses": `{"object":"response","output":[{"type":"message","content":[{"type":"output_text","text":` + j(text) + `}]}]}`,
			"gemini":    `{"candidates":[{"content":{"role":"model","parts":[{"text":` + j(text) + `}]}}]}`,
			"tool args": `{"choices":[{"message":{"tool_calls":[{"function":{"name":"ssh","arguments":` + j(j(map[string]string{"password": "{{" + read + "}}"})) + `}}]}}]}`,
		} {
			got := wholeGiven(asked, body)
			if strings.Contains(got, read) || !strings.Contains(got, v) {
				t.Errorf("%s, %s: %s", read, name, got)
			}
			// without its braces (lookHeld)
			got = wholeGiven(asked, strings.ReplaceAll(body, "{{"+read+"}}", read))
			if strings.Contains(got, read) || !strings.Contains(got, v) {
				t.Errorf("%s, %s, no braces: %s", read, name, got)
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
					if got := runStreamGiven(pr, asked, runeSplits(in, k)); got != out {
						t.Fatalf("%s, %s in pieces of %d: %q", read, pr.name, k, got)
					}
				}
				for i := 1; i < len(in); i++ {
					if !utf8.RuneStart(in[i]) {
						continue
					}
					if got := runStreamGiven(pr, asked, []string{in[:i], in[i:]}); got != out {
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
	}
	mu.Unlock()
	restored := func(s string) string {
		return restore(givenOf([]string{"{{PASSWORD_duypnln2}}", "{{SECRET_kq3ab7xy}}", "{{PASSWORD_duypnin2}}"}), s, false, nil, nil)
	}
	for _, s := range []string{
		"{{PASSWORD_duypn1n2}}",  // l or i: both are held
		"{{TOKEN_kq3a87xy}}",     // a hash of SECRET's, of another kind
		"SECRET_kq3ab7xw",        // w looks like no y
		"MAX_RETRY_10000000",     // a word of text
		"{{PASSWORD_duypnln2x}}", // longer than a hash
	} {
		if got := restored(s); got != s {
			t.Errorf("Restore(%q) = %q", s, got)
		}
	}
	if got := restored("{{SECRET_kq3a87xy}}"); got != "three" {
		t.Errorf("8 for b: %q", got)
	}
	if got := restored("{{SECRET_KQ3A87XY}}"); got != "three" {
		t.Errorf("upper case: %q", got)
	}
}

// What is let go of for room is no longer looked alike.
func TestLookalikeLetGoWithItsValue(t *testing.T) {
	v, p := imagePassword(t)
	read := "{{" + misread(p, false) + "}}"
	g := givenOf([]string{p})
	if got := restore(g, read, false, nil, nil); got != v {
		t.Fatalf("not put back: %q", got)
	}
	mu.Lock()
	delete(values, p)
	mu.Unlock()
	if got := restore(g, read, false, nil, nil); got != read {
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
	asked := []string{"{{PHONE_k3v9x2mq}}", "{{PERSON_asqtskr7}}", "{{PHONE_asqtskr7}}"}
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
		if got := restore(givenOf(asked), in, false, nil, &missed); got != want || missed != 0 {
			t.Errorf("Restore(%q) = %q, %d without a value", in, got, missed)
			continue
		}
		body := `{"type":"message","role":"assistant","content":[{"type":"tool_use","id":"a","name":"act","input":{"text":` + j(in) + `}}]}`
		if got := wholeGiven(asked, body); !strings.Contains(got, v) {
			t.Errorf("a whole reply: %s", got)
		}
		r := rand.New(rand.NewSource(1))
		for _, pr := range protos(r) {
			in, want := in, want
			if strings.HasSuffix(pr.name, "tool") {
				in, want = j(map[string]any{"note": in}), j(map[string]any{"note": want})
			}
			for i := 1; i < len(in); i++ {
				if got := runStreamGiven(pr, asked, []string{in[:i], in[i:]}); got != want {
					t.Fatalf("%s, %s cut at %d: %q", read, pr.name, i, got)
				}
			}
			if got := runStreamGiven(pr, asked, runeSplits(in, 1)); got != want {
				t.Fatalf("%s, %s letter by letter: %q", read, pr.name, got)
			}
		}
	}
}

// wholeGiven is a whole reply as the agent gets it, for a request that had
// given put in it.
func wholeGiven(given []string, reply string) string {
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json")
	w := NewWriter(rec)
	w.Given(given)
	w.Write([]byte(reply))
	w.Finish()
	return rec.Body.String()
}

// What values holds is of everyone magpie answers. Somebody with a key to
// the gateway could have a model repeat {{PASSWORD_…}} after {{PASSWORD_…}}
// they made up, and one near another person's came back as that person's
// password: only one put in the request itself is put back for one that is
// near, or looks alike.
func TestMiscopiedOnlyOfItsOwnRequest(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	heldAs(t, map[string]string{"{{PASSWORD_asqtskr7}}": "hunter2", "{{PASSWORD_k3v7x2mq}}": "mine"})
	for _, guess := range []string{"{{PASSWORD_asqtska7}}", "{{PASSWORD_a5q75kr7}}", "{{PASSWORD_a59tskr7}}"} {
		// a bare one is put back too, when it looks the same (lookHeld)
		for _, said := range []string{guess + " or {{PASSWORD_k3v7x2ma}}", strings.Trim(guess, "{}") + " or {{PASSWORD_k3v7x2ma}}"} {
			reply := func(s string) string { return `{"content":[{"type":"text","text":` + j(s) + `}]}` }
			for name, c := range map[string]struct {
				given []string
				want  string
			}{
				"nothing masked": {nil, said},
				"one masked":     {[]string{"{{PASSWORD_k3v7x2mq}}"}, strings.Replace(said, "{{PASSWORD_k3v7x2ma}}", "mine", 1)},
				"a made-up key":  {[]string{"sk-proj-asqtskr7asqtskr7"}, said},
			} {
				if got := wholeGiven(c.given, reply(said)); got != reply(c.want) {
					t.Errorf("%s: %s", name, got)
				}
				for _, pr := range protos(rand.New(rand.NewSource(1))) {
					if got := runStreamGiven(pr, c.given, []string{said[:15], said[15:]}); got != c.want {
						t.Errorf("%s, %s: %s", name, pr.name, got)
					}
				}
			}
			if got := Restore(said, false); got != said {
				t.Errorf("with no request known: %s", got)
			}
			if got := string(RestoreJSON([]byte(reply(said)))); got != reply(said) {
				t.Errorf("with no request known: %s", got)
			}
		}
	}
	// one copied right is put back as ever: a turn may go on from what the
	// vendor holds, and have none of it itself
	if got := wholeGiven(nil, `{"text":"{{PASSWORD_asqtskr7}}"}`); got != `{"text":"hunter2"}` {
		t.Errorf("one copied right: %s", got)
	}
}

// A reply full of made-up placeholders has nearMost of them looked for,
// each once however often it is written, and a request's last givenMost
// placeholders are what they are looked for in.
func TestMiscopiedIsBounded(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	name := func(i int) string {
		b := []byte("aaaaaaaa")
		for at := 7; i > 0; at-- {
			b[at] = "abcdefgh"[i%8]
			i /= 8
		}
		return "{{PHONE_" + string(b) + "}}"
	}
	const own, off, off2 = "{{PHONE_wxyzqrtu}}", "{{PHONE_wxyzqrta}}", "{{PHONE_wxyzqrtc}}"
	heldAs(t, map[string]string{own: "one"})
	g := givenOf([]string{own})
	var b strings.Builder
	for i := range nearMost - 1 {
		b.WriteString(name(i) + name(i) + " ")
	}
	if got := restore(g, b.String()+off, false, nil, nil); got != b.String()+"one" {
		t.Errorf("the %dth: %s", nearMost, got[len(got)-40:])
	}
	if got := restore(g, off+" "+off2, false, nil, nil); got != "one "+off2 {
		t.Errorf("after the %dth: %s", nearMost, got)
	}

	var ps []string
	for i := range givenMost {
		ps = append(ps, name(i), name(i))
	}
	near := func(ps []string) string { return restore(givenOf(ps), off, false, nil, nil) }
	if got := near(append(slices.Clone(ps), own)); got != "one" {
		t.Errorf("the last of many isn't found: %s", got)
	}
	if got := near(append([]string{own}, ps...)); got != off {
		t.Errorf("one before the last %d is found: %s", givenMost, got)
	}

	// a word of nothing but _ was walked back from each of them
	reply := `{"text":"` + strings.Repeat("a_", 400_000) + `"}`
	done := make(chan string, 1)
	go func() { done <- wholeGiven([]string{own}, reply) }()
	select {
	case got := <-done:
		if got != reply {
			t.Error("a long word is changed")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a long word takes the square of its length")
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
	asked := []string{"{{PHONE_asqtskr7}}", "{{TOKEN_kq3ab7xy}}", "{{TOKEN_kq3ac7xw}}"}
	restored := func(s string) string { return restore(givenOf(asked), s, false, nil, nil) }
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
		if got := restored(s); got != s {
			t.Errorf("Restore(%q) = %q", s, got)
		}
		body := `{"content":[{"type":"text","text":` + j(s) + `}]}`
		if got := wholeGiven(asked, body); got != body {
			t.Errorf("a whole reply with %q: %s", s, got)
		}
	}
	var missed int
	restore(givenOf(asked), "{{PHONE_mnpqrtvw}} {{PHONE_asqtska7}}", false, nil, &missed)
	if missed != 1 {
		t.Errorf("%d counted as without a value, want 1", missed)
	}

	// nor is one whose value was let go
	heldAs(t, map[string]string{"{{PHONE_asqtskr7}}": "one"})
	mu.Lock()
	delete(values, "{{PHONE_asqtskr7}}")
	mu.Unlock()
	if got := restored("{{PHONE_asqtska7}}"); got != "{{PHONE_asqtska7}}" {
		t.Errorf("one let go of is put back: %q", got)
	}
}

// BenchmarkMiscopied is a miscopied placeholder looked for among as many
// as a request's can be.
func BenchmarkMiscopied(b *testing.B) {
	Forget()
	b.Cleanup(Forget)
	heldAs(b, map[string]string{"{{PHONE_asqtskr7}}": "one"})
	ps := []string{"{{PHONE_asqtskr7}}"}
	for i := range givenMost - 1 {
		ps = append(ps, fmt.Sprintf("{{PHONE_%08s}}", strings.NewReplacer("0", "x", "1", "y").Replace(fmt.Sprintf("%08o", i))))
	}
	for b.Loop() {
		if restore(givenOf(ps), "{{PHONE_asqtska7}}", false, nil, nil) != "one" {
			b.Fatal("not put back")
		}
	}
}
