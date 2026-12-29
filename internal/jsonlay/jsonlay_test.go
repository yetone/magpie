package jsonlay

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
)

// What Indent counts is what json.Indent makes: it is laid out at that
// many bytes, and not at one fewer.
func TestIndentIsJSONIndent(t *testing.T) {
	cases := []string{`1`, `"a\"b\\"`, `[]`, `{}`, ` [ ] `, `[1,2,[3,{}],[[]]]`, "{\"a\" : 1,\r\n\t\"b,{[\": [ \"]\" , null]}\n\n",
		`{"a":{"b":{"c":[true,false,{"d":"é\u00e9"}]}}}`, `[[[[[1]]]],""]`, "\"\\u001b\""}
	r := rand.New(rand.NewSource(1))
	var some func(down int) any
	some = func(down int) any {
		switch n := r.Intn(8); {
		case n < 2 && down > 0:
			a := make([]any, r.Intn(4))
			for i := range a {
				a[i] = some(down - 1)
			}
			return a
		case n < 5 && down > 0:
			m := map[string]any{}
			for range r.Intn(4) {
				m[strings.Repeat(`k"[{,:\ `, r.Intn(3))+string(rune('a'+r.Intn(26)))] = some(down - 1)
			}
			return m
		case n < 6:
			return `a "string", with {all} [of] it: \`
		case n < 7:
			return nil
		}
		return r.Intn(100000)
	}
	for range 3000 {
		b, err := json.Marshal(some(7))
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, string(b))
	}
	for _, s := range cases {
		for _, indent := range []string{"  ", "\t", ""} {
			var want bytes.Buffer
			if err := json.Indent(&want, []byte(s), "", indent); err != nil {
				t.Fatalf("%q: %v", s, err)
			}
			if got := Indent([]byte(s), indent, want.Len()); !bytes.Equal(got, want.Bytes()) {
				t.Fatalf("%q laid out in %d bytes is\n%s\nwant\n%s", s, want.Len(), got, want.Bytes())
			}
			if got := Indent([]byte(s), indent, want.Len()-1); got != nil {
				t.Fatalf("%q laid out in %d bytes, one fewer than it takes: %s", s, want.Len()-1, got)
			}
		}
	}
	for _, s := range []string{``, ` `, `{`, `]`, `}}}}[,,`, `"`, `"\`, `[1,]`, `a`, `{"a"}`, `1 2`} {
		if got := Indent([]byte(s), "  ", 1000); got != nil {
			t.Errorf("%q isn't JSON and is laid out: %q", s, got)
		}
	}
}

// Deep JSON stays as it came rather than taking gigabytes.
func TestDeepJSONIsNotLaidOut(t *testing.T) {
	const down, wide = 9_000, 200_000
	raw := strings.Repeat("[", down) + strings.Repeat("1,", wide) + "1" + strings.Repeat("]", down)
	if got := Indent([]byte(raw), "  ", 1<<20); got != nil {
		t.Fatalf("%d bytes laid out in %d", len(raw), len(got))
	}
	b, err := Marshal(json.RawMessage(raw), "  ", 1<<20)
	if err != nil || string(b) != raw {
		t.Fatalf("%d bytes, %v; want the %d it is in one line", len(b), err, len(raw))
	}
	b, err = Marshal(map[string]any{"a": []int{1}, "b": "<"}, "  ", 1<<20)
	want, _ := json.MarshalIndent(map[string]any{"a": []int{1}, "b": "<"}, "", "  ")
	if err != nil || !bytes.Equal(b, want) {
		t.Fatalf("%s, %v; want %s", b, err, want)
	}
}
