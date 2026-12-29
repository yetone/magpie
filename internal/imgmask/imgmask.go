// Package imgmask covers what masking finds in the text of an image a
// request carries: the image's words are read on this computer (PP-OCR
// once it is downloaded, ppocr.go, else each system's own reader), the
// values Settings → Privacy & Security masks are found in them by the same rules as
// in text (redact.Drawn), and each one is painted over with a solid box
// as tight as the reader tells where its characters are (not the rest of
// a word or a line it shares), with the placeholder it would go as in
// text drawn in it, the image's size and format kept. The placeholder is
// kept for the replies as a text one is, so a vendor's model that names
// it in its answer gets the value put back for the user (rigentei on X).
// Nothing about an image leaves the computer to be read, and the user's
// own model never sees one for it.
//
// An image whose words can't be read (no reader on this system, one that
// failed, a format it can't open) is told as unread, never as masked:
// the caller sends it as written and says so, or holds the request back
// (Settings' strict choice).
package imgmask

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/webp"

	"github.com/yetone/magpie/internal/pixroom"
	"github.com/yetone/magpie/internal/redact"
)

// Word is a word a reader read, with its box in the image's pixels.
type Word struct {
	Text string
	Box  image.Rectangle
	// Space says a space was before it on its line
	Space bool
	// Edges are where its characters (Text's runes) begin and end across
	// Box, left to right: len(Text's runes)+1 x positions, from Box's left
	// edge to its right; nil from a reader that tells only a word's box
	// (Vision, Windows OCR, Tesseract), whose characters' places are then
	// guessed (guessEdges). A turned word's are along the way it runs: y
	// positions down or up, or x positions right to left
	Edges []int
	// Turn is the way its characters run
	Turn Turn
}

// Line is a line of words, in reading order.
type Line []Word

// Engine reads the words in an image.
type Engine interface {
	// Name says which reader it is, for the log and the record.
	Name() string
	// Read is img's lines.
	Read(img *image.RGBA) ([]Line, error)
}

// ErrNoReader is why an image is unread on a system with no reader.
var ErrNoReader = errors.New("this computer has no text reader for images")

// Result is an image as it goes, with what was found in it.
type Result struct {
	// Type and Data are its media type and base64 as they go: as they
	// came unless something was covered (a WebP goes as a PNG then).
	Type, Data string
	// Hits are the values found in its text: covered, warned of (left
	// as they are) or blocked (covered, the request held back).
	Hits []redact.Hit
	// Unread is why its text couldn't be read; nil when it was. An
	// unread image is as it came, and nothing in it was looked for.
	Unread error
}

// MaxPixels is the largest image read: one larger is unread.
const MaxPixels = 64 << 20

// system is this system's own reader, found once; nil when there is none.
var system = sync.OnceValue(platform)

// engine is the reader images are read by: PP-OCR once it is downloaded,
// else the system's own (current, ppocr.go). A var for tests.
var engine = current

// SetEngine has images read by e (nil: none) until the returned func
// puts the one there was back. For tests.
func SetEngine(e Engine) (undo func()) {
	old := engine
	engine = func() Engine { return e }
	purge()
	return func() { engine = old; purge() }
}

// Available is the name of the reader images are read by, or "" when
// there is none.
func Available() string {
	if e := engine(); e != nil {
		return e.Name()
	}
	return ""
}

// System is the name of this system's own reader (Vision, Windows OCR,
// Tesseract), the one images are read by while PP-OCR isn't downloaded;
// "" when it has none.
func System() string {
	if e := system(); e != nil {
		return e.Name()
	}
	return ""
}

// busy holds the images read at once.
var busy = make(chan struct{}, 2)

// pixels is the memory the images decoded at once share: an image takes its
// part (holds) before it is decoded and gives it back once it is masked. A
// PNG of one colour is a few KB however many pixels it says it has, and a
// request's images are masked side by side: 100 of 4096×4096, 290 KB
// together, were all decoded and held until their turn to be read came,
// 1.6 GB.
var pixels = pixroom.New(512 << 20)

// holds is about what the image b, of header cfg, takes while it is
// masked: its pixels as its decoder keeps them, and once more as the
// readers take them (rgba) or as they are painted over (cover); and a third
// time while they are turned as its EXIF data says (upright).
func holds(p packed) int {
	n := pixroom.Holds(p.cfg, p.format, p.b) + p.cfg.Width*p.cfg.Height*max(pixroom.PixelBytes(p.cfg), 4)
	if p.lies != 1 {
		n += p.cfg.Width * p.cfg.Height * 4
	}
	return n
}

// Mask is the image of media type typ in base64 data with the values o
// masks covered.
func Mask(typ, data string, o redact.Options) Result {
	return MaskContext(context.Background(), typ, data, o)
}

