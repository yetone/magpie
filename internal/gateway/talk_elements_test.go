package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
)

// walkedElements is the elements of the list at b[at], as encoding/json reads
// them, each with the spaces at its ends off.
func walkedElements(t *testing.T, b []byte, at int) (els []string, list []byte) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b[at:]))
	var raws []json.RawMessage
	if err := dec.Decode(&raws); err != nil {
		t.Fatal(err)
	}
	for _, r := range raws {
		els = append(els, string(bytes.TrimSpace(r)))
	}
	return els, b[at : at+int(dec.InputOffset())]
}

// elementsRead is what the readers of a list make of list.
func elementsRead(list []byte) (els []string) {
	eachElement(list, func(el []byte) bool {
		if cap(el) != len(el) {
			panic("what is appended to an element is written over the next")
		}
		els = append(els, string(el))
		return true
	})
	return els
}

// The elements of a conversation are those a walk over it finds, however it
// was read: whole, as one that has grown, or by the body an edit made of it.
func TestTalkElementsAreAWalks(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	for seed := range uint64(40) {
		bodyPasts.forget()
		g := newGrownTalk(seed, 30)
		known := 0
		for n := 30; n < 90; n += 1 + g.r.IntN(12) {
			g.more(n - len(g.els))
			b, at := g.body(n)
			want, list := walkedElements(t, b, at)
			check := func(b, list []byte, pre *heldLong, then func()) {
				t.Helper()
				off := holdBodyScoped(b, pre)
				if off == nil {
					return // too short to be held
				}
				defer off()
				heldLongOf(b)
				if ends, ok := talkEndsOf(list); ok != (len(list) >= prefixMin) {
					t.Fatalf("seed %d, %d messages in %d bytes: known %v", seed, n, len(list), ok)
				} else if ok && ends.len() != len(want) {
					t.Fatalf("seed %d: %d messages known of %d", seed, ends.len(), n)
				} else if ok {
					if len(ends.first) > 0 {
						known++
					}
					from := g.r.IntN(len(want) + 1)
					var tail []string
					ends.each(list, from, func(el []byte) bool {
						tail = append(tail, string(el))
						return len(tail) < 5
					})
					if !slices.Equal(tail, want[from:min(from+5, len(want))]) {
						t.Fatalf("seed %d: not the messages from %d of %d on", seed, from, n)
					}
				}
				if got := elementsRead(list); !slices.Equal(got, want) {
					t.Fatalf("seed %d: %d messages aren't those of a walk", seed, n)
				}
				then()
			}
			check(b, list, nil, func() {
				// the body an edit before the conversation made of it is held
				// with what was known of this one, and isn't read again
				in, add := bytes.IndexByte(b, '{')+1, `"added":"by an edit",`
				out := slices.Concat(b[:in], []byte(add), b[in:])
				long := longAfter(b, out, nil, bodyEdit{in, 0, len(add)})
				check(out, out[at+len(add):][:len(list)], long, func() {})
			})
		}
		if known == 0 {
			t.Errorf("seed %d: no message was known from before", seed)
		}
	}
}

// What an edit leaves of the places: all of them when it is beside the
// conversation, none when it is in it.
func TestEditMovesTalkElements(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	g := newGrownTalk(7, 60)
	b, list := g.body(60)
	want, raw := walkedElements(t, b, list)
	defer holdBodyScoped(b, nil)()
	e, _ := heldLongOf(b)
	if !e.indexed || e.list != list || e.end != list+len(raw) {
		t.Fatalf("read as %v, %d to %d", e.indexed, e.list, e.end)
	}
	end := list + len(raw)
	for _, c := range []struct {
		at, old int
		now     string
		keeps   bool
	}{
		{1, 0, `"a":1,`, true}, {list, 0, " ", true}, {list - 1, 1, ": ", true}, {end, 0, " ", true}, {end, 1, "", true},
		{list, 1, "[ ", false}, {list + 1, 0, " ", false}, {list - 1, 2, ":[ ", false}, {end - 1, 1, " ]", false}, {list + len(raw)/2, 0, " ", false},
	} {
		out := slices.Concat(b[:c.at], []byte(c.now), b[c.at+c.old:])
		long := longAfter(b, out, nil, bodyEdit{c.at, c.old, len(c.now)})
		if long.indexed != c.keeps {
			t.Errorf("%d bytes at %d now %q: known %v, want %v", c.old, c.at, c.now, long.indexed, c.keeps)
		}
		if !long.indexed {
			continue
		}
		if !bytes.Equal(out[long.list:long.end], raw) {
			t.Errorf("%d bytes at %d now %q: the messages aren't at %d to %d", c.old, c.at, c.now, long.list, long.end)
		}
		off := holdBodyScoped(out, long)
		if _, ok := talkEndsOf(out[long.list:long.end]); !ok || !slices.Equal(elementsRead(out[long.list:long.end]), want) {
			t.Errorf("%d bytes at %d now %q: known %v, other messages", c.old, c.at, c.now, ok)
		}
		off()
	}
	// two of them, the second after the conversation
	two := []bodyEdit{{1, 0, 4}, {end, 0, 9}}
	if long := longAfter(b, b, nil, two...); !long.indexed || long.list != list+4 || long.end != end+4 {
		t.Errorf("after two edits %d to %d, want %d to %d", long.list, long.end, list+4, end+4)
	}
}

