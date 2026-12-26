package guard

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"slices"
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
	norm    string   // and the strings it points at
	// ascii is what each ASCII character by itself becomes; 0 is one the
	// charsmap is asked about
	ascii [utf8.RuneSelf]rune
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
	t.norm = string(raw[4+n:])
	t.mapASCII()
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
	var w encoding
	return w.read(t, text)
}

// encoding is what a text is encoded in. A text is read a character at a
// time, and only the word being read is kept of it: its characters, in
// lists made once for all of them. Kept between texts (findings), it
// costs one no garbage. The normalized text, its pieces and their words
// were lists of their own before, ~200 bytes for each byte of the text.
type encoding struct {
	t    *tokenizer
	out  []token
	word []nchar // the word being read, up to its last character so far
	last rune    // the character before, 0 at the text's start
	kept bool    // the whitespace being read comes after a digit: see put
	// what split works in: the word's text, where each character starts
	// in it, the best way to each, and the pieces of the best, last first
	buf  []byte
	at   []int
	best []node
	rev  []token
	g    *graphemes.Iterator[string]
}

// node is the best way to a place in a word: the piece that ends there,
// from another place.
type node struct {
	score float64
	from  int
	id    int
	set   bool
}

// read is text's tokens by t, good until the next read.
func (w *encoding) read(t *tokenizer, text string) []token {
	w.t, w.out = t, w.out[:0]
	at := 0
	for at < len(text) {
		s, e, id := t.nextSpecial(text, at)
		if s < 0 {
			s, e = len(text), len(text)
		}
		w.plain(text[at:s], at)
		if id >= 0 {
			w.out = append(w.out, token{id, s, e})
		}
		at = e
	}
	w.t = nil
	return w.out
}

// encodingRoom is the longest word, and the most tokens, w keeps room for
// between texts: guardChunk's 4 KB are never more. An embedder is given
// texts of any length.
const encodingRoom = 8 << 10