// MaskContext is Mask for a request with ctx: once ctx ends no image is
// decoded or read for it any more, and one that wasn't yet is unread, with
// ctx's error.
func MaskContext(ctx context.Context, typ, data string, o redact.Options) Result {
	r := Result{Type: typ, Data: data}
	e := engine()
	if e == nil {
		r.Unread = ErrNoReader
		return r
	}
	sum := sha256.Sum256([]byte(data))
	lines, dp, err := readCached(ctx, e, sum, data)
	if err != nil {
		r.Unread = err
		return r
	}
	if dp != nil {
		defer dp.free()
	}
	text, pos := textOf(lines)
	var boxes []patch
	for _, p := range redact.Drawn(text, o) {
		r.Hits = append(r.Hits, p.Hit)
		if p.Hit.Action == redact.Warn {
			continue
		}
		boxes = append(boxes, patchesOf(lines, pos, text, p)...)
	}
	if len(boxes) == 0 {
		return r
	}
	key := outKey(sum, boxes)
	if out, ok := outs.get(key); ok {
		r.Type, r.Data = out.typ, out.data
		return r
	}
	if dp == nil {
		img, err := decodeHeld(ctx, data, nil)
		if err != nil {
			r.Unread = err
			return r
		}
		defer img.free()
		dp = &img
	}
	t, b, err := cover(*dp, boxes)
	if err != nil {
		r.Unread = err
		return r
	}
	if t == "" {
		t = typ
	}
	r.Type, r.Data = t, base64.StdEncoding.EncodeToString(b)
	outs.put(key, covered{r.Type, r.Data})
	return r
}

// decoded is an image as it came, and its format.
type decoded struct {
	img    image.Image
	format string
	free   func() // gives back the room it was decoded in (decodeHeld)
}

// decodeHeld is the image in base64 data, decoded once there is room for
// it, and for e to read it (nil: it was read): its free gives the room
// back.
func decodeHeld(ctx context.Context, data string, e Engine) (d decoded, err error) {
	p, err := unpack(data)
	if err != nil {
		return decoded{}, err
	}
	n := holds(p)
	if t, ok := e.(interface{ turnsCopies() }); ok && t != nil {
		n += p.cfg.Width * p.cfg.Height * 4 // everyWay
	}
	free, err := pixels.Take(ctx, n)
	if err != nil {
		return decoded{}, err
	}
	defer func() {
		if d.img == nil { // one that failed, or whose decoder panicked
			free()
		}
	}()
	if d, err = p.decode(); err != nil {
		return decoded{}, err
	}
	d.free = free
	return d, nil
}

// packed is an image as it came, its header read.
type packed struct {
	b      []byte
	format string
	cfg    image.Config
	lies   int // how its pixels lie (orientationOf)
}

// unpack is the image in base64 data, one of a format and a size read
// here.
func unpack(data string) (packed, error) {
	b, err := unbase64(data)
	if err != nil {
		return packed{}, fmt.Errorf("its base64 can't be read: %w", err)
	}
	format := redact.ImageFormat(data)
	cfgOf := map[string]func([]byte) (image.Config, error){
		"png":  func(b []byte) (image.Config, error) { return png.DecodeConfig(bytes.NewReader(b)) },
		"jpeg": func(b []byte) (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(b)) },
		"gif":  func(b []byte) (image.Config, error) { return gif.DecodeConfig(bytes.NewReader(b)) },
		"webp": func(b []byte) (image.Config, error) { return webp.DecodeConfig(bytes.NewReader(b)) },
	}[format]
	if cfgOf == nil {
		return packed{}, errors.New("its format can't be read here (PNG, JPEG, GIF and WebP can)")
	}
	cfg, err := cfgOf(b)
	if err != nil {
		return packed{}, fmt.Errorf("its %s can't be read: %w", format, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return packed{}, fmt.Errorf("it is %d×%d, larger than an image read here", cfg.Width, cfg.Height)
	}
	return packed{b, format, cfg, orientationOf(b, format)}, nil
}

// decode is p decoded, turned as it is meant to be seen: a photo is read
// so, and goes so once something in it is covered, since what encodes it
// then writes no EXIF data for whoever gets it to turn it by.
func (p packed) decode() (decoded, error) {
	b, format, cfg := p.b, p.format, p.cfg
	var img image.Image
	var err error
	switch format {
	case "png":
		img, err = png.Decode(bytes.NewReader(b))
	case "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(b))
	case "webp":
		img, err = webp.Decode(bytes.NewReader(b))
	case "gif":
		// Its frames are counted before any is decoded, and only the first
		// is: each frame is as large as the GIF may be, and a few KB of
		// LZW make one, so decoding all of an animated GIF's frames to
		// refuse it would hold gigabytes for a small image.
		switch gifFrames(b) {
		case 0:
			return decoded{}, errors.New("its gif can't be read")
		case 2:
			return decoded{}, errors.New("it is an animated GIF")
		}
		if img, err = gif.Decode(bytes.NewReader(b)); err == nil {
			p, ok := img.(*image.Paletted)
			if !ok {
				return decoded{}, errors.New("its gif can't be read")
			}
			if p.Rect != image.Rect(0, 0, cfg.Width, cfg.Height) {
				// a frame smaller than its GIF: read on the GIF's canvas
				full := image.NewPaletted(image.Rect(0, 0, cfg.Width, cfg.Height), p.Palette)
				draw.Draw(full, p.Rect, p, p.Rect.Min, draw.Src)
				img = full
			}
		}
	}
	if err != nil {
		return decoded{}, fmt.Errorf("its %s can't be read: %w", format, err)
	}
	if p.lies != 1 {
		img = upright(rgba(img), p.lies)
	}
	return decoded{img: img, format: format}, nil
}

