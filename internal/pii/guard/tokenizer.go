package guard

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"math/bits"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// The tokenizer is the model's tokenizer.json as Hugging Face's
// tokenizers library runs it (XLM-RoBERTa's): special tokens split out
// first, then SentencePiece's precompiled normalization (NFKC and the
// like), a split at whitespace, Metaspace's "▁", and a Unigram model
// over its pieces. Each token says which bytes of the text it came
// from, as the library's offsets do. AstrLink Guard's has 40,003 pieces
// (vocabSize), the embedder's 250,002 (embedder.go).

const vocabSize = 40003

type tokenizer struct {
	pieces  pieceIndex
	scores  []float64
	maxLen  int // the longest piece, in bytes
	unk     int
	unkCost float64
	special []special
	trie    []uint32 // the charsmap's double array
	norm    []byte   // and the strings it points at
	// dropSpace is a pre-tokenizer that starts with WhitespaceSplit (the
	// embedder's): every run of whitespace is dropped, after a digit too
	dropSpace bool
}

type special struct {
	text   string
	id     int
	lstrip bool
}

// token is a piece's id, and the bytes of the text [start, end) it is
// for.
type token struct {
	id         int
	start, end int
}

func loadTokenizer(path string, size int) (*tokenizer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		AddedTokens []struct {
			ID      int    `json:"id"`
			Content string `json:"content"`
			Special bool   `json:"special"`
			Lstrip  bool   `json:"lstrip"`
		} `json:"added_tokens"`
		Normalizer struct {
			Type        string `json:"type"`
			Normalizers []struct {
				Type    string `json:"type"`
				Charmap string `json:"precompiled_charsmap"`
			} `json:"normalizers"`
			Charmap string `json:"precompiled_charsmap"`
		} `json:"normalizer"`
		PreTokenizer struct {
			Pretokenizers []struct {
				Type string `json:"type"`
			} `json:"pretokenizers"`
		} `json:"pre_tokenizer"`
		Model struct {
			Type  string    `json:"type"`
			UnkID int       `json:"unk_id"`
			Vocab vocabSpan `json:"vocab"`
		} `json:"model"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	if f.Model.Type != "Unigram" {
		return nil, fmt.Errorf("a %s model", f.Model.Type)
	}
	t := &tokenizer{scores: make([]float64, 0, size), unk: f.Model.UnkID}
	// the pieces' text is made in one string of its size, held for the
	// life of the tokenizer: a JSON string's text is no longer than it
	room := 0
	if err := f.Model.Vocab.each(false, func(piece []byte, _ bool, _ float64) error {
		room += len(piece)
		return nil
	}); err != nil {
		return nil, err
	}
	var text strings.Builder
	text.Grow(room)
	starts := make([]uint32, 1, size+1)
	least := 0.0
	err = f.Model.Vocab.each(true, func(piece []byte, quoted bool, score float64) error {
		if quoted {
			var p string
			if err := json.Unmarshal(piece, &p); err != nil {
				return err
			}
			text.WriteString(p)
		} else {
			text.Write(piece)
		}
		starts = append(starts, uint32(text.Len()))
		n := len(starts) - 1
		t.maxLen = max(t.maxLen, int(starts[n]-starts[n-1]))
		t.scores = append(t.scores, score)
		least = min(least, score)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(t.scores) != size {
		return nil, fmt.Errorf("a %s model of %d pieces", f.Model.Type, len(t.scores))
	}
	b = nil // f.Model.Vocab was the file's; what is needed of it is copied
	f.Model.Vocab = nil
	t.pieces = newPieceIndex(text.String(), starts)
	t.unkCost = least - 10
	for _, a := range f.AddedTokens {
		if a.Special {
			t.special = append(t.special, special{a.Content, a.ID, a.Lstrip})
		}
	}
	cm := f.Normalizer.Charmap
	if f.Normalizer.Type == "Sequence" && len(f.Normalizer.Normalizers) == 1 {
		cm = f.Normalizer.Normalizers[0].Charmap
	}
	pre := f.PreTokenizer.Pretokenizers
	t.dropSpace = len(pre) > 0 && pre[0].Type == "WhitespaceSplit"
	raw, err := base64.StdEncoding.DecodeString(cm)
	if err != nil || len(raw) < 4 {
		return nil, errors.New("no precompiled charsmap")
	}
	n := int(binary.LittleEndian.Uint32(raw))
	if n%4 != 0 || 4+n > len(raw) {
		return nil, errors.New("bad precompiled charsmap")
	}
	t.trie = make([]uint32, n/4)
	for i := range t.trie {
		t.trie[i] = binary.LittleEndian.Uint32(raw[4+4*i:])
	}
	t.norm = raw[4+n:]
	return t, nil
}

// vocabSpan is a tokenizer.json's model.vocab, [["piece", score], ...],
// as the file's own bytes: decoded as [][2]json.RawMessage it was each
// piece's pair copied, in a list grown 250,002 entries long, 136 MB
// allocated to load the embedder's 16 MB file.
type vocabSpan []byte

// UnmarshalJSON keeps the list's bytes, which are the file's: no copy.
func (v *vocabSpan) UnmarshalJSON(b []byte) error {
	*v = b
	return nil
}

// each gives every entry's piece and score in order: the piece's text
// as it is in the file, or, when quoted says so, the JSON string (quotes
// and escapes) for the caller to decode. Without scores, each score is
// skipped, not read, and given as 0.
func (v vocabSpan) each(scores bool, f func(piece []byte, quoted bool, score float64) error) error {
	b := []byte(v)
	i := 0
	ws := func() {
		for i < len(b) && (b[i] == ' ' || b[i] == '\n' || b[i] == '\r' || b[i] == '\t') {
			i++
		}
	}
	bad := func() error { return fmt.Errorf("model.vocab: unexpected byte at %d", i) }
	expect := func(c byte) bool {
		ws()
		if i < len(b) && b[i] == c {
			i++
			return true
		}
		return false
	}
	if !expect('[') {
		return bad()
	}
	if expect(']') {
		return nil
	}
	for {
		if !expect('[') || !expect('"') {
			return bad()
		}
		start, escaped := i, false
		for i < len(b) && b[i] != '"' {
			if b[i] == '\\' {
				escaped = true
				i++
			}
			i++
		}
		if i >= len(b) {
			return bad()
		}
		piece := b[start:i]
		i++
		quoted := escaped || !utf8.Valid(piece)
		if quoted {
			piece = b[start-1 : i]
		}
		if !expect(',') {
			return bad()
		}
		ws()
		end := i
		for end < len(b) && strings.IndexByte("+-.0123456789eE", b[end]) >= 0 {
			end++
		}
		score := 0.0
		if scores {
			var err error
			// read in place: a string of each would be 250,002 more
			// allocations; the error is made into text of its own
			if end == i {
				return bad()
			}
			if score, err = strconv.ParseFloat(unsafe.String(&b[i], end-i), 64); err != nil {
				return fmt.Errorf("model.vocab: a score: %v", err)
			}
		}
		i = end
		if !expect(']') {
			return bad()
		}
		if err := f(piece, quoted, score); err != nil {
			return err
		}
		if expect(']') {
			return nil
		}
		if !expect(',') {
			return bad()
		}
	}
}

// encode is text's tokens, without <s> and </s>.
func (t *tokenizer) encode(text string) []token {
	var out []token
	at := 0
	for at < len(text) {
		s, e, id := t.nextSpecial(text, at)
		if s < 0 {
			s, e = len(text), len(text)
		}
		out = t.encodePlain(out, text[at:s], at)
		if id >= 0 {
			out = append(out, token{id, s, e})
		}
		at = e
	}
	return out
}

// nextSpecial is the first special token in text from at on (the longest
// there), with the whitespace before it for one that strips it.
func (t *tokenizer) nextSpecial(text string, at int) (int, int, int) {
	best, end, id := -1, -1, -1
	for _, sp := range t.special {
		i := strings.Index(text[at:], sp.text)
		if i < 0 {
			continue
		}
		s, e := at+i, at+i+len(sp.text)
		if sp.lstrip {
			for s > at {
				r, n := utf8.DecodeLastRuneInString(text[at:s])
				if !unicode.IsSpace(r) {
					break
				}
				s -= n
			}
		}
		if best < 0 || s < best || s == best && e > end {
			best, end, id = s, e, sp.id
		}
	}
	return best, end, id
}

// nchar is a character of the normalized text, and the bytes of the
// text it came from.
type nchar struct {
	r    rune
	s, e int
}

func (t *tokenizer) encodePlain(out []token, text string, base int) []token {
	if text == "" {
		return out
	}
	norm := t.normalize(text, base)
	for _, piece := range pretokenize(norm, t.dropSpace) {
		// Metaspace: spaces become ▁, the piece starts with one, and each
		// ▁ starts a word of its own
		for i := range piece {
			if piece[i].r == ' ' {
				piece[i].r = '▁'
			}
		}
		if piece[0].r != '▁' {
			piece = append([]nchar{{'▁', piece[0].s, piece[0].e}}, piece...)
		}
		w := 0
		for i := 1; i <= len(piece); i++ {
			if i == len(piece) || piece[i].r == '▁' {
				out = t.unigram(out, piece[w:i])
				w = i
			}
		}
	}
	return out
}

// pretokenize splits at whitespace: a run of it is dropped, unless it
// follows a digit and not drop, when each of its characters is a piece
// of its own.
func pretokenize(cs []nchar, drop bool) [][]nchar {
	var out [][]nchar
	w := -1
	flush := func(i int) {
		if w >= 0 {
			out = append(out, cs[w:i])
			w = -1
		}
	}
	for i := 0; i < len(cs); {
		if !unicode.IsSpace(cs[i].r) {
			if w < 0 {
				w = i
			}
			i++
			continue
		}
		flush(i)
		j := i
		for j < len(cs) && unicode.IsSpace(cs[j].r) {
			j++
		}
		if !drop && i > 0 && cs[i-1].r >= '0' && cs[i-1].r <= '9' {
			for k := i; k < j; k++ {
				out = append(out, cs[k:k+1:k+1])
			}
		}
		i = j
	}
	flush(len(cs))
	return out
}

// normalize is SentencePiece's precompiled normalization of text, as the
// tokenizers library does it: each grapheme of under 6 bytes looked up
// whole, and else each of its characters.
func (t *tokenizer) normalize(text string, base int) []nchar {
	out := make([]nchar, 0, len(text))
	add := func(part string, at int, to string) {
		// the first characters of to are the first of part's, in turn;
		// any more are put after the last. Step by the decoded width: a
		// malformed byte comes out as RuneError but takes up one byte,
		// not utf8.RuneLen(RuneError)'s three.
		var orig [][2]int
		for i := 0; i < len(part); {
			_, size := utf8.DecodeRuneInString(part[i:])
			orig = append(orig, [2]int{base + at + i, base + at + i + size})
			i += size
		}
		k := 0
		for _, r := range to {
			o := orig[min(k, len(orig)-1)]
			out = append(out, nchar{r, o[0], o[1]})
			k++
		}
	}
	g := graphemes.FromString(text)
	for g.Next() {
		gr, at := g.Value(), g.Start()
		if len(gr) < 6 {
			if to, ok := t.transform(gr); ok {
				add(gr, at, to)
				continue
			}
		}
		for i := 0; i < len(gr); {
			r, size := utf8.DecodeRuneInString(gr[i:])
			part := gr[i : i+size]
			if to, ok := t.transform(part); ok {
				add(part, at+i, to)
			} else {
				out = append(out, nchar{r, base + at + i, base + at + i + len(part)})
			}
			i += size
		}
	}
	return out
}

// transform is what the charsmap maps the shortest key at the start of s
// to.
func (t *tokenizer) transform(s string) (string, bool) {
	unit := func(i uint32) (uint32, bool) {
		if int(i) >= len(t.trie) {
			return 0, false
		}
		return t.trie[i], true
	}
	offset := func(u uint32) uint32 { return (u >> 10) << ((u & (1 << 9)) >> 6) }
	pos := uint32(0)
	u, ok := unit(pos)
	if !ok {
		return "", false
	}
	pos ^= offset(u)
	for i := 0; i < len(s); i++ {
		c := uint32(s[i])
		if c == 0 {
			break
		}
		pos ^= c
		u, ok = unit(pos)
		if !ok || u&((1<<31)|0xFF) != c {
			return "", false
		}
		pos ^= offset(u)
		if (u>>8)&1 == 1 {
			v, ok := unit(pos)
			if !ok {
				return "", false
			}
			at := int(v & ((1 << 31) - 1))
			if at > len(t.norm) {
				return "", false
			}
			end := at
			for end < len(t.norm) && t.norm[end] != 0 {
				end++
			}
			return string(t.norm[at:end]), true
		}
	}
	return "", false
}

// unigram is the Viterbi best split of word into pieces, as the
// tokenizers library finds it (on a tie the split found first), with a
// run of characters no piece has as one <unk>.
func (t *tokenizer) unigram(out []token, word []nchar) []token {
	n := len(word)
	if n == 0 {
		return out
	}
	var atStack [64]int
	at := atStack[:0]
	if n+1 > len(atStack) {
		at = make([]int, 0, n+1)
	}
	var bufStack [128]byte
	buf := bufStack[:0]
	for _, c := range word {
		at = append(at, len(buf))
		buf = utf8.AppendRune(buf, c.r)
	}
	at = append(at, len(buf))
	type node struct {
		score float64
		from  int
		id    int
		set   bool
	}
	var bestStack [64]node
	var best []node
	if n+1 <= len(bestStack) {
		best = bestStack[:n+1]
	} else {
		best = make([]node, n+1)
	}
	best[0].set = true
	for ci := 0; ci < n; ci++ {
		if !best[ci].set {
			continue
		}
		from := at[ci]
		base := best[ci].score
		single := false
		for cj := ci + 1; cj <= n && at[cj]-from <= t.maxLen; cj++ {
			id, ok := t.pieces.find(buf[from:at[cj]])
			if !ok {
				continue
			}
			c := base + t.scores[id]
			if nd := &best[cj]; !nd.set || c > nd.score {
				*nd = node{c, ci, id, true}
			}
			if cj == ci+1 {
				single = true
			}
		}
		if !single {
			c := base + t.unkCost
			if nd := &best[ci+1]; !nd.set || c > nd.score {
				*nd = node{c, ci, t.unk, true}
			}
		}
	}
	var revStack [64]token
	rev := revStack[:0]
	for cj := n; cj > 0; {
		nd := best[cj]
		rev = append(rev, token{nd.id, word[nd.from].s, word[cj-1].e})
		cj = nd.from
	}
	for i := len(rev) - 1; i >= 0; i-- {
		tk := rev[i]
		if tk.id == t.unk && len(out) > 0 && out[len(out)-1].id == t.unk && i < len(rev)-1 {
			out[len(out)-1].end = tk.end
			continue
		}
		out = append(out, tk)
	}
	return out
}

// pieceIndex is a tokenizer's pieces, each to its id: every piece's bytes
// back to back in one string, where each starts, and an open-addressed
// table of ids by a hash of the bytes. A piece that is there twice is the
// first id, as the map it replaces kept. A map[string]int of the
// embedder's 250,002 pieces held a string of its own for each and the
// map's slots: the loaded tokenizer held 18.7 MB, and holds 7.7 MB with
// this (BenchmarkTokenizerReal).
type pieceIndex struct {
	text   string
	starts []uint32 // piece i is text[starts[i]:starts[i+1]]
	slots  []uint32 // an id + 1; 0 is an empty slot
	seed   maphash.Seed
}

func newPieceIndex(text string, starts []uint32) pieceIndex {
	n := len(starts) - 1
	x := pieceIndex{text: text, starts: starts, seed: maphash.MakeSeed()}
	// at most three quarters full, so a miss ends after a few slots
	x.slots = make([]uint32, 1<<bits.Len(uint(max(n+n/3, 1))))
	mask := uint64(len(x.slots) - 1)
	for id := range n {
		p := text[starts[id]:starts[id+1]]
		for i := maphash.String(x.seed, p) & mask; ; i = (i + 1) & mask {
			if x.slots[i] == 0 {
				x.slots[i] = uint32(id + 1)
				break
			}
			if x.piece(int(x.slots[i]-1)) == p {
				break // the first id stays
			}
		}
	}
	return x
}

func (x *pieceIndex) piece(id int) string { return x.text[x.starts[id]:x.starts[id+1]] }

// find is the id of the piece whose bytes are b.
func (x *pieceIndex) find(b []byte) (int, bool) {
	if len(x.slots) == 0 {
		return 0, false
	}
	mask := uint64(len(x.slots) - 1)
	for i := maphash.Bytes(x.seed, b) & mask; ; i = (i + 1) & mask {
		s := x.slots[i]
		if s == 0 {
			return 0, false
		}
		if x.piece(int(s-1)) == string(b) {
			return int(s - 1), true
		}
	}
}