// rest is w with no more room than encodingRoom's.
func (w *encoding) rest() {
	if cap(w.word) > encodingRoom || cap(w.out) > encodingRoom {
		*w = encoding{}
	}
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

// plain reads text, which has no special token in it and starts at base in
// the whole one: the charsmap's normalizer first, a grapheme of under 6
// bytes at a time and else a character at a time, as the tokenizers
// library applies it, and put gets each character of what comes out.
func (w *encoding) plain(text string, base int) {
	w.last, w.kept = 0, false
	for i := 0; i < len(text); {
		c := text[i]
		r, n := rune(c), 1
		if c >= utf8.RuneSelf {
			r, n = utf8.DecodeRuneInString(text[i:])
		}
		if w.byItself(text, i+n, r) {
			if c < utf8.RuneSelf && w.t.ascii[c] != 0 {
				w.put(w.t.ascii[c], base+i, base+i+1)
			} else {
				w.char(text[i:i+n], base+i)
			}
			i += n
			continue
		}
		if w.g == nil {
			w.g = graphemes.FromString("")
		}
		w.g.SetText(text[i:])
		w.g.Next()
		gr := w.g.Value()
		if len(gr) < 6 {
			if to, ok := w.t.transform(gr); ok {
				w.mapped(gr, base+i, to)
				i += len(gr)
				continue
			}
		}
		for j := 0; j < len(gr); {
			_, n := utf8.DecodeRuneInString(gr[j:])
			w.char(gr[j:j+n], base+i+j)
			j += n
		}
		i += len(gr)
	}
	if w.g != nil {
		w.g.SetText("") // it holds on to no text between reads
	}
	w.split()
}

// byItself is whether r, which text[next:] follows, is a grapheme of its
// own by what the two characters are alone; false is one for graphemes to
// tell. It answers for nearly all of what is read here (ASCII, Chinese and
// Japanese, box drawing), which then doesn't look up each character's
// class.
func (w *encoding) byItself(text string, next int, r rune) bool {
	switch {
	case r < utf8.RuneSelf:
		if r == '\r' {
			return next == len(text) || text[next] < utf8.RuneSelf && text[next] != '\n'
		}
		if r < ' ' {
			return true // a control character joins nothing
		}
	case !joinsNone(r):
		return false
	}
	if next == len(text) || text[next] < utf8.RuneSelf {
		return true
	}
	f, _ := utf8.DecodeRuneInString(text[next:])
	return joinsNone(f)
}

// joinsNone is whether r is of the blocks, or the parts of them, with no
// character in them that joins the one before it or the one after it in a
// grapheme (UAX #29's Any). Not every such character is here.
func joinsNone(r rune) bool {
	switch {
	case r < 0xC0:
		return false
	case r <= 0x24F: // Latin
		return true
	case r < 0x2010:
		return r >= 0x391 && r <= 0x482 // Greek, Cyrillic
	case r <= 0x2027: // dashes, quotation marks, the ellipsis
		return true
	case r < 0x3001:
		return r >= 0x2500 && r <= 0x259F // box drawing, blocks
	case r <= 0x3029: // CJK punctuation
		return true
	case r < 0x3400:
		return r >= 0x3041 && r <= 0x3096 || r >= 0x309B && r <= 0x30FF // kana
	case r <= 0x9FFF: // ideographs
		return true
	}
	return r >= 0xFF01 && r <= 0xFF9D // full-width and half-width forms
}

// char puts what the charsmap makes of c, one character (or one malformed
// byte) of the text, at at in it.
func (w *encoding) char(c string, at int) {
	to, ok := w.t.transform(c)
	if !ok {
		r, _ := utf8.DecodeRuneInString(c)
		w.put(r, at, at+len(c))
		return
	}
	for _, r := range to {
		w.put(r, at, at+len(c))
	}
}

// mapped puts to, which the charsmap makes of the grapheme gr at at: each
// of its characters is for the one of gr in its place, and those past
// gr's are for its last.
func (w *encoding) mapped(gr string, at int, to string) {
	s, e, next := 0, 0, 0
	for _, r := range to {
		if next < len(gr) {
			_, n := utf8.DecodeRuneInString(gr[next:])
			s, e = next, next+n
			next = e
		}
		w.put(r, at+s, at+e)
	}
}

// put reads r, the next character of the normalized text, which is for the
// bytes [s, e) of the text. It is the pre-tokenizer: whitespace ends a
// word and is dropped, but for whitespace after a digit (unless dropSpace),
// each character of which is a word; a word starts with ▁, and each ▁
// starts one.
func (w *encoding) put(r rune, s, e int) {
	last := w.last
	w.last = r
	if unicode.IsSpace(r) {
		w.split()
		if !unicode.IsSpace(last) {
			w.kept = !w.t.dropSpace && last >= '0' && last <= '9'
		}
		if w.kept {
			w.word = append(w.word, nchar{'▁', s, e})
			if r != ' ' {
				w.word = append(w.word, nchar{r, s, e})
			}
			w.split()
		}
		return
	}
	if r == '▁' {
		w.split()
	} else if len(w.word) == 0 {
		w.word = append(w.word, nchar{'▁', s, e})
	}
	w.word = append(w.word, nchar{r, s, e})
}

// mapASCII fills t.ascii.
func (t *tokenizer) mapASCII() {
	for c := range t.ascii {
		r := rune(c)
		if to, ok := t.transform(string(r)); ok {
			var n int
			if r, n = utf8.DecodeRuneInString(to); n == 0 || n < len(to) || r == utf8.RuneError {
				r = 0
			}
		}
		t.ascii[c] = r
	}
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
			return t.norm[at:end], true
		}
	}
	return "", false
}