// gifFrames is how many frames GIF b has, read from its blocks without
// decoding one: 2 when it has more than one, 0 when its blocks can't be
// read. Only the first frame is ever decoded (gif.Decode), so a GIF this
// reads wrong is still read as one frame, never as all of them.
func gifFrames(b []byte) int {
	if len(b) < 13 {
		return 0
	}
	i := 13 // header and logical screen descriptor
	if b[10]&0x80 != 0 {
		i += 3 << (b[10]&7 + 1)
	}
	blocks := func() bool { // data sub-blocks, to the empty one
		for i < len(b) {
			n := int(b[i])
			i += 1 + n
			if n == 0 {
				return i <= len(b)
			}
		}
		return false
	}
	frames := 0
	for i < len(b) {
		switch b[i] {
		case 0x21: // extension: its label, then sub-blocks
			i += 2
			if !blocks() {
				return 0
			}
		case 0x2c: // image descriptor
			if frames++; frames > 1 {
				return 2
			}
			if i+10 > len(b) {
				return 0
			}
			if f := b[i+9]; f&0x80 != 0 {
				i += 3 << (f&7 + 1)
			}
			i += 11 // descriptor and LZW minimum code size
			if !blocks() {
				return 0
			}
		case 0x3b: // trailer
			return frames
		default:
			return 0
		}
	}
	return frames
}

// unbase64 is data decoded, padded or not, standard or URL-safe, with
// any line breaks in it.
func unbase64(data string) ([]byte, error) {
	if strings.ContainsAny(data, "\r\n \t") {
		data = strings.NewReplacer("\r", "", "\n", "", " ", "", "\t", "").Replace(data)
	}
	data = strings.TrimRight(data, "=")
	if strings.ContainsAny(data, "-_") {
		return base64.RawURLEncoding.DecodeString(data)
	}
	return base64.RawStdEncoding.DecodeString(data)
}

// rgba is img as the readers take it.
func rgba(img image.Image) *image.RGBA {
	if m, ok := img.(*image.RGBA); ok && m.Rect.Min == (image.Point{}) {
		return m
	}
	b := img.Bounds()
	m := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(m, m.Rect, img, b.Min, draw.Src)
	return m
}

// read is the lines e reads in the image in data, and the image decoded,
// in its room until its free is called.
func read(ctx context.Context, e Engine, data string) (lines []Line, _ decoded, err error) {
	img, err := decodeHeld(ctx, data, e)
	if err != nil {
		return nil, decoded{}, err
	}
	done := false
	defer func() {
		if !done {
			img.free()
		}
	}()
	select {
	case busy <- struct{}{}:
	case <-ctx.Done():
		return nil, decoded{}, ctx.Err()
	}
	defer func() { <-busy }()
	if err := ctx.Err(); err != nil {
		return nil, decoded{}, err
	}
	if lines, err = e.Read(rgba(img.img)); err != nil {
		return nil, decoded{}, fmt.Errorf("%s couldn't read it: %w", e.Name(), err)
	}
	done = true
	return inOrder(lines), img, nil
}

// at is where a word is in textOf's text, and which it is.
type at struct {
	start, end, line, word int
}

// textOf is lines as one text, a line a line, words joined as they were
// written: with a space where one was, and none between two words of a
// script written without (Chinese, Japanese). at is where each word is in
// it.
func textOf(lines []Line) (string, []at) {
	var b strings.Builder
	var out []at
	for li, l := range lines {
		if li > 0 {
			b.WriteByte('\n')
		}
		for wi, w := range l {
			if wi > 0 && w.Space {
				b.WriteByte(' ')
			}
			start := b.Len()
			b.WriteString(asTyped(w.Text))
			out = append(out, at{start, b.Len(), li, wi})
		}
	}
	return b.String(), out
}

// asTyped is a word as it would have been typed: a reader sees a hyphen
// as a dash now and then (Windows' reads sk-proj- as sk—proj—), and a
// reader of Chinese gives @ and : in their full-width forms, where the
// rules find a key or an email by the ASCII ones. A reader also reads a
// Latin letter as its Cyrillic or Greek look-alike now and then (Vision
// read sk-proj-Da7aPr3f… with a Cyrillic а, #9954), and a key, email or
// token with one such letter matches no rule; in a word that has ASCII
// letters or digits too, so a word written in Russian or Greek is left as
// read, each is taken as the Latin letter.
func asTyped(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x2010 || r >= 0x370 && r < 0x530 }) {
		return s
	}
	latin := strings.ContainsFunc(s, func(r rune) bool { return r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) })
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0x2010 && r <= 0x2015, r == 0x2212, r == 0xfe58, r == 0xfe63:
			return '-'
		case r >= 0xff01 && r <= 0xff5e:
			return r - 0xff01 + '!'
		case latin:
			if l, ok := lookAlike[r]; ok {
				return l
			}
		}
		return r
	}, s)
}

