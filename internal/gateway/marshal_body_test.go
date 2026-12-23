package gateway

import (
	"bytes"
	"encoding/json"
	"math"
	"runtime"
	"strings"
	"testing"
)

type ptrMarshaler struct{ n int }

func (p *ptrMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"ptr"`), nil }

type valMarshaler []int

func (valMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"whole"`), nil }

// marshalBody writes what json.Marshal writes, every kind of value a
// builder puts in a body included.
func TestMarshalBodyIsJSONMarshal(t *testing.T) {
	var nilList []any
	bodies := func() []map[string]any {
		return []map[string]any{
			{},
			{"model": "m", "stream": true, "max_tokens": 10, "temperature": 0.5},
			{"messages": []any{map[string]any{"role": "user", "content": "<a&b> \u2028 \u2029 \x01 é"}, map[string]any{"role": "assistant", "content": nil}}},
			{"messages": []map[string]any{{"role": "user"}, {"role": "system", "content": []any{"x", 1}}}},
			{"one": []any{"only"}, "none": []any{}, "nil": nilList, "nilv": nil},
			{"bytes": []byte("raw bytes"), "raw": json.RawMessage(`{"a":1}`), "raws": []json.RawMessage{json.RawMessage(`1`), json.RawMessage(`{"b":2}`)}},
			{"ptrs": []ptrMarshaler{{1}, {2}}, "whole": valMarshaler{1, 2, 3}, "strs": []string{"a", "<b>"}},
			{"<k>": 1, "a\u2028": 2, "z": []int{1, 2, 3}},
			{"messages": []any{map[string]any{"role": "a"}, map[string]any{"<k>": "v", "é": 1}, "last"}, "tools": map[string]any{"q\"": 2}},
			{"input": []any{map[string]any{"<k>": "first"}, 1, map[string]any{"<k>": "the third"}}, "other": []any{map[string]any{"é": 1}, map[string]any{"é": "two"}}},
		}
	}
	for i, b := range bodies() { // fresh: a spent list is zeroed
		want, werr := json.Marshal(b)
		got, gerr := marshalBody(b, "messages")
		if (werr == nil) != (gerr == nil) || !bytes.Equal(got, want) {
			t.Errorf("body %d:\n got %s (%v)\nwant %s (%v)", i, got, gerr, want, werr)
		}
		if _, whole := b["<k>"]; !whole && cap(got) > len(got)+1 {
			t.Errorf("body %d: %d bytes written into %d, not measured as written", i, len(got), cap(got))
		}
	}
	for _, bad := range []map[string]any{
		{"messages": []any{1, math.NaN()}},
		{"x": math.Inf(1)},
		{"ch": []any{"a", make(chan int)}},
	} {
		list := bad["messages"]
		if _, err := marshalBody(bad, "messages"); err == nil {
			t.Errorf("marshalBody(%v) took what json.Marshal refuses", bad)
		}
		if l, ok := list.([]any); ok && l[0] != 1 {
			t.Errorf("a refused body's list was spent: %v", l)
		}
	}
}

// A 45 MB conversation is built without the heap growing past the body
// and a few MiB: json.Marshal's doubling buffer took it from 45 to 316
// MiB, and keeping every written item for the body was a copy more
// (#4004).
func TestMarshalBodyAllocatesOneBody(t *testing.T) {
	if raceOn {
		t.Skip("under -race sync.Pool drops what json.Marshal's encoders keep, so each item allocates afresh")
	}
	big := strings.Repeat("tool output line\n", 1<<14)
	msgs := make([]any, 0, 170)
	for range 170 {
		msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": "c", "content": big})
	}
	body := map[string]any{"model": "m", "messages": msgs}
	peak := func(f func() []byte) (uint64, int) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		before := m.TotalAlloc
		n := len(f())
		runtime.ReadMemStats(&m)
		return m.TotalAlloc - before, n
	}
	stdAlloc, n := peak(func() []byte { b, _ := json.Marshal(body); return b })
	ownAlloc, _ := peak(func() []byte { b, _ := marshalBody(body, ""); return b })
	t.Logf("%d MiB body: json.Marshal allocated %d MiB, marshalBody %d MiB", n>>20, stdAlloc>>20, ownAlloc>>20)
	// no copy of any item beside the body (#4004)
	if ownAlloc > uint64(n)*21/20 {
		t.Errorf("marshalBody allocated %d MiB for a %d MiB body, want the body alone", ownAlloc>>20, n>>20)
	}
	// an ordinary chat's too
	body["messages"] = msgs[:8]
	ownAlloc, n = peak(func() []byte { b, _ := marshalBody(body, ""); return b })
	if ownAlloc > uint64(n)*21/20 {
		t.Errorf("marshalBody allocated %d KiB for a %d KiB body, want the body alone", ownAlloc>>10, n>>10)
	}
}

// spentProbe is an item of a list that, as it is written, looks whether
// the item before it was let go. It is read twice, measured first: the
// last look is the one it is written on.
type spentProbe struct {
	list *[]*spentProbe
	i    int
	held map[int]bool
}

func (p *spentProbe) MarshalJSON() ([]byte, error) {
	p.held[p.i-1] = p.i > 0 && (*p.list)[p.i-1] != nil
	return []byte(`1`), nil
}

// The conversation a builder made for the body is let go an item at a
// time as the body fills, not held beside it to the end: built for Chat,
// a 45 MiB Codex conversation's messages, strings joined from its parts
// among them, were a copy more at the body's peak (#4004). A list not
// named spent is left as it was.
func TestMarshalBodyLetsSpentGo(t *testing.T) {
	held := map[int]bool{}
	list := make([]*spentProbe, 5)
	for i := range list {
		list[i] = &spentProbe{list: &list, i: i, held: held}
	}
	other := []string{"a", "b"}
	got, err := marshalBody(map[string]any{"messages": list, "other": other}, "messages")
	if err != nil || string(got) != `{"messages":[1,1,1,1,1],"other":["a","b"]}` {
		t.Fatalf("wrote %s (%v)", got, err)
	}
	for i, still := range held {
		if still {
			t.Errorf("item %d was still held when the next was written", i)
		}
	}
	if other[0] != "a" || other[1] != "b" {
		t.Errorf("a list not spent was changed: %q", other)
	}
}

// htmlPlainTo stops where a byte-at-a-time look does, wherever the byte
// falls in the eight read at once and whatever is beside it.
func TestHTMLPlainTo(t *testing.T) {
	plain := func(c byte) bool {
		b, _ := json.Marshal(string(rune(c)))
		return c < 0x80 && string(b) == `"`+string(rune(c))+`"`
	}
	for c := range 256 {
		for at := range 19 {
			for _, fill := range []byte{' ', 'a', '~', '!', '#', '\'', '=', ';', '?', '[', ']', 0x7f} {
				b := bytes.Repeat([]byte{fill}, 19)
				b[at] = byte(c)
				want := at
				if plain(byte(c)) {
					want = len(b)
				}
				if got := htmlPlainTo(string(b), 0); got != want {
					t.Fatalf("%q: stopped at %d, want %d", b, got, want)
				}
				if got := htmlPlainTo(string(b), at+1); got != len(b) {
					t.Fatalf("%q from %d: stopped at %d", b, at+1, got)
				}
			}
		}
	}
	if got := htmlPlainTo("", 0); got != 0 {
		t.Errorf("an empty text: %d", got)
	}
}
