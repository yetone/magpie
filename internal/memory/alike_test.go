package memory

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func mem(id, text string, at time.Time, session string) *Memory {
	m := &Memory{ID: id, Text: text, Kind: Fact, Scope: Global, Origin: FromAgent, Status: Active, Created: at, Updated: at}
	if session != "" {
		m.Sources = []Source{{Agent: "codex", Session: session, At: at}}
	}
	return m
}

func groupOf(gs [][]*Memory, id string) int {
	for k, g := range gs {
		if slices.ContainsFunc(g, func(m *Memory) bool { return m.ID == id }) {
			return k
		}
	}
	return -1
}

// unit is a random vector of n, or one near v when v is given.
func unit(r *rand.Rand, n int, v []float32, noise float64) []float32 {
	out := make([]float32, n)
	var sq float64
	for i := range out {
		x := r.NormFloat64()
		if v != nil {
			x = float64(v[i]) + noise*x/math.Sqrt(float64(n))
		}
		out[i] = float32(x)
		sq += x * x
	}
	for i := range out {
		out[i] /= float32(math.Sqrt(sq))
	}
	return out
}

// Alike puts what may say the same thing in one group, wherever it sits
// in the scope: words shared, vectors near, or one conversation's
// memories one after another. Every memory is in one group, one alone
// when nothing pairs it, and no group passes MaxGroup.
func TestAlikeGroups(t *testing.T) {
	at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	var ms []*Memory
	add := func(m *Memory) { ms = append(ms, m) }
	add(mem("w1", "Releases ship to production every Tuesday", at, ""))
	for i := range 200 {
		add(mem(fmt.Sprintf("f%d", i), fmt.Sprintf("Fact zq%dx holds", i), at.Add(time.Duration(i)*time.Minute), ""))
	}
	add(mem("w2", "Releases ship to production each Tuesday afternoon", at.Add(time.Hour), ""))
	add(mem("v1", "部署前先跑完整测试", at, ""))
	add(mem("v2", "Run the whole suite before a deploy", at, ""))
	add(mem("s2", "Second from the chat", at.Add(2*time.Minute), "chat"))
	add(mem("s1", "First from the chat", at.Add(time.Minute), "chat"))
	for i := range 45 {
		add(mem(fmt.Sprintf("t%d", i), fmt.Sprintf("Observed build of service alpha finished green run %d", i), at, ""))
	}
	r := rand.New(rand.NewPCG(1, 2))
	vs := make([][]float32, len(ms))
	for i := range vs {
		vs[i] = unit(r, 384, nil, 0)
	}
	vi := slices.IndexFunc(ms, func(m *Memory) bool { return m.ID == "v1" })
	vs[vi+1] = unit(r, 384, vs[vi], 0.3)
	vs[slices.IndexFunc(ms, func(m *Memory) bool { return m.ID == "f7" })] = nil // not read yet
	old := Vectors
	Vectors = func(got []*Memory) [][]float32 { return vs }
	t.Cleanup(func() { Vectors = old })

	gs := Alike(ms)
	n := 0
	for _, g := range gs {
		n += len(g)
		if len(g) > MaxGroup {
			t.Fatalf("a group of %d", len(g))
		}
	}
	if n != len(ms) {
		t.Fatalf("%d of %d in groups", n, len(ms))
	}
	for _, p := range [][2]string{{"w1", "w2"}, {"v1", "v2"}, {"s1", "s2"}} {
		if groupOf(gs, p[0]) != groupOf(gs, p[1]) {
			t.Errorf("%s and %s apart", p[0], p[1])
		}
	}
	if g := gs[groupOf(gs, "s1")]; len(g) != 2 || g[0].ID != "s2" {
		t.Errorf("chat's group in ms's order: %v", g)
	}
	for _, id := range []string{"f0", "f7", "f199"} {
		if len(gs[groupOf(gs, id)]) != 1 {
			t.Errorf("%s isn't alone", id)
		}
	}
	// the 45 templated ones are in groups of MaxGroup at most, and
	// none alone
	for _, id := range []string{"t0", "t44"} {
		if g := gs[groupOf(gs, id)]; len(g) < 2 {
			t.Errorf("%s alone", id)
		}
	}
	// switched off, words and conversations still find theirs
	Vectors = nil
	gs = Alike(ms)
	if groupOf(gs, "w1") != groupOf(gs, "w2") || groupOf(gs, "s1") != groupOf(gs, "s2") || groupOf(gs, "v1") == groupOf(gs, "v2") {
		t.Fatal("without vectors")
	}
}

// Vectors at the edge of dupNear are paired however their signatures
// fall: the signature only spares the cosines of pairs far apart.
func TestAlikeNearTheEdge(t *testing.T) {
	at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	r := rand.New(rand.NewPCG(5, 6))
	var ms []*Memory
	var vs [][]float32
	for i := range 200 {
		ms = append(ms, mem(fmt.Sprintf("m%d", i), fmt.Sprintf("Fact zq%dx holds", i), at, ""))
		if i%2 == 0 {
			vs = append(vs, unit(r, 384, nil, 0))
			continue
		}
		// cosine ~0.82 to the one before
		v := unit(r, 384, vs[i-1], 0.7)
		if c := dot(v, vs[i-1]); c < dupNear || c > 0.88 {
			t.Fatalf("planted at %.3f", c)
		}
		vs = append(vs, v)
	}
	old := Vectors
	Vectors = func([]*Memory) [][]float32 { return vs }
	t.Cleanup(func() { Vectors = old })
	gs := Alike(ms)
	for i := 0; i < 200; i += 2 {
		if groupOf(gs, ms[i].ID) != groupOf(gs, ms[i+1].ID) || len(gs[groupOf(gs, ms[i].ID)]) != 2 {
			t.Fatalf("pair %d: %v", i, gs[groupOf(gs, ms[i].ID)])
		}
	}
}

// What Alike costs on the largest scope a tidy is known to meet: 4,667
// memories (#8815) with every vector read, and 44,760 (the import #8754
// was about) in one scope, where each is compared with the newest only
// (vecPairs). The planted pair is found in both. Words drawn evenly from
// 3,000 are the worst case for prefix filtering: real text's common words
// sort last and stay out of the prefixes.
func TestAlikeLargeScope(t *testing.T) {
	if testing.Short() {
		t.Skip("large")
	}
	at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	r := rand.New(rand.NewPCG(3, 4))
	words := make([]string, 3000)
	for i := range words {
		words[i] = fmt.Sprintf("w%dq", i)
	}
	for _, n := range []int{4667, 44760} {
		ms := make([]*Memory, n)
		vs := make([][]float32, n)
		for i := range ms {
			var text string
			for range 8 + r.IntN(10) {
				text += words[r.IntN(len(words))] + " "
			}
			ms[i] = mem(fmt.Sprintf("m%d", i), text, at.Add(time.Duration(i)*time.Second), fmt.Sprintf("s%d", i/7))
			vs[i] = unit(r, 384, nil, 0)
		}
		// the newest says again what the oldest said, in other words
		vs[n-1] = unit(r, 384, vs[0], 0.3)
		old := Vectors
		Vectors = func([]*Memory) [][]float32 { return vs }
		start := time.Now()
		gs := Alike(ms)
		took := time.Since(start)
		Vectors = old
		if groupOf(gs, "m0") != groupOf(gs, fmt.Sprintf("m%d", n-1)) {
			t.Fatalf("%d: the planted pair apart", n)
		}
		start = time.Now()
		Alike(ms)
		t.Logf("%d memories: %d groups in %v, %v without vectors", n, len(gs), took, time.Since(start))
	}
}
