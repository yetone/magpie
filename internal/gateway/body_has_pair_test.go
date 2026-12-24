package gateway

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The search for two of a needle's bytes at once finds what bytes.Index
// finds, whichever two they are: at every place of a 32-byte turn, over
// the last turn's end, in a body shorter than a turn, past a picture, and
// among bytes that borrow from one another in its arithmetic (0, 1, 0x80
// and 0xff beside the ones looked for).
func TestPairSearchIsIndex(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	alphas := []string{"ab", "\x00\x01ab", "a`b\x80\xff\xe1", ` "tols`, "abc\"xyzT/+09"}
	picture := strings.Repeat("QUJDabc0123+/xyz", 700)
	for round := range 60_000 {
		alpha := alphas[round%len(alphas)]
		b := make([]byte, r.IntN(200))
		for i := range b {
			b[i] = alpha[r.IntN(len(alpha))]
		}
		if round%50 == 0 {
			at := r.IntN(len(b) + 1)
			b = bytes.Join([][]byte{b[:at], []byte(picture[:r.IntN(len(picture))]), b[at:]}, nil)
		}
		sep := make([]byte, 2+r.IntN(7))
		for i := range sep {
			sep[i] = alpha[r.IntN(len(alpha))]
		}
		if len(b) > len(sep) && r.IntN(2) == 0 { // one that is there
			at := r.IntN(len(b) - len(sep))
			sep = bytes.Clone(b[at : at+len(sep)])
		}
		k := r.IntN(len(sep))
		l := (k + 1 + r.IntN(len(sep)-1)) % len(sep)
		n := needle{sep: string(sep), k: k, l: l, q: notBase64Byte(string(sep)), pair: true}
		if got, want := n.indexPair(b), bytes.Index(b, sep); got != want {
			t.Fatalf("round %d: indexPair(%q, by %d and %d) = %d, want %d in %q", round, sep, k, l, got, want, b)
		}
	}
}

// The search for two bytes stops only where both are: it is right without
// that, reading the needle at each stop, but as slow as the stops it was
// made to save. ("a ^ c | b ^ d" is ((a^c)|b)^d in Go.)
func TestBothBytesStopsWhereBothAre(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	const some = "\x00\x01\x7f\x80\x81\xffabc`"
	word := func() (w [8]byte) {
		for i := range w {
			w[i] = some[r.IntN(len(some))]
		}
		return w
	}
	hits := 0
	for range 200_000 {
		p, q, c, d := word(), word(), some[r.IntN(len(some))], some[r.IntN(len(some))]
		z := bothBytes(binary.LittleEndian.Uint64(p[:]), binary.LittleEndian.Uint64(q[:]), eightOf*uint64(c), eightOf*uint64(d))
		first := -1
		for i := range 8 {
			if p[i] != c || q[i] != d {
				continue
			}
			if first < 0 {
				first = i
			}
			if z>>(8*i+7)&1 == 0 {
				t.Fatalf("%q over %q: %q over %q missed at %d", p, q, c, d, i)
			}
		}
		switch {
		case first < 0 && z != 0:
			t.Fatalf("%q over %q: stopped for %q over %q, which isn't there", p, q, c, d)
		case first >= 0 && bits.TrailingZeros64(z)/8 != first:
			t.Fatalf("%q over %q: first stop for %q over %q at %d, want %d", p, q, c, d, bits.TrailingZeros64(z)/8, first)
		case first >= 0:
			hits++
		}
	}
	if hits < 1000 {
		t.Fatalf("only %d words held both", hits)
	}
}

// A search by two bytes takes the two the body holds least.
func TestNextRarestByte(t *testing.T) {
	filler := strings.Repeat("oooo tttt llll sss ", 4000) // s least, then the rest
	for _, c := range []struct {
		sep  string
		k, l int
	}{
		{"tols", 3, 0}, // t, o and l are as common here: byteRank says
		{"xs", 0, 1},   // the only other one
		{"xs", 1, 0},
		{"toxs", 2, 3}, // s over t and o
		{"xtos", 0, 3},
		{"zxto", 0, 1}, // x isn't there at all
	} {
		if c.sep == "tols" {
			c.l = strings.IndexByte(c.sep, "tol"[rarestIn([]byte("short"), "tol")])
		}
		if got := nextRarest([]byte(filler), c.sep, c.k); got != c.l {
			t.Errorf("nextRarest(%q but %d) = %d, want %d", c.sep, c.k, got, c.l)
		}
	}
	// one too short to sample goes by how common each is anywhere
	if got := nextRarest([]byte("ssss"), "esz", 2); got != rarestIn([]byte("short"), "es") {
		t.Errorf("nextRarest in a short body = %d", got)
	}
}

// A search that found one place goes on past it with what it learned, and
// counts no further than it is asked to.
func TestBodyCountIsCount(t *testing.T) {
	body := largeConversation(provider.Responses, "fake/m1", 40_000)
	for _, n := range []string{`"type"`, `"tools"`, `"input"`, `_output"`, `"tool_call_id"`, `"text"`, `"Q"`, `" "`, "aa", "\\"} {
		want := bytes.Count(body, []byte(n))
		if got := bodyCount(body, n, len(body)); got != want {
			t.Errorf("bodyCount(%q) = %d, want %d", n, got, want)
		}
		for _, most := range []int{0, 1, 3} {
			if got := bodyCount(body, n, most); got != min(want, most) {
				t.Errorf("bodyCount(%q, at most %d) = %d, want %d", n, most, got, min(want, most))
			}
		}
	}
	if got := bodyCount([]byte(strings.Repeat("a", 5000)), "aa", 9000); got != 2500 {
		t.Errorf("overlapping needles counted %d, want 2500 as bytes.Count does", got)
	}
}