// lookAlike is each Cyrillic and Greek letter drawn as a Latin one in
// the fonts a screenshot is in, with that Latin letter.
var lookAlike = map[rune]rune{
	// Cyrillic
	'а': 'a', 'с': 'c', 'ԁ': 'd', 'е': 'e', 'һ': 'h', 'і': 'i', 'ј': 'j', 'ӏ': 'l',
	'о': 'o', 'р': 'p', 'ԛ': 'q', 'ѕ': 's', 'у': 'y', 'ԝ': 'w', 'х': 'x',
	'А': 'A', 'В': 'B', 'С': 'C', 'Е': 'E', 'Н': 'H', 'І': 'I', 'Ј': 'J', 'К': 'K',
	'М': 'M', 'О': 'O', 'Р': 'P', 'Ѕ': 'S', 'Т': 'T', 'Х': 'X', 'У': 'Y', 'Ԛ': 'Q', 'Ԝ': 'W',
	// Greek
	'ο': 'o', 'ρ': 'p', 'ν': 'v', 'ι': 'i', 'α': 'a', 'κ': 'k', 'χ': 'x', 'υ': 'u',
	'Α': 'A', 'Β': 'B', 'Ε': 'E', 'Ζ': 'Z', 'Η': 'H', 'Ι': 'I', 'Κ': 'K', 'Μ': 'M',
	'Ν': 'N', 'Ο': 'O', 'Ρ': 'P', 'Τ': 'T', 'Υ': 'Y', 'Χ': 'X',
}

// unspaced says r is of a script written without spaces between words.
func unspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// spaced says a reader's word b after a on a line had a space before it:
// it is joined to a with none only where both are of a script written
// without spaces.
func spaced(a, b string) bool {
	last, _ := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(b)
	return !unspaced(last) || !unspaced(first)
}

// pad is how far a box is grown past its word's, as a share of its
// height, so the edges of the letters are covered too.
const pad = 0.2

// patch is a box to paint over, and the text drawn in it: the
// placeholder its value goes as, or "" for a box with none (the other
// lines of a value written over several).
//
// Its places are as way.Up has them.
type patch struct {
	way   Turn // the way its value's characters run
	box   image.Rectangle
	label string
	// lo and hi are the edges of the words to the left and right of box
	// (room): how far it may be widened for a label
	lo, hi int
	// guessLo and guessHi say box's side is in a word, where a guess put
	// it, a character's width beyond the value already (Word.part)
	guessLo, guessHi bool
}

// patchesOf is where the value p found in text (textOf's of lines, at
// pos) is in the image: on each line it is on, the box of its own
// characters, from its first to its last, and not the rest of the words
// it shares (key=sk-…'s key=, an email's "mail:" read as one word with
// it). Its placeholder goes in the widest of them.
func patchesOf(lines []Line, pos []at, text string, p redact.Place) []patch {
	var out []patch
	line := -1
	for _, w := range pos {
		if w.start >= p.End || w.end <= p.Start {
			continue
		}
		word := lines[w.line][w.word].up()
		r := word.part(text[w.start:w.end], max(p.Start, w.start)-w.start, min(p.End, w.end)-w.start)
		if r.Empty() {
			continue
		}
		guessed := word.guessed(text[w.start:w.end])
		if w.line != line || word.Turn != out[len(out)-1].way {
			line = w.line
			out = append(out, patch{way: word.Turn, box: r, guessLo: guessed && p.Start > w.start})
		}
		q := &out[len(out)-1]
		q.box = q.box.Union(r)
		q.guessHi = guessed && p.End < w.end
	}
	widest := 0
	for i := range out {
		q := &out[i]
		q.lo, q.hi = room(lines, q.way, q.box)
		if q.box.Dx() > out[widest].box.Dx() {
			widest = i
		}
	}
	if len(out) > 0 {
		out[widest].label = p.Hit.Placeholder
	}
	return out
}

