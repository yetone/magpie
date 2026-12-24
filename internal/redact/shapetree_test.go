package redact

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// madeSets are values that go to the vendor as made-up keys, by kind.
var madeSets = []struct {
	kind string
	f    func(i int) string
}{
	{"API_KEY", func(i int) string { return fmt.Sprintf("sk-proj-%07dAbCdEfGhIjKlMnOp%05d", i, i*7919%100_000) }},
	{"SECRET", func(i int) string { return fmt.Sprintf("hx9build%07d", i) }},
	{"IP", func(i int) string { return fmt.Sprintf("51.%d.%d.%d", 1+i/40000, 1+i/200%200, 1+i%200) }},
	{"USERNAME", func(i int) string { return fmt.Sprintf("jroe%06d", i) }},
}

// made holds n values of each of madeSets and gives what each goes as.
func made(t *testing.T, n int) (as []string) {
	t.Helper()
	Forget()
	put := Options{Shape: true}.put()
	for _, set := range madeSets {
		for i := range n {
			f := put(set.kind, set.f(i))
			if strings.HasPrefix(f, "{{") || f == set.f(i) {
				t.Fatalf("%s went as %q", set.kind, f)
			}
			as = append(as, f)
		}
	}
	return as
}

// A reply's every string was searched for every made-up key held, one by
// one, twice over: with 10,000 of them (a log's addresses) a reply of 2,000
// events took seconds longer. What a text costs doesn't follow how many
// are held.
func TestManyMadeKeysCostAsFewDo(t *testing.T) {
	defer Forget()
	tried := 0
	shapesTried = func(n int) { tried += n }
	defer func() { shapesTried = nil }()
	cost := func(n int) map[string]int {
		as := made(t, n)
		// no word twice: a place that passes shapeTree.bits by chance
		// counts once
		text := "The service reads its settings when it starts, then waits for work. "
		for i := range madeSets {
			text += as[i*n+n/2] + " and "
		}
		out := map[string]int{}
		for name, f := range map[string]func(){
			"put back": func() {
				got := map[string]int{}
				restoreShapes(text, got)
				if len(got) != len(madeSets) {
					t.Fatalf("%d held: put back %v", n, got)
				}
			},
			"at its end": func() { shapeTail(text + "public-ip-") },
			"in a reply": func() { hasShapes([]byte(text)) },
			"outside":    func() { outsideShapes(text, []span{{start: 1, end: 4}}) },
		} {
			tried = 0
			f()
			if out[name] = tried; tried == 0 {
				t.Fatalf("%s: nothing counted", name)
			}
		}
		return out
	}
	few, many := cost(100), cost(6400)
	for name, n := range many {
		if n > 4*few[name]+40*len(madeSets) {
			t.Errorf("%s: went through %d with 64 times as many held as when it went through %d", name, n, few[name])
		}
	}
}

// inPlainly is where the made-up keys are in s, those found in any case
// (fold) or the others, every one held looked for at every place.
func inPlainly(s string, fold bool) (at []shapeAt) {
	if fold {
		s = lowerASCII(s)
	}
	for i := range len(s) {
		for f, kind := range shapes {
			if foldStandIn(kind) == fold && strings.HasPrefix(s[i:], f) {
				at = append(at, shapeAt{i, i + len(f), f})
			}
		}
	}
	return at
}

// putPlainly is restoreShapes with inPlainly. A name cut short against
// another can make one more, over both: the first is put back.
func putPlainly(s string, put map[string]int) string {
	for _, fold := range []bool{false, true} {
		var b strings.Builder
		last := 0
		for _, p := range inPlainly(s, fold) {
			if p.a < last || shapes[p.f] == "IP" && !wholeAddr(s, p.a, p.z) {
				continue
			}
			b.WriteString(s[last:p.a] + values[p.f])
			put[p.f]++
			last = p.z
		}
		s = b.String() + s[last:]
	}
	return s
}

