package guard

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The piece index finds what the map it replaces found: every piece's
// first id, a piece there twice included, and nothing for bytes no piece
// is, the empty bytes and a piece's prefix or extension among them.
func TestPieceIndexAsMap(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	alphabet := []string{"a", "b", "▁", "é", "中", "x", "\x00", "🙂"}
	for _, n := range []int{0, 1, 2, 7, 1000, 40003} {
		var text strings.Builder
		starts := []uint32{0}
		want := map[string]int{}
		var pieces []string
		for id := range n {
			var p string
			if id > 0 && rng.IntN(20) == 0 {
				p = pieces[rng.IntN(len(pieces))] // there twice
			} else {
				for range rng.IntN(6) + 1 {
					p += alphabet[rng.IntN(len(alphabet))]
				}
			}
			pieces = append(pieces, p)
			text.WriteString(p)
			starts = append(starts, uint32(text.Len()))
			if _, ok := want[p]; !ok {
				want[p] = id
			}
		}
		x := newPieceIndex(text.String(), starts)
		ask := append([]string{"", "zz"}, pieces...)
		for _, p := range pieces {
			ask = append(ask, p+"a", p[:len(p)-1])
		}
		for _, q := range ask {
			id, ok := x.find([]byte(q))
			wid, wok := want[q]
			if ok != wok || id != wid {
				t.Fatalf("%d pieces: find(%q) = %d %v, want %d %v", n, q, id, ok, wid, wok)
			}
		}
	}
	var zero pieceIndex
	if _, ok := zero.find([]byte("a")); ok {
		t.Fatal("an empty index found a piece")
	}
}

// A piece the file writes with an escape ("▁", "\"") is read as
// the text it stands for, and one written plainly as its bytes.
func TestTokenizerPiecesEscaped(t *testing.T) {
	vocab := [][2]any{{"<unk>", 0.0}, {"▁the", -1.5}, {`a"b`, -2.0}, {`\`, -3.0}, {"é", -4.0}}
	doc := map[string]any{
		"model":      map[string]any{"type": "Unigram", "unk_id": 0, "vocab": vocab},
		"normalizer": map[string]any{"type": "Precompiled", "precompiled_charsmap": "BAAAAAAAAAA="},
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	// written with escapes, as Python's json.dump does
	b = []byte(strings.ReplaceAll(string(b), "▁", `▁`))
	path := filepath.Join(t.TempDir(), "tokenizer.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	tk, err := loadTokenizer(path, len(vocab))
	if err != nil {
		t.Fatal(err)
	}
	for id, v := range vocab {
		got, ok := tk.pieces.find([]byte(v[0].(string)))
		if !ok || got != id || tk.scores[id] != v[1].(float64) {
			t.Errorf("%q: id %d %v score %v, want %d %v", v[0], got, ok, tk.scores[id], id, v[1])
		}
	}
	if tk.maxLen != len("▁the") {
		t.Errorf("longest piece %d bytes, want %d", tk.maxLen, len("▁the"))
	}
}

// piecesOf is the index of pieces, by their ids; an id no piece has is
// given bytes no text's runes are (0xff).
func piecesOf(pieces map[string]int) pieceIndex {
	n := 0
	for _, id := range pieces {
		n = max(n, id+1)
	}
	byID := make([]string, n)
	for id := range byID {
		byID[id] = "\xff" + strconv.Itoa(id)
	}
	for p, id := range pieces {
		byID[id] = p
	}
	var text strings.Builder
	starts := []uint32{0}
	for _, p := range byID {
		text.WriteString(p)
		starts = append(starts, uint32(text.Len()))
	}
	return newPieceIndex(text.String(), starts)
}

// realTokenizer is the tokenizer.json MAGPIE_TOKENIZER names (the
// embedder's, 250,002 pieces), and its count of pieces.
func realTokenizer(tb testing.TB) (string, int) {
	path := os.Getenv("MAGPIE_TOKENIZER")
	if path == "" {
		tb.Skip("MAGPIE_TOKENIZER is not set")
	}
	n := embVocab
	if strings.Contains(path, "guard") {
		n = vocabSize
	}
	return path, n
}

func heapNow() uint64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// BenchmarkTokenizerReal loads the real tokenizer (held-MB is what it
// holds) and encodes the embedder's test texts with it.
func BenchmarkTokenizerReal(b *testing.B) {
	path, n := realTokenizer(b)
	base := heapNow()
	tk, err := loadTokenizer(path, n)
	if err != nil {
		b.Fatal(err)
	}
	held := heapNow() - base
	raw, err := os.ReadFile("testdata/embedder.json")
	if err != nil {
		b.Fatal(err)
	}
	var texts []struct{ Text string }
	if err := json.Unmarshal(raw, &texts); err != nil {
		b.Fatal(err)
	}
	var all []string
	for _, w := range texts {
		all = append(all, w.Text)
	}
	text := strings.Join(all, " ")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tk.encode(text)
	}
	b.ReportMetric(float64(held)/(1<<20), "held-MB")
	b.ReportMetric(float64(len(text)), "text-bytes")
	runtime.KeepAlive(tk)
}

func BenchmarkTokenizerLoad(b *testing.B) {
	path, n := realTokenizer(b)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := loadTokenizer(path, n); err != nil {
			b.Fatal(err)
		}
	}
}