// room is how far box, as way.Up has it, may be widened to the left (lo)
// and to the right (hi) with no word beside it on its line covered: to the
// nearest word's edge on each side, the rest of a word the value is part of
// (OPENAI_API_KEY= before a key) holding it at its own edge, and as far as
// the image goes where no word is. A word of another line counts when it is
// level with box: a card's or a table's columns are read as lines of their
// own.
func room(lines []Line, way Turn, box image.Rectangle) (lo, hi int) {
	lo, hi = math.MinInt32, math.MaxInt32
	for _, l := range lines {
		for _, w := range l {
			b := way.Up(w.Box)
			if mid := (b.Min.Y + b.Max.Y) / 2; mid < box.Min.Y || mid >= box.Max.Y {
				if mid = (box.Min.Y + box.Max.Y) / 2; mid < b.Min.Y || mid >= b.Max.Y {
					continue
				}
			}
			switch {
			case b.Max.X <= box.Min.X:
				lo = max(lo, b.Max.X)
			case b.Min.X >= box.Max.X:
				hi = min(hi, b.Min.X)
			default:
				if b.Min.X < box.Min.X {
					lo = max(lo, box.Min.X)
				}
				if b.Max.X > box.Max.X {
					hi = min(hi, box.Max.X)
				}
			}
		}
	}
	return lo, hi
}

// part is the box of the characters from byte a to byte b of typed, w's
// text as typed (asTyped, which keeps its runes one for one): all of Box
// for the whole word; for part of it, from the reader's own Edges where it
// gave them, else guessed: from guessEdges or from every character as wide
// as the next (a terminal's or an editor's monospace), whichever covers
// more, and a character's width more on each side it is cut, so a guess
// that is off covers a neighbour rather than leaves a character of the
// value. guessEdges alone, its capitals wider, put the cut after
// MY_LONG_DATABASE_PASSWORD= in monospace characters into the password.
func (w Word) part(typed string, a, b int) image.Rectangle {
	n := utf8.RuneCountInString(typed)
	if a <= 0 && b >= len(typed) || n == 0 {
		return w.Box
	}
	i := utf8.RuneCountInString(typed[:a])
	j := i + utf8.RuneCountInString(typed[a:b])
	edges, guessed := w.Edges, w.guessed(typed)
	if guessed {
		edges = guessEdges(typed, w.Box)
	}
	x0, x1 := edges[i], edges[j]
	if guessed {
		mono := func(k int) int { return w.Box.Min.X + (w.Box.Dx()*k+n/2)/n }
		x0, x1 = min(x0, mono(i)), max(x1, mono(j))
		m := (w.Box.Dx() + n - 1) / n
		if i > 0 {
			x0 -= m
		}
		if j < n {
			x1 += m
		}
	}
	return image.Rect(max(x0, w.Box.Min.X), w.Box.Min.Y, min(x1, w.Box.Max.X), w.Box.Max.Y)
}

// guessed says part guesses where typed's characters are.
func (w Word) guessed(typed string) bool {
	return !edgesFit(w.Edges, utf8.RuneCountInString(typed), w.Box)
}

// edgesFit says e are a reader's edges for n characters across box: n+1
// of them, left to right, within it, each character some width.
func edgesFit(e []int, n int, box image.Rectangle) bool {
	if len(e) != n+1 || e[0] < box.Min.X-1 || e[n] > box.Max.X+1 {
		return false
	}
	for k := 1; k <= n; k++ {
		if e[k] <= e[k-1] {
			return false
		}
	}
	return true
}

// guessEdges are where typed's characters are across box, for a reader
// that tells only a word's box: each as wide as it is in the fonts
// screenshots are in, roughly (an i or a dot half a letter, an m or a W
// half again, a capital a little wider, a CJK character two).
func guessEdges(typed string, box image.Rectangle) []int {
	var ws []float64
	total := 0.0
	for _, r := range typed {
		w := 1.0
		switch {
		case strings.ContainsRune("ijlI.,:;'|!`", r):
			w = 0.5
		case strings.ContainsRune("frt()[]{}-/\\\"", r):
			w = 0.7
		case strings.ContainsRune("mwMW@", r):
			w = 1.5
		case unicode.IsUpper(r):
			w = 1.2
		case r >= 0x1100 && (unspaced(r) || r >= 0xff00 && r <= 0xffef):
			w = 2
		}
		ws = append(ws, w)
		total += w
	}
	e := make([]int, len(ws)+1)
	e[0] = box.Min.X
	sum := 0.0
	for k, w := range ws {
		sum += w
		e[k+1] = box.Min.X + int(float64(box.Dx())*sum/total+0.5)
	}
	return e
}

