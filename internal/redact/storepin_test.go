package redact

import (
	"strings"
	"testing"
	"unsafe"
)

// The maps held across requests (values, scores) must own the bytes of
// what they keep. apply cuts each value out of the decoded JSON string
// unquoteJSONString made (v := s[f.start:f.end]), and a store that kept
// the cut held the whole allocation the value came in: every unique value
// cut out of a large string pinned that string, and a serve daemon
// masking for days held gigabytes of decoded strings no request still had
// (#9996, 1.4 GB flat in unquoteJSONString). These tests hand each store
// a value cut from a block of their own and ask whether what was stored
// still sits in it.

// cutFrom writes text at the head of buf and reads it back as a string of
// buf's own allocation, as unquoteJSONString reads a request's body: what
// a store keeps of it uncloned sits inside buf.
func cutFrom(buf []byte, text string) string {
	copy(buf, text)
	return unsafe.String(&buf[0], len(text))
}

// inBuf says s's bytes sit inside buf's allocation: a value stored as a
// cut of buf pins the whole of buf; one that owns its bytes was allocated
// on its own, outside it.
func inBuf(s string, buf []byte) bool {
	if len(s) == 0 || len(buf) == 0 {
		return false
	}
	p := uintptr(unsafe.Pointer(unsafe.StringData(s)))
	lo := uintptr(unsafe.Pointer(&buf[0]))
	return p >= lo && p < lo+uintptr(len(buf))
}

func TestPlaceholderStoreOwnsItsBytes(t *testing.T) {
	buf := make([]byte, 1<<20)
	v := cutFrom(buf, "sk-pin0000-placeholder-0123456789abcdef")
	p := placeholder("SECRET", v)
	mu.RLock()
	stored := values[p]
	mu.RUnlock()
	if stored != v {
		t.Fatalf("values[p] = %q, want the value put in", stored)
	}
	if inBuf(stored, buf) {
		t.Errorf("values[p] sits where the value was cut from: it pins the whole decoded string")
	}
}

func TestScoreStoreOwnsItsBytes(t *testing.T) {
	buf := make([]byte, 1<<20)
	const value = "sk-pin0001-scores-0123456789abcdef"
	s := cutFrom(buf, strings.Repeat("x", 16)+value+strings.Repeat("x", 16))
	a, z := 16, 16+len(value)
	noteScores(s, []span{{a, z, "API_KEY", ByRule, 0, false, knownByUnknown, ""}})
	mu.Lock()
	defer mu.Unlock()
	if _, ok := scores[s[a:z]]; !ok {
		t.Fatalf("scores has no entry for the value found")
	}
	for k := range scores {
		if k == s[a:z] && inBuf(k, buf) {
			t.Errorf("scores holds the value where it was cut from: it pins the whole text it was found in")
		}
	}
}

func TestShapedStoreOwnsItsBytes(t *testing.T) {
	buf := make([]byte, 1<<20)
	v := cutFrom(buf, "password=sk-pin0002-shape-0123456789abcdef")
	out := shaped("SECRET", v)
	if strings.Contains(out, "{{") {
		t.Fatalf("shaped made no key of the form for %q (went as %q)", v[9:], out)
	}
	_, key := splitName(out)
	mu.RLock()
	stored, ok := values[key]
	mu.RUnlock()
	if !ok {
		t.Fatalf("shaped kept no value under the key it made (%q)", key)
	}
	if stored != v[9:] {
		t.Fatalf("values[key] = %q, want the key part of the value", stored)
	}
	if inBuf(stored, buf) {
		t.Errorf("values[key] sits where the value was cut from: it pins the whole decoded string")
	}
}

func TestIPStandInStoreOwnsItsBytes(t *testing.T) {
	buf := make([]byte, 1<<20)
	v := cutFrom(buf, "203.0.113.247")
	f, ok := ipStandIn(v)
	if !ok {
		t.Fatalf("ipStandIn made no stand-in for %q", v)
	}
	mu.RLock()
	stored := values[f]
	mu.RUnlock()
	if stored != v {
		t.Fatalf("values[f] = %q, want the address put in", stored)
	}
	if inBuf(stored, buf) {
		t.Errorf("values[f] sits where the address was cut from: it pins the whole decoded string")
	}
}

func TestUsernameStandInStoreOwnsItsBytes(t *testing.T) {
	buf := make([]byte, 1<<20)
	v := cutFrom(buf, "Zhangsan")
	f := standIn(placeholder)("USERNAME", v)
	if strings.Contains(f, "{{") {
		t.Fatalf("standIn made no stand-in name for %q (went as %q)", v, f)
	}
	mu.RLock()
	stored := values[f]
	mu.RUnlock()
	if stored != v {
		t.Fatalf("values[f] = %q, want the name put in", stored)
	}
	if inBuf(stored, buf) {
		t.Errorf("values[f] sits where the name was cut from: it pins the whole decoded string")
	}
}

// sources, the finders of each known value, is kept across requests too:
// its key is the value cut from the text it was found in.
func TestSourcesStoreOwnsItsBytes(t *testing.T) {
	buf := make([]byte, 1<<20)
	const value = "sk-pin0005-sources-0123456789abcdef"
	s := cutFrom(buf, strings.Repeat("x", 16)+value+strings.Repeat("x", 16))
	v := s[16 : 16+len(value)]
	mu.Lock()
	defer mu.Unlock()
	defer delete(sources, value)
	addKnownSourceLocked(v, knownSource{kind: "API_KEY", cat: "plugin:pin:key", by: knownByPlugin, score: 0.9})
	addKnownSourceLocked(v, knownSource{kind: "API_KEY", by: knownByRule})
	if len(sources[value]) != 2 {
		t.Fatalf("sources[v] = %v, want both finders", sources[value])
	}
	for k := range sources {
		if k == value && inBuf(k, buf) {
			t.Errorf("sources holds the value where it was cut from: it pins the whole text it was found in")
		}
	}
}
