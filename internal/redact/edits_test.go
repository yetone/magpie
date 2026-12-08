package redact

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// jsonEscapedLen is the length writeJSONEscaped writes, for every byte it
// escapes: withEdits sizes MaskJSON's one output buffer by it, and a short
// count grows the buffer again, a long one leaves it with room unused.
func TestJSONEscapedLen(t *testing.T) {
	cases := []string{
		"", "plain", `a"b\c`, "\b\f\n\r\t", "\x00\x01\x1f\x7f",
		"中文 текст", "line para ", "bad \xff\xfe byte", "\xe2\x80",
		"{{EMAIL_ab12cd34}}", strings.Repeat("é\"\n", 100),
	}
	for c := 0; c < 256; c++ {
		cases = append(cases, string([]byte{byte(c)}), "x"+string([]byte{byte(c)})+"y")
	}
	for _, s := range cases {
		var b bytes.Buffer
		writeJSONEscaped(&b, s)
		if got := jsonEscapedLen(s); got != b.Len() {
			t.Errorf("%q: counted %d, written %d", s, got, b.Len())
		}
	}
}

// MaskJSON writes its answer once, into a buffer of the length it takes:
// the said, the tool definitions and a signed block are each walked over
// the body as it came, not over a copy the walk before wrote.
func TestMaskJSONWritesOnce(t *testing.T) {
	body := []byte(`{"model":"m","tools":[{"name":"t","description":"mail ops@example.com"}],` +
		`"messages":[{"role":"user","content":"mail me at someone@example.com or call 13800138000"},` +
		`{"role":"assistant","content":[{"type":"thinking","thinking":"someone@example.com","signature":"c2ln"}]}]}`)
	out, n := MaskJSON(body, Options{Secrets: true, Personal: true})
	if n == 0 || bytes.Contains(out, []byte("call 13800138000")) {
		t.Fatalf("nothing masked: %s", out)
	}
	if cap(out) != len(out) {
		t.Fatalf("answer of %d bytes in a buffer of %d", len(out), cap(out))
	}
}

// personModel is a model that finds every "Ada Lovelace" as a person.
func personModel(ts []string) [][]Found {
	got := make([][]Found, len(ts))
	for i, t := range ts {
		for off := 0; ; {
			j := strings.Index(t[off:], "Ada Lovelace")
			if j < 0 {
				break
			}
			got[i] = append(got[i], Found{Start: off + j, End: off + j + len("Ada Lovelace"), Label: "private_person", Score: 0.99})
			off += j + 1
		}
	}
	return got
}

// The walk that masks gives each string the text the model's walk read
// of it, not one unescaped again: the same text, at the same place, in a
// body with strings escaped and not, skipped and not, and masked by the
// model and the rules both.
func TestMaskJSONMasksWhatTheModelRead(t *testing.T) {
	body := []byte(`{"model":"m","tools":[{"name":"t","description":"Run a tool"}],"messages":[` +
		`{"role":"user","content":"plain Ada Lovelace"},` +
		`{"role":"user","content":"esc\n\"Ada Lovelace\" \u00e9 ada.l@proton.me"},` +
		`{"role":"user","content":[{"type":"image","source":{"type":"base64","data":"data:image/png;base64,AAAA"}},{"type":"text","text":"tab\tAda Lovelace"}]},` +
		`{"role":"assistant","content":[{"type":"thinking","thinking":"Ada Lovelace","signature":"c2ln"},{"type":"tool_use","id":"x","name":"t","input":{"who":"Ada Lovelace","n":1}}]}]}`)
	Forget()
	out, n := MaskJSON(body, Options{Secrets: true, Personal: true, Model: personModel})
	if bytes.Contains(out, []byte("plain Ada")) || bytes.Contains(out, []byte(`\"Ada`)) || bytes.Contains(out, []byte(`\tAda`)) ||
		bytes.Contains(out, []byte("ada.l@")) || !bytes.Contains(out, []byte("\u00e9")) {
		t.Fatalf("n %d: %s", n, out)
	}
	if !bytes.Contains(out, []byte(`"description":"Run a tool"`)) || !bytes.Contains(out, []byte(`"data":"data:image/png;base64,AAAA"`)) {
		t.Fatalf("a definition or an image changed: %s", out)
	}
	var v any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// A string in a definition that is also a tool call's arguments (a tool's
// example call) is masked by the walk of what is said, and then given to
// the definitions' walk as that walk left it: masked once, in one place,
// and the body still JSON.
func TestMaskJSONDefinitionArgsMaskedOnce(t *testing.T) {
	Forget()
	body := []byte(`{"model":"m","tools":[{"name":"login","description":"Log in",` +
		`"input_examples":[{"type":"tool_use","name":"login","input":{"password":"Tr0ub4dor&3xyzzy-horse"}}]}],` +
		`"messages":[{"role":"user","content":"log in"}]}`)
	out, n := MaskJSON(body, Options{Secrets: true, Personal: true})
	var v any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if bytes.Contains(out, []byte("Tr0ub4dor")) || n != 1 || bytes.Count(out, []byte("{{")) != 1 {
		t.Fatalf("n %d: %s", n, out)
	}
}

// BenchmarkMaskSignedSession is BenchmarkMaskLongSession's Claude Code
// session with an address the user gave, and that the model's signed
// thinking names too: the thinking is masked as well, a third walk that
// changes the body.
func BenchmarkMaskSignedSession(b *testing.B) {
	for _, model := range []bool{false, true} {
		name := "rules"
		if model {
			name = "model"
		}
		b.Run(name, func(b *testing.B) {
			Forget()
			resetRuleMemo()
			o := Options{Secrets: true, Personal: true, Route: "anthropic"}
			if model {
				o.Model = func(ts []string) [][]Found { return make([][]Found, len(ts)) }
			}
			mk := func(n int) []byte {
				body := claudeSession(n, 4)
				body = bytes.ReplaceAll(body, []byte("fix the failing webhook retry"), []byte("fix the failing webhook retry, mail ada.l@proton.me"))
				return bytes.ReplaceAll(body, []byte("I should grep for the webhook handler"), []byte("I should mail ada.l@proton.me about the webhook handler"))
			}
			MaskJSON(mk(60), o)
			body := mk(61)
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				MaskJSON(body, o)
			}
		})
	}
}