// The tree finds what looking for each made-up key at each place does: put
// back, at the end of a piece, in a reply and beside the finds of a request.
func TestMadeKeysFoundAsPlainly(t *testing.T) {
	defer Forget()
	r := rand.New(rand.NewPCG(24, 12))
	// as few as a list holds, and enough for forks
	for _, held := range []int{1, 5, 60} {
		as := made(t, held)
		found := 0
		for range 1500 {
			var b strings.Builder
			for range 1 + r.IntN(6) {
				f := as[r.IntN(len(as))]
				switch r.IntN(8) {
				case 0:
					f = strings.ToUpper(f)
				case 1:
					f = strings.ToUpper(f[:1]) + f[1:]
				case 2:
					f = f[:1+r.IntN(len(f)-1)]
				case 3:
					f = f[r.IntN(len(f)):]
				case 4:
					f = "public-ip-"
				}
				b.WriteString(f)
				b.WriteString([]string{" ", "", ".", "-", ".lan ", ":443 ", "，", "s", "@"}[r.IntN(9)])
			}
			s := b.String()
			if r.IntN(2) == 0 { // a piece ends anywhere
				s = s[:r.IntN(len(s)+1)]
			}
			at := append(inPlainly(s, false), inPlainly(s, true)...)
			found += len(at)
			whole := 0
			for _, p := range at {
				whole = max(whole, p.z)
			}

			put, wantPut := map[string]int{}, map[string]int{}
			want := putPlainly(s, wantPut)
			if got := restoreShapes(s, put); got != want || !maps.Equal(put, wantPut) {
				t.Fatalf("%q put back as\n%q %v, not\n%q %v", s, got, put, want, wantPut)
			}

			tail := 0
			for f, kind := range shapes {
				for k := tail + 1; k < len(f) && k <= len(s)-whole; k++ {
					end := s[len(s)-k:]
					if strings.HasPrefix(f, end) || foldStandIn(kind) && strings.HasPrefix(f, lowerASCII(end)) {
						tail = k
					}
				}
			}
			if got := shapeTail(s); got != tail {
				t.Fatalf("%q: %d held at its end, not %d", s, got, tail)
			}
			if got := hasShapes([]byte(s)); got != (len(at) > 0) {
				t.Fatalf("%q: has one %v, not %v", s, got, len(at) > 0)
			}

			var finds, left []span
			for range r.IntN(6) {
				a := r.IntN(len(s) + 1)
				f := span{start: a, end: min(len(s), a+1+r.IntN(12))}
				finds = append(finds, f)
				if !slices.ContainsFunc(at, func(p shapeAt) bool { return f.start < p.z && f.end > p.a }) {
					left = append(left, f)
				}
			}
			if got := outsideShapes(s, finds); !slices.Equal(got, left) {
				t.Fatalf("%q: finds left %v, not %v", s, got, left)
			}
		}
		if found < 1000 {
			t.Fatalf("only %d made-up keys in the texts", found)
		}
	}
}

// A value put back is not looked at again. Here it makes a made-up name with
// the text before it, and whether that one was put back too went by the
// order of a map.
func TestPutBackValueNotReadAgain(t *testing.T) {
	defer Forget()
	for range 30 {
		Forget()
		mu.Lock()
		for f, v := range map[string]string{"gxavjdxj": "first", "nchklupq": "jroe34"} {
			values[f] = v
			addShape(f, "USERNAME")
		}
		mu.Unlock()
		if got := restoreShapes("~gxavjdxnchklupq/", nil); got != "~gxavjdxjroe34/" {
			t.Fatalf("put back as %q", got)
		}
	}
}

// What makeRoom lets go is found no more, and what it keeps still is.
func TestMadeKeysLetGo(t *testing.T) {
	defer Forget()
	as := made(t, 40)
	mu.Lock()
	for i, f := range as {
		if i%2 == 0 {
			used[f] = 0 // the longest ago
		}
	}
	for i := len(values); i < maxValues; i++ {
		p := fmt.Sprint("other", i)
		values[p], used[p] = "short", 1
	}
	clock += 2
	for i, f := range as {
		if i%2 == 1 {
			touch(f)
		}
	}
	makeRoom()
	mu.Unlock()
	for i, f := range as {
		if got := hasShapes([]byte("got " + f)); got != (i%2 == 1) {
			t.Errorf("%q, %d: found %v", f, i, got)
		}
		if got := restoreShapes("got "+f, nil); (got == "got "+f) != (i%2 == 0) {
			t.Errorf("%q, %d: put back as %q", f, i, got)
		}
	}
}
