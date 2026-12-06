package memory

import (
	"cmp"
	"maps"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
)

// Finding what may say the same thing, in code, for the nightly tidy
// (memdistill's Dream) to show the model together: before, it showed each
// scope in windows of 120 in kind order, so two memories in different
// windows were never compared, and every window cost a request whether it
// held a duplicate or not (ApocalypseYun, #8815).

// Two memories are shown together when they share dupShare of their words
// (Jaccard, each with dupWords or more), when their vectors are dupNear or
// nearer (search by meaning on), or when they came from one conversation.
// The model judges; these only have to find what it should look at, so
// they are looser than alike, which decides on its own.
const (
	dupShare = 0.5
	dupWords = 4
	dupNear  = 0.75
	// MaxGroup caps a group: templated memories (an automation's
	// observations) chain into one of thousands otherwise
	MaxGroup = 20
	// vecPairs caps the pairs of vectors compared a call (by signature
	// first, nearPairs); past it, each memory is compared with the
	// newest vecPairs/n only
	vecPairs = 250_000_000
)

// Vectors, when set (memembed, with search by meaning switched on), is
// the vector of each of ms that was read already, nil for one not read
// yet. It never reads one itself, so it costs nothing but the lookup.
var Vectors func(ms []*Memory) [][]float32

// Alike is ms, one scope's memories, in groups of those that may say the
// same thing, each in one group and a group of one when nothing pairs
// it, none past MaxGroup. Groups go in the order of their first member in
// ms, and each its members in ms's order. The strongest pairs join first:
// vectors, then words, then a conversation's memories one after another.
func Alike(ms []*Memory) [][]*Memory {
	n := len(ms)
	type pair struct {
		i, j int
		tier int // 0 vectors, 1 words, 2 a conversation
		w    float64
	}
	var pairs []pair
	if Vectors != nil {
		for _, p := range nearPairs(ms, Vectors(ms)) {
			pairs = append(pairs, pair{p.i, p.j, 0, p.w})
		}
	}
	for _, p := range wordPairs(ms) {
		pairs = append(pairs, pair{p.i, p.j, 1, p.w})
	}
	// a conversation's memories in the order they were written
	bySession := map[string][]int{}
	for i, m := range ms {
		seen := map[string]bool{}
		for _, s := range m.Sources {
			if s.Session == "" {
				continue
			}
			k := s.Agent + "/" + s.Session
			if !seen[k] {
				seen[k] = true
				bySession[k] = append(bySession[k], i)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(bySession)) {
		is := bySession[k]
		slices.SortStableFunc(is, func(a, b int) int { return ms[a].Created.Compare(ms[b].Created) })
		for x := 1; x < len(is); x++ {
			pairs = append(pairs, pair{is[x-1], is[x], 2, 0})
		}
	}
	slices.SortStableFunc(pairs, func(a, b pair) int {
		return cmp.Or(a.tier-b.tier, cmp.Compare(b.w, a.w), a.i-b.i, a.j-b.j)
	})
	up, size := make([]int, n), make([]int, n)
	for i := range up {
		up[i], size[i] = i, 1
	}
	root := func(i int) int {
		for up[i] != i {
			up[i] = up[up[i]]
			i = up[i]
		}
		return i
	}
	for _, p := range pairs {
		a, b := root(p.i), root(p.j)
		if a == b || size[a]+size[b] > MaxGroup {
			continue
		}
		if b < a {
			a, b = b, a
		}
		up[b], size[a] = a, size[a]+size[b]
	}
	at := map[int]int{}
	var out [][]*Memory
	for i, m := range ms {
		r := root(i)
		k, ok := at[r]
		if !ok {
			k = len(out)
			at[r] = k
			out = append(out, nil)
		}
		out[k] = append(out[k], m)
	}
	return out
}

type scored struct {
	i, j int
	w    float64
}

// wordPairs are the pairs of ms sharing dupShare of their words, found by
// prefix filtering (as alikeOf), so a scope of thousands isn't compared
// pair by pair.
func wordPairs(ms []*Memory) []scored {
	words := make([][]string, len(ms))
	freq := map[string]int{}
	for i, m := range ms {
		w := Words(m.Text)
		slices.Sort(w)
		w = slices.Compact(w)
		if len(w) < dupWords {
			continue
		}
		words[i] = w
		for _, x := range w {
			freq[x]++
		}
	}
	vocab := slices.Collect(maps.Keys(freq))
	slices.SortFunc(vocab, func(a, b string) int { return cmp.Or(freq[a]-freq[b], strings.Compare(a, b)) })
	rank := make(map[string]int32, len(vocab))
	for i, x := range vocab {
		rank[x] = int32(i)
	}
	nums := make([][]int32, len(ms))
	for i, w := range words {
		if w == nil {
			continue
		}
		nums[i] = make([]int32, len(w))
		for k, x := range w {
			nums[i][k] = rank[x]
		}
		slices.Sort(nums[i])
	}
	var out []scored
	index := make([][]int, len(vocab))
	seen := make([]int, len(ms))
	for i, w := range nums {
		for _, x := range w[:prefixAt(len(w), dupShare)] {
			for _, j := range index[x] {
				if seen[j] == i+1 {
					continue
				}
				seen[j] = i + 1
				if n, of := shared(nums[j], w, dupShare); n > 0 && float64(n) >= dupShare*float64(of) {
					out = append(out, scored{j, i, float64(n) / float64(of)})
				}
			}
			index[x] = append(index[x], i)
		}
	}
	return out
}

// nearPairs are the pairs of ms whose vectors (vs, nil for one not read)
// are dupNear or nearer. A pair's cosine is worked out only when their
// signs over sigBits random planes (SimHash) differ in sigNear or fewer:
// that takes a pair of dupNear (41° apart, ~29 bits on average, sd ~5)
// all but ~0.1% of the time, and two unrelated (90°, ~64 bits) almost
// never, so a scope of 4,667 compares ~11M signatures and a few thousand
// vectors instead of ~11M vectors. Every pair is compared up to vecPairs;
// past it, each with the newest vecPairs/n only.
func nearPairs(ms []*Memory, vs [][]float32) []scored {
	if len(vs) != len(ms) {
		return nil
	}
	var have []int
	dim := 0
	for i, v := range vs {
		if len(v) > 0 && (dim == 0 || len(v) == dim) {
			dim = len(v)
			have = append(have, i)
		}
	}
	n := len(have)
	if n < 2 {
		return nil
	}
	// the newest first: past the cap, they are the ones compared with all
	slices.SortStableFunc(have, func(a, b int) int { return ms[b].Updated.Compare(ms[a].Updated) })
	newest := n
	if n*(n-1)/2 > vecPairs {
		newest = max(1, vecPairs/n)
	}
	planes := planesFor(dim)
	sigs := make([][sigBits / 64]uint64, n)
	for x, i := range have {
		v := vs[i]
		for b, p := range planes {
			if dot(p, v) >= 0 {
				sigs[x][b/64] |= 1 << (b % 64)
			}
		}
	}
	var out []scored
	for x := 0; x < newest; x++ {
		a, sa := vs[have[x]], sigs[x]
		for y := x + 1; y < n; y++ {
			sb := sigs[y]
			d := 0
			for k := range sa {
				d += bits.OnesCount64(sa[k] ^ sb[k])
			}
			if d > sigNear {
				continue
			}
			if w := dot(a, vs[have[y]]); w >= dupNear {
				i, j := have[x], have[y]
				if j < i {
					i, j = j, i
				}
				out = append(out, scored{i, j, w})
			}
		}
	}
	return out
}

const (
	sigBits = 128
	sigNear = 44
)

var planeMemo struct {
	sync.Mutex
	dim    int
	planes [][]float32
}

// planesFor is sigBits random planes through the origin in dim, the same
// every call.
func planesFor(dim int) [][]float32 {
	planeMemo.Lock()
	defer planeMemo.Unlock()
	if planeMemo.dim == dim {
		return planeMemo.planes
	}
	r := rand.New(rand.NewPCG(8815, uint64(dim)))
	ps := make([][]float32, sigBits)
	for b := range ps {
		ps[b] = make([]float32, dim)
		for i := range ps[b] {
			ps[b][i] = float32(r.NormFloat64())
		}
	}
	planeMemo.dim, planeMemo.planes = dim, ps
	return ps
}

func dot(a, b []float32) float64 {
	var s0, s1, s2, s3 float32
	i := 0
	for ; i+4 <= len(a) && i+4 <= len(b); i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	for ; i < len(a) && i < len(b); i++ {
		s0 += a[i] * b[i]
	}
	return float64(s0 + s1 + s2 + s3)
}