// cover is img with each of boxes painted over, its placeholder drawn in
// it (label), encoded as it came (a WebP as a PNG, whose type t is then):
// its bytes.
func cover(img decoded, boxes []patch) (t string, out []byte, err error) {
	b := img.img.Bounds()
	var m draw.Image
	ink, paper := image.Image(image.Black), image.Image(image.White)
	switch src := img.img.(type) {
	case *image.Paletted:
		p := image.NewPaletted(src.Rect, append(color.Palette(nil), src.Palette...))
		copy(p.Pix, src.Pix)
		ink = image.NewUniform(p.Palette[inkIndex(&p.Palette)])
		paper = image.NewUniform(p.Palette[paperIndex(&p.Palette)])
		m = p
	case *image.RGBA, *image.NRGBA, *image.Gray, *image.RGBA64, *image.NRGBA64, *image.Gray16:
		m = cloneDraw(src)
	default:
		n := image.NewNRGBA(b)
		draw.Draw(n, b, src, b.Min, draw.Src)
		m = n
	}
	// every box is painted before any placeholder is drawn, so a box
	// grown over its neighbour's doesn't paint over its placeholder
	labels := make([]image.Rectangle, len(boxes))
	for i, p := range boxes {
		r := painted(img.img, p)
		draw.Draw(m, r, ink, image.Point{}, draw.Src)
		labels[i] = r
	}
	for i, p := range boxes {
		if p.label != "" {
			r := labels[i]
			if p.way != 0 {
				r = p.way.Up(r.Sub(b.Min)).Add(p.way.Shift(b.Size()))
			}
			label(seen(m, p.way).(draw.Image), r, p.label, paper)
		}
	}
	var w bytes.Buffer
	switch img.format {
	case "png":
		err = (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&w, m)
	case "jpeg":
		err = jpeg.Encode(&w, m, &jpeg.Options{Quality: 92})
	case "gif":
		err = gif.Encode(&w, m, &gif.Options{NumColors: 256})
	default: // webp: nothing here writes one
		t = "image/png"
		err = png.Encode(&w, m)
	}
	return t, w.Bytes(), err
}

// painted is what p is painted over in img: its box grown a little on
// every side, made wide enough for its placeholder (widen), and moved out
// over what is left of a letter its sides cut (inkPast), so it is never
// less than it is without that.
func painted(img image.Image, p patch) image.Rectangle {
	b := img.Bounds()
	if way := p.way; way != 0 { // as it is seen turned
		s := way.Shift(b.Size())
		p.way, p.box = 0, p.box.Add(s)
		p.lo, p.hi = p.lo+s.X, min(p.hi, math.MaxInt32-s.X)+s.X
		return way.Down(painted(seen(img, way), p).Sub(s)).Add(b.Min)
	}
	grow := max(2, int(float64(p.box.Dy())*pad+0.5))
	r := p.box.Inset(-grow)
	if p.label != "" {
		r = widen(r, p.box.Dy(), p.label, max(p.lo+grow, 0), min(p.hi-grow, b.Dx()))
	}
	if !p.guessLo {
		r.Min.X = min(r.Min.X, p.box.Min.X-inkPast(img, p.box, p.box.Min.X-1, -1, p.box.Min.X-max(p.lo, 0), grow))
	}
	if !p.guessHi {
		r.Max.X = max(r.Max.X, p.box.Max.X+inkPast(img, p.box, p.box.Max.X, 1, min(p.hi, b.Dx())-p.box.Max.X, grow))
	}
	return r.Add(b.Min).Intersect(b)
}

// inkPast is how many columns past a side of box have to be painted over
// for all of the value to be, x the first of them and x+step the next; 0
// where grow, what a box is grown by, is enough. PP-OCRv6 puts a word's
// start or end up to 13 pixels inside its first or last letter at 28px,
// and an edge of that letter was left in the masked image.
//
// The value's letters end at a blank as wide as a space, or, where none is
// before the word beside it, whose own box is room columns away, at the
// widest there, if a column short of that (slanted letters lean over it).
// With neither, the value comes first: the letter the side cuts is painted
// over whole, though it runs on into that word, and so is all there is
// before the word. Where the pixels can't tell a letter from what it is on
// (an underline, a picture), it is half the box's height, up to the word,
// and a third of it into a word the value is part of (Password:hunter2).
func inkPast(img image.Image, box image.Rectangle, x, step, room, grow int) int {
	space, half := max(3, box.Dy()/6), box.Dy()/2
	// the first column past the side is 1, and 0 the last one inside it
	ink := func(n int) bool {
		at := x + step*(n-1)
		return !blankIn(img, image.Rect(at, box.Min.Y, at+1, box.Max.Y))
	}
	upTo := func(last, more int) int {
		if last < grow {
			return 0
		}
		return last + more
	}
	in := 0
	for in > -half && ink(in) {
		in--
	}
	for n := 0; !ink(in - n); n++ {
		if n == space-1 {
			return 0 // the value ended in the box, and this isn't its
		}
	}
	last := 0 // the last column of ink so far
	for !ink(last) {
		last--
	}
	widest, end := 0, 0 // the widest blank so far, and the ink before it
	for n := 1; n <= half+space; n++ {
		if !ink(n) {
			if n-last == space {
				return upTo(last, space-1)
			}
			continue
		}
		if blank := n - last - 1; blank > widest {
			widest, end = blank, last
		}
		if n > room {
			if widest >= space-1 {
				return upTo(end, widest-1)
			}
			break
		}
		last = n
	}
	last = max(last, 0)
	cut := 0
	for cut < half && ink(cut) && ink(cut+1) {
		cut++
	}
	switch {
	case cut == half && room > 0:
		last = min(half, room)
	case cut == half:
		last = box.Dy() / 3
	default:
		last = max(last, cut)
	}
	if last == room {
		return upTo(last, 0)
	}
	return upTo(last, 1)
}

