package gateway

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func prefixList(n int) string {
	var s strings.Builder
	for i := range n {
		if i > 0 {
			s.WriteByte(',')
		}
		fmt.Fprintf(&s, `{"n":%d,"text":"%s"}`, i, strings.Repeat("x", 90))
	}
	return s.String()
}

// What is known of a list is the longest part it begins with, byte for
// byte, under the same question.
func TestPrefixMemoFindsTheLongest(t *testing.T) {
	var m prefixMemo[string]
	list := []byte("[" + prefixList(40) + "]")
	at := func(n int) []byte { return list[:1+len(prefixList(n))] }
	small, mid, big := prefixKeyOf(1, at(10)), prefixKeyOf(1, at(20)), prefixKeyOf(1, at(30))
	m.keep(mid, prefixKey{}, "mid")
	m.keep(small, prefixKey{}, "small")
	m.keep(big, prefixKey{}, "big")
	is := func(what string, of uint64, list []byte, want string, n int) {
		t.Helper()
		if key, got := m.find(of, list); got != want || key.n != n {
			t.Errorf("%s: %q of %d bytes, want %q of %d", what, got, key.n, want, n)
		}
	}
	is("the list", 1, list, "big", big.n)
	is("another question", 2, list, "", 0)
	is("a list that ends sooner", 1, append(bytes.Clone(at(25)), ']'), "mid", mid.n)
	is("a list that is all of it", 1, at(10), "", 0)
	changed := bytes.Clone(list)
	changed[mid.n+200] = 'y'
	is("one changed past the middle", 1, changed, "mid", mid.n)
	changed[5]++
	is("one changed at its start", 1, changed, "", 0)
	m.forget()
	is("a list forgotten", 1, list, "", 0)
}

// A conversation keeps two of its parts, whatever its length, and all of
// them together prefixMost.
func TestPrefixMemoIsBounded(t *testing.T) {
	var m prefixMemo[int]
	key := func(talk, n int) prefixKey {
		return prefixKeyOf(1, []byte(fmt.Sprintf("[%d,%s", talk, strings.Repeat("1", n))))
	}
	grow := func(talk int) {
		from := prefixKey{}
		for n := 1; n < 50; n++ {
			m.keep(key(talk, n), from, n)
			from = key(talk, n)
		}
	}
	grow(0)
	if len(m.kept) != 2 || m.at(key(0, 49)) < 0 || m.at(key(0, 48)) < 0 {
		t.Fatalf("%d parts of one conversation kept, want its last two", len(m.kept))
	}
	// two requests of it that read it at the same time
	m.keep(key(0, 49), key(0, 48), 49)
	if len(m.kept) != 2 || m.at(key(0, 48)) < 0 {
		t.Fatalf("%d parts kept after one was read twice, want the same two", len(m.kept))
	}
	for talk := 1; talk <= prefixMost; talk++ {
		// the first conversation goes on being asked about
		m.find(1, []byte(fmt.Sprintf("[%d,%s", 0, strings.Repeat("1", 60))))
		grow(talk)
	}
	if len(m.kept) > prefixMost {
		t.Errorf("%d parts kept, want at most %d", len(m.kept), prefixMost)
	}
	if m.at(key(0, 49)) < 0 {
		t.Error("the conversation asked about all along was let go")
	}
	if m.at(key(1, 49)) >= 0 {
		t.Error("the one not asked about the longest is still kept")
	}
}

// The elements after a part of a list are those the whole list has there,
// however it is spaced.
func TestElementsAfter(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 2))
	space := func() string { return []string{"", "", " ", "\n\t", "  \r\n"}[r.IntN(5)] }
	for range 400 {
		var s strings.Builder
		ends := []int{0}
		s.WriteString("[" + space())
		n := r.IntN(6)
		for i := range n {
			if i > 0 {
				s.WriteString(space() + "," + space())
			}
			s.WriteString([]string{`{"a":[1,{"b":"}],"}]}`, `{}`, `"a,\"]"`, `[[],{}]`, `-1.5e3`, `null`, `true`}[r.IntN(7)])
			ends = append(ends, s.Len())
		}
		s.WriteString(space() + "]")
		list := []byte(s.String())
		whole := listElements(list)
		if len(whole.els) != n {
			t.Fatalf("%s has %d elements, want %d", list, len(whole.els), n)
		}
		for i, end := range ends {
			rest := elementsAfter(list, end)
			if len(rest.els) != n-i {
				t.Fatalf("%d elements after %d of %s, want %d", len(rest.els), end, list, n-i)
			}
			for j, el := range rest.els {
				if !bytes.Equal(el, whole.els[i+j]) {
					t.Fatalf("element %d after %d of %s is %s, want %s", j, end, list, el, whole.els[i+j])
				}
			}
			rest.done()
		}
		whole.done()
	}
}

// What is added to what is kept ends well before the list's end, and with
// an element whose end nothing after it can move.
func TestPrefixSettled(t *testing.T) {
	list := []byte("[" + prefixList(20) + "]")
	els := elementsAfter(list, 0)
	defer els.done()
	n, end := prefixSettled(list, 0, els.els)
	if n != 20-prefixRest || end != 1+len(prefixList(n)) {
		t.Errorf("settled %d of 20 up to %d, want %d up to %d", n, end, 20-prefixRest, 1+len(prefixList(20-prefixRest)))
	}
	if n, _ := prefixSettled(list, 0, els.els[:prefixRest]); n != 0 {
		t.Errorf("settled %d of the last %d", n, prefixRest)
	}
	few := els.els[:prefixRest+2]
	if n, _ := prefixSettled(list, 0, few); n != 0 {
		t.Errorf("settled %d for two short ones more", n)
	}
	long := []byte(`[{"a":"` + strings.Repeat("x", prefixStep) + `"},` + prefixList(prefixRest) + `]`)
	one := elementsAfter(long, 0)
	defer one.done()
	if n, _ := prefixSettled(long, 0, one.els); n != 1 {
		t.Errorf("settled %d for a long one more, want it", n)
	}
	numbers := []byte("[" + strings.Repeat("1,", 30) + "12]")
	ones := elementsAfter(numbers, 0)
	defer ones.done()
	if n, _ := prefixSettled(numbers, 0, ones.els); n != 0 {
		t.Error("settled on a number, which goes on in a longer one")
	}
}
