package gateway

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// outOfOrder is a value deep objects down, the keys of each out of order.
func outOfOrder(deep int, value string) string {
	return strings.Repeat(`{"b":`, deep) + value + strings.Repeat(`,"a":1}`, deep)
}

// Putting the keys of each object in order moved what the object holds, so
// a value 9,000 objects deep was moved 9,000 times over: 32 MB of it, as
// the arguments of a call in a Gemini request, kept a core busy for 5 s.
func TestDeepKeysOutOfOrderAreMovedInBounds(t *testing.T) {
	const deep = 9_000
	setup(t, provider.Chat, &fake{t: t, reply: chatSSEReply("OK")})
	args := outOfOrder(deep, `"`+strings.Repeat("a ", 16<<20)+`"`)
	inOneGo(t, "a field set beside 32 MB 9,000 objects deep", func() {
		withFields([]byte(`{"metadata":`+args+`}`), map[string]any{"model": "m"})
	})
	inOneGo(t, "an item of 32 MB 9,000 objects deep", func() {
		codexSocketItem([]byte(`{"type":"x","v":` + args + `}`))
	})
	body := `{"contents":[{"role":"user","parts":[{"text":"hi"}]},{"role":"model","parts":[{"functionCall":{"name":"f","args":` + args +
		`}}]},{"role":"user","parts":[{"functionResponse":{"name":"f","response":{}}}]}]}`
	inOneGo(t, "a call of 32 MB 9,000 objects deep, asked", func() {
		if code, said := post(t, "/v1beta/models/fake/m1:generateContent", body); code != 200 {
			t.Fatalf("answered %d: %.200s", code, said)
		}
	})
}

// deepObject is JSON as tidyJSON's, deep objects down, long in the middle,
// what is beside each of them now before it and now after.
func (r tidyJSON) deepObject(deep int) string {
	var before, after []string
	for range deep {
		var b, a strings.Builder
		b.WriteString("{" + r.space())
		for range r.Intn(3) {
			b.WriteString(r.key() + ":" + r.space() + r.value(4) + ",")
		}
		b.WriteString(r.key() + r.space() + ":")
		if list := r.Intn(5) == 0; list {
			b.WriteString("[" + r.value(4) + ",")
			a.WriteString("," + r.value(4) + "]")
		}
		for range r.Intn(3) {
			a.WriteString("," + r.space() + r.key() + ":" + r.value(4))
		}
		before, after = append(before, b.String()), append(after, a.String()+r.space()+"}")
	}
	slices.Reverse(after)
	return strings.Join(before, "") + `"` + strings.Repeat(`long <b> `, 200+r.Intn(400)) + `"` + strings.Join(after, "")
}

// Objects put in order at the end are written as those moved at once: as
// encoding/json writes them, at any depth.
func TestDeepKeysAreWrittenAsDecoded(t *testing.T) {
	n := 1500
	if raceOn || testing.Short() {
		n = 150
	}
	r := tidyJSON{rand.New(rand.NewSource(7957))}
	valid := 0
	for range n {
		raw := []byte(r.deepObject(1 + r.Intn(120)))
		if !json.Valid(raw) {
			continue
		}
		valid++
		want := fieldsDecoded(raw, false, func(m map[string]any) bool { m["model"] = "m"; return true })
		if got := withFields(raw, map[string]any{"model": "m"}); !bytes.Equal(got, want) {
			t.Fatalf("a field set in %q:\n got %q\nwant %q", tidyClip(raw), tidyClip(got), tidyClip(want))
		}
		whole, _ := json.Marshal(numbered(raw))
		if got := appendSortedJSON([]byte("x:"), raw); string(got) != "x:"+string(whole) {
			t.Fatalf("%q in order:\n got %q\nwant %q", tidyClip(raw), tidyClip(got), tidyClip(whole))
		}
		m, _ := decodedItem(raw)
		bare, _ := json.Marshal(m)
		d := itemDigest{t: tidy{html: true, bare: true}}
		for range 2 { // the second in the same buffers
			if ok := d.write(raw); !ok || !bytes.Equal(d.buf, bare) {
				t.Fatalf("%q as an item:\n got %q\nwant %q", tidyClip(raw), tidyClip(d.buf), tidyClip(bare))
			}
		}
	}
	if valid < n/2 {
		t.Errorf("%d of %d were valid: that proves little", valid, n)
	}
}