// blankIn says img has nothing drawn in r, which counts from its corner:
// its pixels are of one colour, but for blankWithin. Outside img is blank.
func blankIn(img image.Image, r image.Rectangle) bool {
	r = r.Add(img.Bounds().Min).Intersect(img.Bounds())
	lo, hi := [3]uint32{0xffff, 0xffff, 0xffff}, [3]uint32{}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			for i, v := range [3]uint32{cr, cg, cb} {
				lo[i], hi[i] = min(lo[i], v), max(hi[i], v)
				if hi[i]>>8-lo[i]>>8 > blankWithin {
					return false
				}
			}
		}
	}
	return true
}

// blankWithin is how far apart, of 255, the pixels of a blank may be in
// each of red, green and blue: what a JPEG leaves round letters, and less
// than the palest letter a reader reads.
const blankWithin = 24

// inkIndex is the palette's index of an opaque black, added when it has
// room, else its darkest opaque colour.
func inkIndex(p *color.Palette) int {
	best, dark := -1, uint32(1<<32-1)
	for i, c := range *p {
		r, g, b, a := c.RGBA()
		if a != 0xffff {
			continue
		}
		if y := 299*r + 587*g + 114*b; y < dark {
			best, dark = i, y
		}
	}
	if dark == 0 {
		return best
	}
	if len(*p) < 256 {
		*p = append(*p, color.Black)
		return len(*p) - 1
	}
	if best < 0 {
		best = 0
	}
	return best
}

// paperIndex is the palette's index of an opaque white, added when it
// has room, else its lightest opaque colour.
func paperIndex(p *color.Palette) int {
	best, light := -1, -1
	for i, c := range *p {
		r, g, b, a := c.RGBA()
		if a != 0xffff {
			continue
		}
		if y := int(299*r + 587*g + 114*b); y > light {
			best, light = i, y
		}
	}
	if light == 1000*0xffff {
		return best
	}
	if len(*p) < 256 {
		*p = append(*p, color.White)
		return len(*p) - 1
	}
	return max(best, 0)
}

// The placeholder's letters: Go Mono Bold, whose l, I and 1 and O and 0
// are drawn apart, as a placeholder's letters need (Go Bold's l read as 1).
var labelFont = sync.OnceValue(func() *opentype.Font {
	f, _ := opentype.Parse(gomonobold.TTF)
	return f
})

// minLabel is the smallest size, in pixels, a placeholder is drawn at:
// smaller, a vendor's model can't read it (an image is scaled down before
// it is read, too), and its box goes without one. Its value is kept for
// the replies all the same.
const minLabel = 9

