package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"strings"
	"testing"
)

// fieldsDecoded is what withFields, withoutFields and asCompletionTokens
// wrote when they decoded the body and encoded it again: with edit done to
// the decoded object, <, > and & escaped when html, and body itself when it
// can't be decoded or edit has nothing to do.
func fieldsDecoded(body []byte, html bool, edit func(m map[string]any) bool) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil || m == nil || !edit(m) {
		return body
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(html)
	if enc.Encode(m) != nil {
		return body
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// tidyJSON makes JSON as clients write it and as they shouldn't: keys
// twice and out of order, every escape, text that isn't UTF-8, spaces
// anywhere, and now and then a byte too many or too few.
type tidyJSON struct{ *rand.Rand }

func (r tidyJSON) space() string {
	if r.Intn(5) > 0 {
		return ""
	}
	return []string{" ", "\n", "\t ", "\r\n"}[r.Intn(4)]
}

func (r tidyJSON) text() string {
	bits := []string{
		"a", "model", "plain words that go on for a while", "<b>&</b>", `\"`, `\\`, `\/`, `\b\f\n\r\t`,
		`\u0001`, `\u001f`, `\u007f`, `\u0041`, `\u003c\u003e\u0026`, `\u0022`, `\u005C`, `\u000a`, `\u2028`, `\u2029`,
		`\u4e2d`, `\ud83d\ude00`, `\uD83D\uDE00`, `\ud83d`, `\ude00`, `\ud83dx`, `\ud83d\u0041`, `\ud83d\n`, `\ufffd`,
		"中文字", "é", "ࠀ", "한국어", "\u2028", "\u2029", "\u2027", "😀", "\ufffd", "\x7f",
		"\xff", "\xe4\xb8", "\xc0\x80", "\xed\xa0\x80", "\xf0\x9f", "\xe4\xb8\"", "\xe2\x80", "\xe0\x80\x80",
		"12345678", "1234567", `1234567\n`,
	}
	var b strings.Builder
	b.WriteByte('"')
	for range r.Intn(4) {
		s := bits[r.Intn(len(bits))]
		if strings.HasSuffix(s, `"`) && !strings.HasSuffix(s, `\"`) {
			s = s[:len(s)-1]
		}
		b.WriteString(s)
	}
	b.WriteByte('"')
	return b.String()
}

func (r tidyJSON) key() string {
	if r.Intn(6) == 0 {
		return r.text()
	}
	return []string{`"model"`, `"messages"`, `"max_tokens"`, `"max_completion_tokens"`, `"a"`, `"b"`, `"mod\u0065l"`, `""`, `"\u0061"`, `"B"`, `"a<"`, `"中"`}[r.Intn(12)]
}

func (r tidyJSON) object(depth int) string {
	var b strings.Builder
	b.WriteString("{" + r.space())
	for i := range r.Intn(6) {
		if i > 0 {
			b.WriteString("," + r.space())
		}
		b.WriteString(r.key() + r.space() + ":" + r.space() + r.value(depth+1) + r.space())
	}
	return b.String() + "}"
}

func (r tidyJSON) value(depth int) string {
	n := 9
	if depth > 4 {
		n = 6
	}
	switch r.Intn(n) {
	case 0:
		return []string{"0", "-0", "1.50", "1e5", "-12.25E-3", "123456789012345678901234567890", "7"}[r.Intn(7)]
	case 1:
		return []string{"true", "false", "null"}[r.Intn(3)]
	case 2, 3, 4, 5:
		return r.text()
	case 6:
		var b strings.Builder
		b.WriteString("[" + r.space())
		for i := range r.Intn(4) {
			if i > 0 {
				b.WriteString("," + r.space())
			}
			b.WriteString(r.value(depth+1) + r.space())
		}
		return b.String() + "]"
	}
	return r.object(depth)
}

func (r tidyJSON) body() string {
	s := r.space() + r.object(0) + r.space()
	switch r.Intn(12) {
	case 0: // one byte less
		if i := r.Intn(len(s)); true {
			s = s[:i] + s[i+1:]
		}
	case 1: // one byte more
		i := r.Intn(len(s) + 1)
		s = s[:i] + string([]byte{`"\{}[]:,0-.eEtn/u`[r.Intn(17)]}) + s[i:]
	case 2:
		s = s[:r.Intn(len(s)+1)]
	case 3:
		s += []string{"{}", "x", "]", " 1"}[r.Intn(4)]
	case 4:
		s = []string{"null", "[]", "1", `"model"`, "", " ", "[" + s + "]"}[r.Intn(7)]
	}
	return s
}

// TestTidyBody: a request with a field set or dropped is the bytes that
// decoding and encoding it whole made of it, for any body: a provider's
// cached start of a conversation is those bytes.
func TestTidyBody(t *testing.T) {
	n := 60000
	if raceOn || testing.Short() {
		n = 6000
	}
	r := tidyJSON{rand.New(rand.NewSource(7304))}
	values := []any{"gpt-<5>&\u2028", 1, 1.5, nil, true, json.Number("1.0"), []string{"a>b"}, map[string]any{"z": 1, "a": "<"},
		json.RawMessage(`{ "z" : "<" , "a" : 1 }`), map[string]json.RawMessage{"b": json.RawMessage(`[1, 2]`), "a": nil}, json.RawMessage(nil)}
	names := []string{"model", "messages", "a", "b", "", "a<", "zz", "中"}
	set, dropped, renamed := 0, 0, 0
	for range n {
		body := []byte(r.body())
		if r.Intn(100) == 0 { // as long as those whose members are kept
			body = append(append([]byte(`{"long":"`+strings.Repeat("x", validMemoMin)+`","v":`), body...), '}')
		}
		given := bytes.Clone(body)
		fields := map[string]any{}
		for range r.Intn(4) {
			fields[names[r.Intn(len(names))]] = values[r.Intn(len(values))]
		}
		want := fieldsDecoded(body, false, func(m map[string]any) bool {
			for k, v := range fields {
				m[k] = v
			}
			return true
		})
		if got := withFields(body, fields); !bytes.Equal(got, want) {
			t.Fatalf("%q with %v:\n got %q\nwant %q", tidyClip(body), fields, tidyClip(got), tidyClip(want))
		} else if !bytes.Equal(got, body) {
			set++
		}

		drop := []string{names[r.Intn(len(names))], names[r.Intn(len(names))]}
		want = fieldsDecoded(body, true, func(m map[string]any) bool {
			had := false
			for _, k := range drop {
				// its name is looked for as it is written, as it was
				if _, ok := m[k]; ok && bytes.Contains(body, []byte(`"`+k+`"`)) {
					had = true
				}
			}
			for _, k := range drop {
				delete(m, k)
			}
			return had
		})
		got := withoutFields(body, drop...)
		if !bytes.Equal(got, want) && !(jsonCheck(body) == false && bytes.Equal(got, fieldsDecoded(body, true, func(m map[string]any) bool {
			for _, k := range drop {
				delete(m, k)
			}
			return true
		}))) {
			t.Fatalf("%q without %q:\n got %q\nwant %q", tidyClip(body), drop, tidyClip(got), tidyClip(want))
		} else if !bytes.Equal(got, body) {
			dropped++
		}

		want = fieldsDecoded(body, true, func(m map[string]any) bool {
			v, ok := m["max_tokens"]
			if !ok || !bytes.Contains(body, []byte(`"max_tokens"`)) || !jsonCheck(body) {
				return false
			}
			delete(m, "max_tokens")
			if _, has := m["max_completion_tokens"]; !has {
				m["max_completion_tokens"] = v
			}
			return true
		})
		if got := asCompletionTokens(body); !bytes.Equal(got, want) {
			t.Fatalf("%q as completion tokens:\n got %q\nwant %q", tidyClip(body), tidyClip(got), tidyClip(want))
		} else if !bytes.Equal(got, body) {
			renamed++
		}
		if !bytes.Equal(body, given) {
			t.Fatalf("%q was written over: %q", tidyClip(given), tidyClip(body))
		}
	}
	if set < n/2 || dropped < n/20 || renamed < n/20 {
		t.Errorf("of %d bodies %d had a field set, %d one dropped, %d their tokens renamed: too few to tell", n, set, dropped, renamed)
	}
}

func tidyClip(b []byte) []byte {
	if len(b) > 600 {
		return append(append(bytes.Clone(b[:300]), " … "...), b[len(b)-300:]...)
	}
	return b
}

// TestTidyBodyDeep: a body is read as deep as a decoder reads it, and no
// deeper.
func TestTidyBodyDeep(t *testing.T) {
	for _, n := range []int{100, jsonMaxDepth - 1, jsonMaxDepth, jsonMaxDepth + 1} {
		for _, body := range []string{
			`{"b":` + strings.Repeat(`{"b":`, n-1) + "1" + strings.Repeat(`,"a":2}`, n-1) + `}`,
			`{"b":` + strings.Repeat("[", n-1) + strings.Repeat("]", n-1) + `}`,
		} {
			want := fieldsDecoded([]byte(body), false, func(m map[string]any) bool { m["a"] = "x"; return true })
			if got := withFields([]byte(body), map[string]any{"a": "x"}); !bytes.Equal(got, want) {
				t.Errorf("%d deep: got %.80q, want %.80q", n, got, want)
			}
		}
	}
}

// TestTidyBodyLeavesWhatItCannotSet: a body that isn't one object, or a
// field that isn't JSON, leaves the body as it came.
func TestTidyBodyLeavesWhatItCannotSet(t *testing.T) {
	for _, body := range []string{``, ` `, `null`, `1`, `"a"`, `[]`, `["a":1}`, `["b":1,"a":2}`, `{"a":1]`, "{\"b\":\"x\ty\",\"a\":1}", "{\"b\x01\":1}", `{"a":1`, `{"a":1,}`, `{,}`} {
		if got := withFields([]byte(body), map[string]any{"model": "m"}); string(got) != body {
			t.Errorf("%q: got %q", body, got)
		}
	}
	body := `{"b":1,"a":2}`
	if got := withFields([]byte(body), map[string]any{"model": func() {}}); string(got) != body {
		t.Errorf("got %s", got)
	}
}

// TestWithFieldsNames: a field takes the place of the body's own of its
// name, however either is written, and is put where its name sorts.
func TestWithFieldsNames(t *testing.T) {
	for _, body := range []string{`{"z":1,"a\u0022b":2,"<":3,"\u003c":4,"m":5}`, `{"a#":1,"m":5}`} {
		fields := map[string]any{`a"b`: 6, "<": 7, "\n": 8, "中": 9, "m\u2028": 10}
		want := fieldsDecoded([]byte(body), false, func(m map[string]any) bool {
			maps.Copy(m, fields)
			return true
		})
		if got := withFields([]byte(body), fields); !bytes.Equal(got, want) {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

// TestWithoutFieldsNamedInside: a body that names a field only inside its
// messages has nothing dropped, and is neither read nor written again.
func TestWithoutFieldsNamedInside(t *testing.T) {
	body := []byte(`{"contents":[{"role":"model","parts":[{"functionCall":{"name":"f","args":{"z":1,"model":2}}}]}], "b":1,"a":"<"}`)
	if got := withoutFields(body, "model"); &got[0] != &body[0] || len(got) != len(body) {
		t.Errorf("got %s", got)
	}
}

// tidyChat is a conversation of n messages as a client sends it, its
// tools after it.
func tidyChat(n int) []byte {
	var b strings.Builder
	b.WriteString(`{"model":"a","stream":true,"messages":[`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"role":"assistant","content":"line %d\nof <it> \"said\" 中文","tool_calls":[{"id":"c%d","type":"function","function":{"name":"read","arguments":"{\"path\":\"/tmp/%d\"}"}}]}`, i, i, i)
	}
	return []byte(b.String() + `],"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}}]}`)
}

// TestTidyBodyAllocs: naming the model in a long conversation makes the
// request once, not a value for each of its messages.
func TestTidyBodyAllocs(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	body := tidyChat(1000)
	var got []byte
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			got = withFields(body, map[string]any{"model": "b"})
		}
	})
	if len(got) == 0 || res.N == 0 {
		t.Fatal("nothing was measured")
	}
	if n, most := res.AllocsPerOp(), int64(40); n > most {
		t.Errorf("%d allocations for a conversation of 1,000 messages, want %d at most", n, most)
	}
	if n, most := res.AllocedBytesPerOp(), int64(len(body)*3/2); n > most {
		t.Errorf("%d bytes for a request of %d, want %d at most", n, len(body), most)
	}
}

func BenchmarkWithFields(b *testing.B) {
	body := tidyChat(1000)
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for range b.N {
		withFields(body, map[string]any{"model": "b"})
	}
}
