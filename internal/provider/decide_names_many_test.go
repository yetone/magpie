package provider

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Questions and options the vendor would turn away and that come out the
// same are numbered in one pass: a request has room for hundreds of
// thousands, and numbered from 2 each, 16,000 took a minute.
func TestDecideNamesManyAlike(t *testing.T) {
	const n = 20000
	for _, c := range []struct {
		name, via, model string
		key              func(i int) string
		options          bool
	}{
		{"questions to Google", ViaGoogle, GoogleDecision, wordless, false},
		{"questions to a Clef", ViaCloudflare, "@cf/cloudflare/clef-flash", wordless, false},
		{"options to Google", ViaGoogle, GoogleDecision, func(i int) string { return strings.Repeat("x", 130) + fmt.Sprint(i) }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			alike := map[string]any{}
			for i := range n {
				alike[c.key(i)] = nil
			}
			qs := map[string]any{}
			if c.options {
				qs["q"] = map[string]any{"type": "choice", "instructions": "Which?", "criteria": alike}
			} else {
				for k := range alike {
					qs[k] = map[string]any{"type": "noul", "instructions": "So?"}
				}
			}
			body, _ := json.Marshal(map[string]any{"model": c.model, "state": "hi", "questions": qs})
			type result struct {
				names DecideNames
				took  time.Duration
			}
			done := make(chan result, 1)
			go func() {
				at := time.Now()
				_, names := DecideAskNamed(c.via, c.model, body)
				done <- result{names, time.Since(at)}
			}()
			var got result
			select {
			case got = <-done:
			case <-time.After(20 * time.Second):
				t.Fatalf("%d names alike, a body of %d bytes, aren't told apart after 20s", n, len(body))
			}
			t.Logf("%d names, %d bytes: %v", n, len(body), got.took)
			back := got.names.questions
			if c.options {
				back = got.names.options["q"]
			}
			if len(back) != n {
				t.Fatalf("%d of %d names are read back", len(back), n)
			}
			for sent, asked := range back {
				if _, ok := alike[asked]; !ok {
					t.Fatalf("%q is read back as %q, which nothing was named", sent, asked)
				}
				delete(alike, asked)
			}
		})
	}
}

// The numbers are given in the names' order, from 2, past the ones the
// request has itself.
func TestDecideNamesNumbered(t *testing.T) {
	body := `{"model":"m","state":"hi","questions":{"问":{"type":"noul"},"问问":{"type":"noul"},"问问问":{"type":"noul"},"question_2":{"type":"noul"},"a b":{"type":"noul"},"a?b":{"type":"noul"},"a_b_2":{"type":"noul"}}}`
	_, names := DecideAskNamed(ViaGoogle, GoogleDecision, []byte(body))
	want := map[string]string{"question": "问", "question_3": "问问", "question_4": "问问问", "a_b": "a b", "a_b_3": "a?b"}
	if fmt.Sprint(names.questions) != fmt.Sprint(want) {
		t.Fatalf("questions went as %v, want %v", names.questions, want)
	}
	long := strings.Repeat("x", 130)
	cut := strings.Repeat("x", 100) + "…"
	b, _ := json.Marshal(map[string]any{"model": "m", "state": "hi", "questions": map[string]any{"q": map[string]any{"type": "choice",
		"criteria": map[string]any{long + "1": nil, long + "2": nil, long + "3": nil, cut + " (2)": nil}}}})
	_, names = DecideAskNamed(ViaGoogle, GoogleDecision, b)
	want = map[string]string{cut: long + "1", cut + " (3)": long + "2", cut + " (4)": long + "3"}
	if fmt.Sprint(names.options["q"]) != fmt.Sprint(want) {
		t.Fatalf("options went as %v, want %v", names.options["q"], want)
	}
}

// wordless is the i-th of names with no letter or digit a question key may
// have.
func wordless(i int) string {
	var b strings.Builder
	for ; ; i /= 16 {
		b.WriteRune('一' + rune(i%16))
		if i < 16 {
			return b.String()
		}
	}
}