// split adds the tokens of w.word to w.out, and leaves no word: the Viterbi
// best split of it into pieces, as the tokenizers library finds it (on a
// tie the split found first), with a run of characters no piece has as one
// <unk>.
func (w *encoding) split() {
	word, t := w.word, w.t
	n := len(word)
	if n == 0 {
		return
	}
	at, buf := w.at[:0], w.buf[:0]
	for _, c := range word {
		at = append(at, len(buf))
		buf = utf8.AppendRune(buf, c.r)
	}
	at = append(at, len(buf))
	best := slices.Grow(w.best[:0], n+1)[:n+1]
	clear(best)
	best[0].set = true
	for ci := 0; ci < n; ci++ {
		if !best[ci].set {
			continue
		}
		from := at[ci]
		base := best[ci].score
		single := false
		h := uint64(pieceHash)
		for cj := ci + 1; cj <= n && at[cj]-from <= t.maxLen; cj++ {
			for _, b := range buf[at[cj-1]:at[cj]] {
				h = (h ^ uint64(b)) * pieceHashBy
			}
			m := pieceMix(h)
			if !t.pieces.begins(m) {
				break // no piece starts so, and none is longer
			}
			id, ok := t.pieces.at(m, buf[from:at[cj]])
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
	rev, out := w.rev[:0], w.out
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
	w.word, w.at, w.buf, w.best, w.rev, w.out = word[:0], at, buf, best, rev, out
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
	// heads has a bit for each hash a piece's text has up to the end of
	// any of its characters, 4 bits a slot: a text whose bit isn't set
	// starts no piece, however it goes on. One in a few that start none
	// has the bit of another.
	heads []uint64
	shift uint // of a hash to its bit
}

// A piece's hash is made a byte at a time (FNV-1a, h = (h ^ b) *
// pieceHashBy from pieceHash on), so a text's one character more costs
// that character's bytes; pieceMix is what the tables are looked up by.
const (
	pieceHash   = 14695981039346656037
	pieceHashBy = 1099511628211
)

func pieceMix(h uint64) uint64 {
	h *= 0x9E3779B97F4A7C15
	return h ^ h>>32
}

// begins is whether a piece may start with the text of m.
func (x *pieceIndex) begins(m uint64) bool {
	if len(x.heads) == 0 {
		return false
	}
	i := m >> x.shift
	return x.heads[i>>6]>>(i&63)&1 == 1
}

func newPieceIndex(text string, starts []uint32) pieceIndex {
	n := len(starts) - 1
	x := pieceIndex{text: text, starts: starts}
	// at most three quarters full, so a miss ends after a few slots
	x.slots = make([]uint32, 1<<bits.Len(uint(max(n+n/3, 1))))
	x.heads = make([]uint64, max(len(x.slots)/16, 1))
	x.shift = uint(64 - bits.TrailingZeros(uint(len(x.heads)*64)))
	mark := func(m uint64) {
		i := m >> x.shift
		x.heads[i>>6] |= 1 << (i & 63)
	}
	mask := uint64(len(x.slots) - 1)
	for id := range n {
		p := text[starts[id]:starts[id+1]]
		h := uint64(pieceHash)
		for i := range len(p) {
			if i > 0 && utf8.RuneStart(p[i]) {
				mark(pieceMix(h))
			}
			h = (h ^ uint64(p[i])) * pieceHashBy
		}
		m := pieceMix(h)
		mark(m)
		for i := m & mask; ; i = (i + 1) & mask {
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
	h := uint64(pieceHash)
	for _, c := range b {
		h = (h ^ uint64(c)) * pieceHashBy
	}
	return x.at(pieceMix(h), b)
}

// at is find for the b of m.
func (x *pieceIndex) at(m uint64, b []byte) (int, bool) {
	if len(x.slots) == 0 {
		return 0, false
	}
	mask := uint64(len(x.slots) - 1)
	for i := m & mask; ; i = (i + 1) & mask {
		s := x.slots[i]
		if s == 0 {
			return 0, false
		}
		if x.piece(int(s-1)) == string(b) {
			return int(s - 1), true
		}
	}
}