// Where a body being served first holds a needle is looked for once while
// it is held, and forgotten when it is let go: its memory may be another
// body's next.
func TestHeldIndexOnce(t *testing.T) {
	body := largeConversation(provider.Chat, "fake/m1", 80_000)
	i := bytes.LastIndexByte(body, '}')
	body = append(body[:i:i], `,"tools":[]}`...)
	want := bytes.Index(body, []byte(`"tools"`))
	at := func() (int, bool) {
		heldBodies.Lock()
		defer heldBodies.Unlock()
		s := heldBodies.seen[&body[0]]
		if s == nil {
			return 0, false
		}
		v, ok := s.at[`"tools"`]
		return v, ok
	}
	if got := bodyIndex(body, `"tools"`); got != want {
		t.Fatalf("not held: %d, want %d", got, want)
	}
	if _, ok := at(); ok {
		t.Fatal("kept for a body that isn't held")
	}
	release := holdBodyScoped(body, nil)
	if got := bodyIndex(body, `"tools"`); got != want {
		t.Fatalf("held: %d, want %d", got, want)
	}
	if v, ok := at(); !ok || v != want {
		t.Fatalf("kept %d %v, want %d", v, ok, want)
	}
	// a part asked first keeps nothing for the whole
	part, role := body[len(body)/2:], `"role"`
	if len(part) < validMemoMin || bodyIndex(part, role) != bytes.Index(part, []byte(role)) {
		t.Fatal("the part's own place is wrong")
	}
	if got, want := bodyIndex(body, role), bytes.Index(body, []byte(role)); got != want {
		t.Fatalf("after a part was asked: %d, want %d", got, want)
	}
	// a part of it is another body
	if got := bodyIndex(body[:want], `"tools"`); got != -1 {
		t.Errorf("found %d in the part before it", got)
	}
	// what is kept is what answers
	heldBodies.Lock()
	heldBodies.seen[&body[0]].at[`"tools"`] = 7
	heldBodies.Unlock()
	if got := bodyIndex(body, `"tools"`); got != 7 {
		t.Errorf("looked for again: %d", got)
	}
	release()
	if _, ok := at(); ok {
		t.Error("still kept after the body was let go")
	}
	if got := bodyIndex(body, `"tools"`); got != want {
		t.Errorf("after: %d, want %d", got, want)
	}
}

// A request's own tools say nothing of its messages': before or after the
// conversation, with and without a message that brings some.
func TestMessageToolsWhereverTheRequestsAre(t *testing.T) {
	long := strings.Repeat("some words of a long turn ", 3000)
	const own = `"tools":[{"type":"function","function":{"name":"own"}}]`
	msg := `{"role":"user","content":"` + long + `"}`
	with := `{"role":"system","tools":[{"type":"function","function":{"name":"late"}}]}`
	for name, c := range map[string]struct {
		body string
		late bool
	}{
		"none":              {`{"model":"m","messages":[` + msg + `]}`, false},
		"own after":         {`{"model":"m","messages":[` + msg + `],` + own + `}`, false},
		"own before":        {`{"model":"m",` + own + `,"messages":[` + msg + `]}`, false},
		"a message's":       {`{"model":"m","messages":[` + msg + `,` + with + `]}`, true},
		"both, own after":   {`{"model":"m","messages":[` + msg + `,` + with + `],` + own + `}`, true},
		"both, own before":  {`{"model":"m",` + own + `,"messages":[` + msg + `,` + with + `]}`, true},
		"both, own in both": {`{"model":"m",` + own + `,"messages":[` + with + `,` + msg + `]}`, true},
	} {
		for _, held := range []bool{false, true} {
			body := []byte(c.body)
			if held {
				defer holdBodyScoped(body, nil)()
			}
			got := liftMessageTools(body)
			if lifted := !bytes.Equal(got, body); lifted != c.late {
				t.Errorf("%s, held %v: lifted %v, want %v", name, held, lifted, c.late)
			}
			if c.late && !strings.Contains(string(topGet(got, "tools").Raw), `"late"`) {
				t.Errorf("%s, held %v: the message's tool isn't among the request's", name, held)
			}
		}
	}
}

// BenchmarkBodyHasCommon is a conversation of code read by tools, asked
// for needles made only of the bytes code and English use most: what each
// reader of a request's tools, names and effort looks for.
func BenchmarkBodyHasCommon(b *testing.B) {
	src, err := os.ReadFile("fastjson.go")
	if err != nil {
		b.Fatal(err)
	}
	var body []byte
	body = append(body, `{"model":"fake/m1","messages":[`...)
	for i := 0; len(body) < 2<<20; i++ {
		at := i * 1777 % (len(src) - 3000)
		call := fmt.Sprintf("call_%d", i)
		body = appendJSON(b, body, map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": call, "type": "function",
			"function": map[string]any{"name": "read", "arguments": `{"path":"internal/gateway/fastjson.go"}`}}}})
		body = append(body, ',')
		body = appendJSON(b, body, map[string]any{"role": "tool", "tool_call_id": call, "content": string(src[at : at+3000])})
		body = append(body, ',')
	}
	body = append(body[:len(body)-1], "]}"...)
	needles := []string{`"tools"`, `"input"`, `"effort"`, `"pattern"`}
	for _, n := range needles {
		b.Run(n, func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if bodyHas(body, n) {
					b.Fatal("found")
				}
			}
		})
	}
}

func appendJSON(b *testing.B, to []byte, v any) []byte {
	j, err := json.Marshal(v)
	if err != nil {
		b.Fatal(err)
	}
	return append(to, j...)
}
