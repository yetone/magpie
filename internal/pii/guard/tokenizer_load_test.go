package guard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeTokenizer writes a Unigram tokenizer.json of the pieces and
// scores, indented as Hugging Face's tokenizers save it.
func writeTokenizer(t testing.TB, pieces []string, scores []float64) (string, int) {
	t.Helper()
	vocab := make([][2]any, len(pieces))
	for i, p := range pieces {
		vocab[i] = [2]any{p, scores[i]}
	}
	doc := map[string]any{
		"added_tokens": []map[string]any{{"id": 0, "content": "<s>", "special": true}},
		"model":        map[string]any{"type": "Unigram", "unk_id": 0, "vocab": vocab},
		"normalizer":   map[string]any{"type": "Precompiled", "precompiled_charsmap": "BAAAAAAAAAA="},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tokenizer.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, len(b)
}

// The vocabulary is read from the file's bytes in place, each piece and
// score as it was read before: whitespace and newlines between the
// entries, scores written as integers, with exponents and as -0, and
// pieces with escapes or bytes that aren't UTF-8.
func TestTokenizerVocabForms(t *testing.T) {
	pieces := []string{"<unk>", "▁the", `a"b`, `\`, "é", "x\ny", "\t", "中文", "🙂", "a\x00b"}
	scores := []float64{0, -1.5, -2, -3e-7, -4.25e+3, -12.345678901234567, 1, -100, -0.5, -7}
	path, _ := writeTokenizer(t, pieces, scores)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// a score as an exponent and as -0, as another writer might put them
	b = bytes.Replace(b, []byte("-100"), []byte("-1E+2"), 1)
	b = bytes.Replace(b, []byte("\n        0\n"), []byte("\n        -0\n"), 1)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	tk, err := loadTokenizer(path, len(pieces))
	if err != nil {
		t.Fatal(err)
	}
	for id, p := range pieces {
		got, ok := tk.pieces.find([]byte(p))
		if !ok || got != id || tk.scores[id] != scores[id] {
			t.Errorf("%q: id %d %v score %v, want %d %v", p, got, ok, tk.scores[id], id, scores[id])
		}
	}
	if want := len("中文"); tk.maxLen != want {
		t.Errorf("longest piece %d bytes, want %d", tk.maxLen, want)
	}
	if len(tk.special) != 1 || tk.special[0].text != "<s>" {
		t.Errorf("special tokens %v", tk.special)
	}

	// a piece not UTF-8 in the file reads as JSON reads it
	bad := bytes.Replace(b, []byte(`"中文"`), []byte("\"\xff\xfe\""), 1)
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	tk, err = loadTokenizer(path, len(pieces))
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := tk.pieces.find([]byte("��")); !ok || id != 7 {
		t.Errorf("a piece not UTF-8 read as id %d %v, want 7", id, ok)
	}

	for name, doc := range map[string]string{
		"a count":            "",
		"not a list":         `{"model":{"type":"Unigram","vocab":{"a":1}}}`,
		"an entry not pair":  `{"model":{"type":"Unigram","vocab":[["a"]]}}`,
		"a score not number": `{"model":{"type":"Unigram","vocab":[["a","b"]]}}`,
		"not Unigram":        `{"model":{"type":"BPE","vocab":[["a",1]]}}`,
	} {
		if doc != "" {
			if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		n := len(pieces) + 1
		if doc != "" {
			n = 1
		}
		if _, err := loadTokenizer(path, n); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// Loading the embedder's 250,002 pieces allocated 8.5 times its file
// (136 MB for 16 MB on a live magpie): every entry was copied as a pair
// of json.RawMessage, in a list grown to 250,002. Read in place, it is
// the file and what the tokenizer keeps.
func TestTokenizerLoadReadsVocabInPlace(t *testing.T) {
	const n = 250002
	pieces := make([]string, n)
	scores := make([]float64, n)
	for i := range pieces {
		pieces[i] = fmt.Sprintf("▁w%d", i)
		scores[i] = -float64(i%9973)/97 - 1
	}
	path, size := writeTokenizer(t, pieces, scores)
	if _, err := loadTokenizer(path, n); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	tk, err := loadTokenizer(path, n)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	got := after.TotalAlloc - before.TotalAlloc
	t.Logf("a %d-byte file: %d bytes, %d allocations", size, got, after.Mallocs-before.Mallocs)
	if got > uint64(size)*2 {
		t.Errorf("loading a %d-byte tokenizer.json allocated %d bytes (%.1f×)", size, got, float64(got)/float64(size))
	}
	if id, ok := tk.pieces.find([]byte("▁w12345")); !ok || id != 12345 || tk.scores[id] != scores[12345] {
		t.Errorf("▁w12345: %d %v %v", id, ok, tk.scores[id])
	}
	if !strings.HasPrefix(tk.pieces.text, "▁w0▁w1") {
		t.Errorf("text starts %q", tk.pieces.text[:16])
	}
}