// The places are those of one held body's conversation: another list of it,
// or a body let go, is walked.
func TestTalkElementsOfAnotherList(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	list := func(n int, s string) string {
		return "[" + strings.TrimSuffix(strings.Repeat(fmt.Sprintf(`{"text":%q}, `, s), n), ", ") + "]"
	}
	tools, inner := list(900, strings.Repeat("a tool ", 8)), list(700, strings.Repeat("a part ", 9))
	talk := `[{"role":"user","content":` + inner + `},` + strings.TrimPrefix(list(800, strings.Repeat("a turn ", 7)), "[")
	b := []byte(`{"tools":` + tools + `,"messages":` + talk + `}`)
	off := holdBodyScoped(b, nil)
	if e, _ := heldLongOf(b); !e.indexed {
		t.Fatal("nothing is known")
	}
	for _, c := range []struct {
		name, raw string
		n         int
		known     bool
	}{{"tools", tools, 900, false}, {"content", inner, 700, false}, {"messages", talk, 801, true}} {
		at := bytes.Index(b, []byte(c.raw))
		raw := b[at : at+len(c.raw)]
		if _, ok := talkEndsOf(raw); ok != c.known {
			t.Errorf("%s: known %v, want %v", c.name, ok, c.known)
		}
		if got := elementsRead(raw); len(got) != c.n {
			t.Errorf("%s: %d elements, want %d", c.name, len(got), c.n)
		}
	}
	at := bytes.Index(b, []byte(talk))
	off()
	if _, ok := talkEndsOf(b[at : at+len(talk)]); ok {
		t.Error("a body let go is still known")
	}
	if got := elementsRead(b[at : at+len(talk)]); len(got) != 801 {
		t.Errorf("%d messages of a body let go, want 801", len(got))
	}
	// one never checked isn't checked for this
	defer holdBodyScoped(b, nil)()
	if _, ok := talkEndsOf(b[at : at+len(talk)]); ok {
		t.Error("known with no check")
	}
}

// Tools as long as the messages to the byte, and the messages without their
// last byte, are not the messages.
func TestTalkElementsOfAListAsLong(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	list := "[" + strings.TrimSuffix(strings.Repeat(`{"text":"a turn a turn a turn"}, `, 1500), ", ") + "]"
	tools := `[{"text":"` + strings.Repeat("a", len(list)-len(`[{"text":""}]`)) + `"}]`
	if len(tools) != len(list) {
		t.Fatalf("%d and %d bytes", len(tools), len(list))
	}
	b := []byte(`{"tools":` + tools + `,"messages":` + list + `}`)
	defer holdBodyScoped(b, nil)()
	if e, _ := heldLongOf(b); !e.indexed {
		t.Fatal("nothing is known")
	}
	at := bytes.Index(b, []byte(tools))
	if got := elementsRead(b[at : at+len(tools)]); len(got) != 1 {
		t.Errorf("%d tools, want 1", len(got))
	}
	at = bytes.Index(b, []byte(list))
	if _, ok := talkEndsOf(b[at : at+len(list)]); !ok {
		t.Error("the messages aren't known")
	}
	if _, ok := talkEndsOf(b[at : at+len(list)-1]); ok {
		t.Error("a part of the messages is taken for them")
	}
	if e := longAfter(b, bytes.Clone(b), nil); !e.indexed {
		t.Error("the messages aren't known after an edit")
	}
	if e := longAfter(b[:len(b)-1], bytes.Clone(b), nil); e.indexed || e.end != 0 {
		t.Error("what is known of a body is taken for a part of it")
	}
}

// The readers go by the places found with the check, not by a walk of their
// own: with places taken away they see only what is left.
func TestTalkReadersGoByKnownPlaces(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	list := "[" + strings.TrimSuffix(strings.Repeat(`{"role":"user","content":"a turn a turn"},`, 1500), ",") + "]"
	b := []byte(`{"messages":` + list + `}`)
	defer holdBodyScoped(b, nil)()
	e, _ := heldLongOf(b)
	if !e.indexed || e.past == nil || len(e.ends) < 2 {
		t.Fatalf("indexed %v, %d elements after the first part", e.indexed, len(e.ends))
	}
	heldBodies.Lock()
	long := heldBodies.long[unsafe.SliceData(b)]
	long.ends = long.ends[:1]
	heldBodies.long[unsafe.SliceData(b)] = long
	heldBodies.Unlock()
	want := len(e.past.ends) + 1
	raw := b[e.list:e.end]
	if got := elementsRead(raw); len(got) != want {
		t.Errorf("%d elements, want the %d places kept", len(got), want)
	}
	if _, whole := tailOfIn(provider.Anthropic, b, want, false); !whole {
		t.Errorf("the last %d of the %d places kept aren't the whole", want, want)
	}
}

