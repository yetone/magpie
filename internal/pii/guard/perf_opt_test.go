package guard

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func BenchmarkTokenizerUnigram(b *testing.B) {
	pieces := map[string]int{
		"▁": 1, "hello": 2, "world": 3, "inter": 4, "nation": 5, "al": 6,
		"token": 7, "izer": 8, "h": 9, "e": 10, "l": 11, "o": 12,
		"中": 13, "文": 14, "中文": 15, "测": 16, "试": 17, "测试": 18,
		"性": 19, "能": 20, "性能": 21, "优": 22, "化": 23, "优化": 24,
	}
	scores := make([]float64, 30)
	for i := range scores {
		scores[i] = -float64(i%5 + 1)
	}
	tk := &tokenizer{pieces: piecesOf(pieces), scores: scores, unk: 0, unkCost: -20, maxLen: 18}
	sample := "▁internationaltokenizer中文测试性能优化internationaltokenizer中文测试性能优化"
	var word []nchar
	for i := 0; i < len(sample); {
		r, n := utf8.DecodeRuneInString(sample[i:])
		word = append(word, nchar{r: r, s: i, e: i + n})
		i += n
	}
	var enc encoding
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		enc.t, enc.word, enc.out = tk, append(enc.word[:0], word...), enc.out[:0]
		enc.split()
		if len(enc.out) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestTokenizerUnigramMatchesReference(t *testing.T) {
	pieces := map[string]int{
		"▁": 1, "a": 2, "b": 3, "ab": 4, "bc": 5, "abc": 6,
		"中": 7, "文": 8, "中文": 9, "inter": 10, "nation": 11, "al": 12,
	}
	scores := []float64{-20, -1, -2, -2, -3, -3.5, -4, -1.5, -1.5, -2.5, -1, -1, -1}
	tk := &tokenizer{pieces: piecesOf(pieces), scores: scores, unk: 0, unkCost: -15, maxLen: 12}

	ref := func(word []nchar) []token {
		var sb strings.Builder
		at := make([]int, 0, len(word)+1)
		for _, c := range word {
			at = append(at, sb.Len())
			sb.WriteRune(c.r)
		}
		s := sb.String()
		at = append(at, len(s))
		charAt := make(map[int]int, len(at))
		for i, b := range at {
			charAt[b] = i
		}
		type node struct {
			score float64
			from  int
			id    int
			set   bool
		}
		best := make([]node, len(s)+1)
		best[0].set = true
		for ci := 0; ci < len(word); ci++ {
			from := at[ci]
			if !best[from].set {
				continue
			}
			base := best[from].score
			single := false
			mb := at[ci+1] - from
			for cj := ci + 1; cj <= len(word) && at[cj]-from <= tk.maxLen; cj++ {
				to := at[cj]
				id, ok := pieces[s[from:to]]
				if !ok {
					continue
				}
				c := base + tk.scores[id]
				if n := &best[to]; !n.set || c > n.score {
					*n = node{c, from, id, true}
				}
				if to-from == mb {
					single = true
				}
			}
			if !single {
				to := from + mb
				c := base + tk.unkCost
				if n := &best[to]; !n.set || c > n.score {
					*n = node{c, from, tk.unk, true}
				}
			}
		}
		var rev []token
		for to := len(s); to > 0; {
			n := best[to]
			rev = append(rev, token{n.id, word[charAt[n.from]].s, word[charAt[to]-1].e})
			to = n.from
		}
		var out []token
		for i := len(rev) - 1; i >= 0; i-- {
			x := rev[i]
			if x.id == tk.unk && len(out) > 0 && out[len(out)-1].id == tk.unk && i < len(rev)-1 {
				out[len(out)-1].end = x.end
				continue
			}
			out = append(out, x)
		}
		return out
	}

	cases := []string{
		"",
		"▁abc",
		"▁xyz中文pqrst",
		"▁internationalxyzabc中文测试",
		// Exceeds 64-rune stack buffer to exercise heap fallback.
		"▁" + strings.Repeat("international中文xyz", 8),
	}
	for _, sample := range cases {
		var word []nchar
		for i := 0; i < len(sample); {
			r, n := utf8.DecodeRuneInString(sample[i:])
			word = append(word, nchar{r: r, s: i, e: i + n})
			i += n
		}
		enc := encoding{t: tk, word: slices.Clone(word)}
		enc.split()
		got := enc.out
		want := ref(word)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("sample %q:\n got %+v\nwant %+v", sample, got, want)
		}
	}
}
