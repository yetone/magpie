package guard

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/yetone/magpie/internal/testenv"
)

// The tokenizer as it was, a list for each step: the whole text normalized
// (refNormalize), split at whitespace (refPretokenize), and each word's
// best split (refUnigram), looking up each length of it up to the longest
// piece's. encoding, which reads a character at a time, must give the same
// tokens over the same bytes.

func (t *tokenizer) refEncode(text string) []token {
	var out []token
	at := 0
	for at < len(text) {
		s, e, id := t.nextSpecial(text, at)
		if s < 0 {
			s, e = len(text), len(text)
		}
		out = t.refPlain(out, text[at:s], at)
		if id >= 0 {
			out = append(out, token{id, s, e})
		}
		at = e
	}
	return out
}

func (t *tokenizer) refPlain(out []token, text string, base int) []token {
	if text == "" {
		return out
	}
	norm := t.refNormalize(text, base)
	for _, piece := range refPretokenize(norm, t.dropSpace) {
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
				out = t.refUnigram(out, piece[w:i])
				w = i
			}
		}
	}
	return out
}

func refPretokenize(cs []nchar, drop bool) [][]nchar {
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

func (t *tokenizer) refNormalize(text string, base int) []nchar {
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

func (t *tokenizer) refUnigram(out []token, word []nchar) []token {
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

// mixed are the parts sameTexts are made of: what is a grapheme of one
// character and what isn't, what the charsmap maps and what it doesn't,
// whitespace of each kind, malformed bytes.
var mixed = strings.Split("a|b|Z|the |password: |4|13|1234567890| |  |\t|\n|\r\n|\r|\n\r|\x00|\x01|\x7f|.|,|://|@|=|_|-|"+
	"é|e\u0301|ñ|n\u0303\u0302|Ａ|１|ﬁ|½|①|㎏|™|…|—|“|”|‘|·|\u00a0|\u00ad|\u200b|\u200d|\u2009|\u3000|\ufeff|\u2028|"+
	"中|文|北京市|，|。|：|〜|\u302a|か|が|か\u3099|ｶ|ｶ\uff9e|ﾊ\uff9f|한|글|\u1112\u1161\u11ab|"+
	"😀|👨\u200d👩\u200d👧|👍🏽|🇨🇳|🇨|❤️|☎|©|‼|〰|㊙|│|██|├──|"+
	"ก็|नमस्ते|\u0600١|אב|Ж|й|и\u0306|ω|ϓ|ϔ|ẛ̣|\u0345|\u0483|▁|▁▁|<unk>|<mask>|<s>|</s>| <mask>|\xff|\xc3|\xe4\xb8|\xf0\x9f|\xed\xa0\x80|\ufffd|"+
	"01234567890123456789012345678901234567890123456789012345678901234567890123456789", "|")

// whole ends a cut character: the old tokenizer left one at the end, or
// before a special token, unread (TestCutCharacterAtEnd).
func whole(b *strings.Builder) {
	for cutAtEnd(b.String()) {
		b.WriteByte('.')
	}
}

func mixedText(r *rand.Rand, parts int) string {
	var b strings.Builder
	for range parts {
		if r.Intn(12) == 0 {
			b.WriteRune(rune(r.Intn(0x30000)))
			continue
		}
		p := mixed[r.Intn(len(mixed))]
		if strings.Contains(p, "<") {
			whole(&b)
		}
		b.WriteString(p)
	}
	whole(&b)
	return b.String()
}

// cutAtEnd is whether text ends inside what its last lead byte begins.
func cutAtEnd(text string) bool {
	for i := 1; i <= min(3, len(text)); i++ {
		c := text[len(text)-i]
		if c >= 0xC0 && i < 2 || c >= 0xE0 && i < 3 || c >= 0xF0 && i < 4 {
			return true
		}
	}
	return false
}

// A text cut inside a character is read to its end: graphemes, which the
// tokenizer asked for each character's, stops before one.
func TestCutCharacterAtEnd(t *testing.T) {
	tk := madeTokenizer()
	for _, tail := range []string{"\xf0", "\xf0\x9f", "\xf0\x9f\x98", "\xe4\xb8", "\xc3", "\xf0\x7f"} {
		text := "a\n" + tail
		got := tk.encode(text)
		if len(got) == 0 || got[len(got)-1].end != len(text) {
			t.Errorf("%q is read as %v", text, got)
		}
	}
}

// TestEncodingSame reads mixed texts by the tokenizer as it was and as it
// is: by the one MAGPIE_TOKENIZER names, if any (its charsmap maps thousands
// of characters), and by one made here; more of them with
// MAGPIE_SAME_TEXTS.
func TestEncodingSame(t *testing.T) {
	texts := 4000
	if n, err := strconv.Atoi(os.Getenv("MAGPIE_SAME_TEXTS")); err == nil {
		texts = n
	}
	tks := map[string]*tokenizer{"made here": madeTokenizer()}
	if os.Getenv("MAGPIE_TOKENIZER") != "" {
		tk, err := loadTokenizer(realTokenizer(t))
		if err != nil {
			t.Fatal(err)
		}
		tks["real"] = tk
	}
	for name, tk := range tks {
		for _, drop := range []bool{false, true} {
			tk := *tk
			tk.dropSpace = drop
			r := rand.New(rand.NewSource(1))
			var enc encoding
			for i := range texts {
				text := mixedText(r, 1+r.Intn(40))
				want := tk.refEncode(text)
				got := enc.read(&tk, text) // one encoding for all: nothing of a text stays for the next
				if len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
					t.Fatalf("%s, dropSpace %v, text %d %q:\n got %v\nwant %v", name, drop, i, text, got, want)
				}
				if i%8 == 0 {
					enc.rest()
				}
			}
		}
	}
}

// madeCharsmap is what madeTokenizer maps. The shortest key a text starts
// with is the one that counts.
var madeCharsmap = map[string]string{
	"\t": " ", "\n": " ", "\x01": "", "=": "eq", "\u00ad": "", "Ａ": "A", "１": "1", "ﬁ": "fi", "½": "1/2", "…": "...",
	"e\u0301": "é", "か\u3099": "が", "\u3000": " ", "㎏": "kg", "\u200b": " ", "n": "m", "e\u0301x": "?", "™": "TM",
}

func TestMadeCharsmap(t *testing.T) {
	tk := madeTokenizer()
	for from, to := range madeCharsmap {
		if got, ok := tk.transform(from); from != "e\u0301x" && (!ok || got != to) {
			t.Errorf("%q is mapped to %q (%v), want %q", from, got, ok, to)
		}
	}
}

// madeTokenizer has the pieces a few texts are of, a charsmap of a few
// characters, and special tokens.
func madeTokenizer() *tokenizer {
	pieces := map[string]int{"<unk>": 0}
	scores := []float64{0}
	r := rand.New(rand.NewSource(7))
	add := func(p string) {
		if _, ok := pieces[p]; !ok && p != "" && utf8.ValidString(p) {
			pieces[p] = len(scores)
			scores = append(scores, -1-9*r.Float64())
		}
	}
	maxLen := 0
	for _, p := range mixed {
		if p == "ω" || p == "☎" {
			continue // <unk>
		}
		p = strings.ReplaceAll(p, " ", "▁")
		add(p)
		add("▁" + p)
		for _, c := range p {
			if c != '글' {
				add(string(c))
			}
		}
	}
	for p := range pieces {
		maxLen = max(maxLen, len(p))
	}
	tk := &tokenizer{pieces: piecesOf(pieces), scores: scores, maxLen: maxLen, unk: 0, unkCost: -30}
	tk.trie, tk.norm = charsmapOf(madeCharsmap)
	tk.mapASCII()
	tk.special = []special{{text: "<s>", id: 0}, {text: "</s>", id: 2}, {text: "<mask>", id: 3, lstrip: true}}
	return tk
}

// charsmapOf is the double array of a charsmap, as transform reads it, and
// its strings: a node's block is at its own place xor its offset, its
// value the block's first cell, its children at their bytes in it.
func charsmapOf(m map[string]string) ([]uint32, string) {
	type trie struct {
		kids map[byte]*trie
		to   int // where its string is, -1 with none
	}
	root := &trie{kids: map[byte]*trie{}, to: -1}
	norm := ""
	var froms []string
	for from := range m {
		froms = append(froms, from)
	}
	slices.Sort(froms)
	for _, from := range froms {
		n := root
		for _, c := range []byte(from) {
			if n.kids[c] == nil {
				n.kids[c] = &trie{kids: map[byte]*trie{}, to: -1}
			}
			n = n.kids[c]
		}
		n.to = len(norm)
		norm += m[from] + "\x00"
	}
	units := make([]uint32, 1<<16)
	offset := 256
	var put func(n *trie, at int, label uint32)
	put = func(n *trie, at int, label uint32) {
		offset += 256 // a block a node: no two share an offset, nor a cell
		mine := offset
		units[at] = label | uint32(at^mine)<<10
		if n.to >= 0 {
			units[at] |= 1 << 8
			units[mine] = 1<<31 | uint32(n.to)
		}
		for c, k := range n.kids {
			put(k, mine^int(c), uint32(c))
		}
	}
	put(root, 0, 0)
	return units, norm
}

// joinsNone's characters are a grapheme each beside any that is, by the
// library, which is what lets byItself answer for it.
func TestJoinsNoneJoinsNone(t *testing.T) {
	two := func(a, b string) {
		g := graphemes.FromString(a + b)
		if !g.Next() || g.Value() != a || !g.Next() || g.Value() != b || g.Next() {
			t.Errorf("%q and %q aren't a grapheme each", a, b)
		}
	}
	n := 0
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		if !joinsNone(r) {
			continue
		}
		n++
		c := string(r)
		for _, o := range []string{"x", " ", "\n", "\r", "\x00", "\x7f", "é", "中", "，", "カ", "│", "Ａ", "—", "Ж"} {
			two(c, o)
			two(o, c)
		}
		if t.Failed() {
			return
		}
	}
	if n < 28000 {
		t.Errorf("joinsNone has %d characters", n)
	}
	for a := range rune(utf8.RuneSelf) {
		for b := range rune(utf8.RuneSelf) {
			text := string(a) + string(b)
			g := graphemes.FromString(text)
			g.Next()
			if alone := g.Value() == string(a); (&encoding{}).byItself(text, 1, a) != alone {
				t.Errorf("byItself(%q) is %v", text, !alone)
			}
		}
	}
}

// A text the encoding has room for costs no garbage.
func TestEncodingNoGarbage(t *testing.T) {
	if raceOn {
		t.Skip("under -race the allocations are the detector's too")
	}
	tk := madeTokenizer()
	var b strings.Builder
	for i := 0; b.Len() < 4<<10; i++ {
		fmt.Fprintf(&b, "the password: 北京市，│ 4 %d é ", i)
	}
	text := b.String()
	var enc encoding
	enc.read(tk, text)
	enc.rest()
	if a := testenv.AllocsPerRun(20, func() { enc.read(tk, text); enc.rest() }); a != 0 {
		t.Errorf("%v allocations a text", a)
	}
	enc.read(tk, strings.Repeat("the ", 2*encodingRoom))
	enc.rest()
	if n := cap(enc.out) + cap(enc.word) + cap(enc.best); n != 0 {
		t.Errorf("room for %d is kept of a long text", n)
	}
}

// What is kept for the next text holds nothing of the last one, an agent's
// whole history among them.
func TestEncodingLetsTheTextGo(t *testing.T) {
	tk := madeTokenizer()
	var w encoding
	gone := make(chan struct{})
	func() {
		b := bytes.Repeat([]byte("é\u0301 "), 1<<10)
		runtime.AddCleanup(&b[0], func(c chan struct{}) { close(c) }, gone)
		w.read(tk, unsafe.String(&b[0], len(b)))
	}()
	for range 100 {
		runtime.GC()
		select {
		case <-gone:
			runtime.KeepAlive(&w)
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	runtime.KeepAlive(&w)
	t.Error("the text read is still held")
}