// Nothing is walked again to find the elements: the places are found once,
// and those of the part known before not at all.
func TestTalkElementsAreFoundOnce(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	g := newGrownTalk(3, 200)
	b, _ := g.body(200)
	off := holdBodyScoped(b, nil)
	first, _ := heldLongOf(b)
	off()
	if first.past == nil {
		t.Fatal("a first request keeps nothing")
	}
	if len(first.past.ends) != 200-prefixRest || len(first.ends) != prefixRest {
		t.Fatalf("a first request keeps %d and %d", len(first.past.ends), len(first.ends))
	}
	g.more(2)
	b, at := g.body(202)
	want, list := walkedElements(t, b, at)
	defer holdBodyScoped(b, nil)()
	e, _ := heldLongOf(b)
	if e.past != first.past || len(e.ends) != prefixRest+2 {
		t.Fatalf("two more messages: %d places of their own, want %d", len(e.ends), prefixRest+2)
	}
	// its places are what is asked, not its bytes: moved, it says so
	e.ends[len(e.ends)-1]--
	got := elementsRead(list)
	e.ends[len(e.ends)-1]++
	if len(got) != len(want) || got[len(got)-1] == want[len(want)-1] {
		t.Error("the messages were walked")
	}
}

// A conversation of more elements than are kept is walked, and nothing of
// its places stays.
func TestTalkElementsAreBounded(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	body := func(n int) []byte {
		return []byte(`{"input":[` + strings.Repeat("{},", n-1) + `{}]}`)
	}
	ask := func(b []byte) heldLong {
		t.Helper()
		defer holdBodyScoped(b, nil)()
		e, ok := heldLongOf(b)
		if !ok || !e.valid {
			t.Fatal("not read")
		}
		list := b[len(`{"input":`) : len(b)-1]
		if got, want := len(elementsRead(list)), bytes.Count(list, []byte("{}")); got != want {
			t.Fatalf("%d elements, want %d", got, want)
		}
		if _, ok := talkEndsOf(list); ok != e.indexed {
			t.Fatalf("known %v, indexed %v", ok, e.indexed)
		}
		return e
	}
	if e := ask(body(endsMost)); !e.indexed {
		t.Error("the most there may be aren't kept")
	}
	if e := ask(body(endsMost + prefixMore - 1)); e.past == nil || !e.indexed {
		t.Error("the known part and a few more aren't kept")
	}
	if e := ask(body(endsMost + 4*prefixMore)); e.indexed || e.past == nil || e.past.ends != nil {
		t.Error("a part of more than the most is kept")
	}
	if e := ask(body(endsMost + 4*prefixMore + 1)); e.indexed || e.past == nil || e.past.ends != nil {
		t.Error("an element more after a part known without its places has one")
	}
	if e := ask(body(endsMost + 8*prefixMore)); e.indexed || e.past == nil || e.past.ends != nil {
		t.Error("the places of a part known without them are kept")
	}
	bodyPasts.forget()
	if e := ask(body(3 * endsMost)); e.indexed || e.past == nil || e.past.ends != nil {
		t.Error("a long first conversation's places are kept")
	}
	bodyPasts.mu.Lock()
	defer bodyPasts.mu.Unlock()
	for _, k := range bodyPasts.kept {
		if len(k.read.ends) > endsMost {
			t.Errorf("%d places kept", len(k.read.ends))
		}
	}
}

// The last items of a held conversation are cut from it as from one that
// isn't.
func TestTailOfAKnownTalk(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	for seed := range uint64(30) {
		bodyPasts.forget()
		g := newGrownTalk(seed, 80)
		for n := 1; n <= 80; n += 1 + g.r.IntN(15) {
			b, _ := g.body(n)
			from := provider.Anthropic
			for p, key := range conversationKey {
				if v, ok := memberOf(b, key); ok && len(v) > 0 && v[0] == '[' {
					from = p
				}
			}
			for _, bare := range []bool{false, true} {
				for _, keep := range []int{1, 7, tailItems} {
					want, wantWhole := tailOfIn(from, b, keep, bare)
					want = bytes.Clone(want)
					off := holdBodyScoped(b, nil)
					heldLongOf(b)
					got, whole := tailOfIn(from, b, keep, bare)
					if whole != wantWhole || !bytes.Equal(got, want) {
						t.Fatalf("seed %d, the last %d of %d: %d bytes, %v; want %d, %v", seed, keep, n, len(got), whole, len(want), wantWhole)
					}
					if off != nil {
						off()
					}
				}
			}
		}
	}
}