// labelEm is s's letters' height and its width, drawn in labelFont at
// 1px: a size times them is how tall and how wide s is at that size.
// Measured at 100px, which the hinting can't round.
func labelEm(s string) (h, w float64, ok bool) {
	f := labelFont()
	if f == nil {
		return 0, 0, false
	}
	const at = 100
	big, err := opentype.NewFace(f, &opentype.FaceOptions{Size: at, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return 0, 0, false
	}
	defer big.Close()
	mt := big.Metrics()
	h = float64(mt.Ascent+mt.Descent) / 64 / at
	w = float64(font.MeasureString(big, s)) / 64 / at
	return h, w, h > 0 && w > 0
}

// labelSize is the size s fits r at: 90% of its height, 94% of its width.
func labelSize(r image.Rectangle, h, w float64) float64 {
	return min(0.9*float64(r.Dy())/h, 0.94*float64(r.Dx())/w)
}

// widen is r, the box painted over a value whose own letters are text
// pixels tall, made wide enough for s, its placeholder, to be drawn as
// tall as those letters and at minLabel at least: to the right first,
// where a line goes on after the value (Password: …), then to the left,
// no further than lo and hi (room). A placeholder is longer than a
// password or a phone number, whose box was too narrow for 9px letters
// and went plain, so a model saw a black block where it was and nothing
// to name it by (rigentei on X, an ssh login card's password). A box
// with no room around it stays as it is, and its placeholder is drawn as
// large as fits, or not at all.
func widen(r image.Rectangle, text int, s string, lo, hi int) image.Rectangle {
	h, w, ok := labelEm(s)
	if !ok {
		return r
	}
	size := max(minLabel, min(0.9*float64(r.Dy())/h, 0.9*float64(text)/h))
	if size > 0.9*float64(r.Dy())/h || labelSize(r, h, w) >= size {
		// too low for minLabel however wide, or wide enough
		return r
	}
	more := int(math.Ceil(size*w/0.94)) - r.Dx()
	right := min(more, max(0, hi-r.Max.X))
	r.Max.X += right
	r.Min.X -= min(more-right, max(0, r.Min.X-lo))
	return r
}

// label draws s in src across r, as large as it fits, centred: in
// nothing when it can't be drawn at minLabel.
func label(m draw.Image, r image.Rectangle, s string, src image.Image) {
	h, w, ok := labelEm(s)
	if !ok {
		return
	}
	size := labelSize(r, h, w)
	if size < minLabel {
		return
	}
	face, err := opentype.NewFace(labelFont(), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return
	}
	defer face.Close()
	mt := face.Metrics()
	tw := font.MeasureString(face, s)
	x := fixed.I(r.Min.X) + (fixed.I(r.Dx())-tw)/2
	y := fixed.I(r.Min.Y) + (fixed.I(r.Dy())-mt.Ascent-mt.Descent)/2 + mt.Ascent
	d := font.Drawer{Dst: m, Src: src, Face: face, Dot: fixed.Point26_6{X: x, Y: y}}
	d.DrawString(s)
}

// cloneDraw is a copy of img to paint on.
func cloneDraw(img image.Image) draw.Image {
	switch src := img.(type) {
	case *image.RGBA:
		return &image.RGBA{Pix: bytes.Clone(src.Pix), Stride: src.Stride, Rect: src.Rect}
	case *image.NRGBA:
		return &image.NRGBA{Pix: bytes.Clone(src.Pix), Stride: src.Stride, Rect: src.Rect}
	case *image.Gray:
		return &image.Gray{Pix: bytes.Clone(src.Pix), Stride: src.Stride, Rect: src.Rect}
	case *image.RGBA64:
		return &image.RGBA64{Pix: bytes.Clone(src.Pix), Stride: src.Stride, Rect: src.Rect}
	case *image.NRGBA64:
		return &image.NRGBA64{Pix: bytes.Clone(src.Pix), Stride: src.Stride, Rect: src.Rect}
	case *image.Gray16:
		return &image.Gray16{Pix: bytes.Clone(src.Pix), Stride: src.Stride, Rect: src.Rect}
	}
	b := img.Bounds()
	n := image.NewNRGBA(b)
	draw.Draw(n, b, img, b.Min, draw.Src)
	return n
}

// The caches: what was read in an image, by its base64's hash and the
// reader (PP-OCR downloaded or deleted reads it again), so a screenshot
// sent again on each turn of a conversation is read once; and an image as
// it went, by that hash and the boxes covered in it.
var (
	reads = newLRU[readKey, []Line](512, func([]Line) int { return 1 })
	outs  = newLRU[[32]byte, covered](64<<20, func(c covered) int { return len(c.data) + 64 })
)

type covered struct{ typ, data string }

type readKey struct {
	sum    [32]byte
	reader string
}

func purge() {
	reads.clear()
	outs.clear()
}

// readCached is the lines e reads in the image in data, read once for
// each image: the image decoded too when it was read now, in its room
// until its free is called, nil when its lines were read before.
func readCached(ctx context.Context, e Engine, sum [32]byte, data string) ([]Line, *decoded, error) {
	k := readKey{sum, e.Name()}
	if l, ok := reads.get(k); ok {
		return l, nil, nil
	}
	lines, img, err := read(ctx, e, data)
	if err != nil {
		return nil, nil, err
	}
	reads.put(k, lines)
	return lines, &img, nil
}

func outKey(sum [32]byte, boxes []patch) [32]byte {
	h := sha256.New()
	h.Write(sum[:])
	for _, p := range boxes {
		r := p.box
		fmt.Fprintf(h, "%d,%d,%d,%d,%q,%d,%d,%t,%t;", r.Min.X, r.Min.Y, r.Max.X, r.Max.Y, p.label, p.lo, p.hi, p.guessLo, p.guessHi)
		h.Write([]byte{byte(p.way)})
	}
	var k [32]byte
	h.Sum(k[:0])
	return k
}

// lru is a cache of at most max by size, the least used let go first.
type lru[K comparable, V any] struct {
	mu   sync.Mutex
	max  int
	n    int
	size func(V) int
	ll   *list.List
	at   map[K]*list.Element
}

type entry[K comparable, V any] struct {
	k K
	v V
}

func newLRU[K comparable, V any](max int, size func(V) int) *lru[K, V] {
	return &lru[K, V]{max: max, size: size, ll: list.New(), at: map[K]*list.Element{}}
}

func (c *lru[K, V]) get(k K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.at[k]; ok {
		c.ll.MoveToFront(e)
		return e.Value.(entry[K, V]).v, true
	}
	var zero V
	return zero, false
}

func (c *lru[K, V]) put(k K, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.at[k]; ok {
		c.n -= c.size(e.Value.(entry[K, V]).v)
		c.ll.Remove(e)
	}
	c.at[k] = c.ll.PushFront(entry[K, V]{k, v})
	c.n += c.size(v)
	for c.n > c.max && c.ll.Len() > 1 {
		e := c.ll.Back()
		c.n -= c.size(e.Value.(entry[K, V]).v)
		delete(c.at, e.Value.(entry[K, V]).k)
		c.ll.Remove(e)
	}
}

func (c *lru[K, V]) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	c.at = map[K]*list.Element{}
	c.n = 0
}
