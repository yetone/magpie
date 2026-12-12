// Package imgmask covers what masking finds in the text of an image a
// request carries: the image's words are read on this computer (PP-OCR
// once it is downloaded, ppocr.go, else each system's own reader), the
// values Settings → Privacy masks are found in them by the same rules as
// in text (redact.Places), and each one's words are painted over with a
// solid box, the image's size and format kept. Nothing about an image leaves the computer to be read, and
// the user's own model never sees one for it.
//
// An image whose words can't be read (no reader on this system, one that
// failed, a format it can't open) is told as unread, never as masked:
// the caller sends it as written and says so, or holds the request back
// (Settings' strict choice).
package imgmask

import (
	"bytes"
	"container/list"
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
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/webp"

	"github.com/yetone/magpie/internal/redact"
)

// Word is a word a reader read, with its box in the image's pixels.
type Word struct {
	Text string
	Box  image.Rectangle
	// Space says a space was before it on its line
	Space bool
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

// Mask is the image of media type typ in base64 data with the values o
// masks covered.
func Mask(typ, data string, o redact.Options) Result {
	r := Result{Type: typ, Data: data}
	e := engine()
	if e == nil {
		r.Unread = ErrNoReader
		return r
	}
	sum := sha256.Sum256([]byte(data))
	lines, dp, err := readCached(e, sum, data)
	if err != nil {
		r.Unread = err
		return r
	}
	text, pos := textOf(lines)
	var boxes []image.Rectangle
	for _, p := range redact.Places(text, o) {
		r.Hits = append(r.Hits, p.Hit)
		if p.Hit.Action == redact.Warn {
			continue
		}
		for _, w := range pos {
			if w.start < p.End && w.end > p.Start {
				boxes = append(boxes, lines[w.line][w.word].Box)
			}
		}
	}
	if len(boxes) == 0 {
		return r
	}
	key := outKey(sum, boxes)
	if out, ok := outs.get(key); ok {
		r.Type, r.Data = out.typ, out.data
		return r
	}
	var img decoded
	if dp != nil {
		img = *dp
	} else if img, err = decode(data); err != nil {
		r.Unread = err
		return r
	}
	t, b, err := cover(img, boxes)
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
}

// decode is the image in base64 data.
func decode(data string) (decoded, error) {
	b, err := unbase64(data)
	if err != nil {
		return decoded{}, fmt.Errorf("its base64 can't be read: %w", err)
	}
	format := redact.ImageFormat(data)
	cfgOf := map[string]func([]byte) (image.Config, error){
		"png":  func(b []byte) (image.Config, error) { return png.DecodeConfig(bytes.NewReader(b)) },
		"jpeg": func(b []byte) (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(b)) },
		"gif":  func(b []byte) (image.Config, error) { return gif.DecodeConfig(bytes.NewReader(b)) },
		"webp": func(b []byte) (image.Config, error) { return webp.DecodeConfig(bytes.NewReader(b)) },
	}[format]
	if cfgOf == nil {
		return decoded{}, errors.New("its format can't be read here (PNG, JPEG, GIF and WebP can)")
	}
	cfg, err := cfgOf(b)
	if err != nil {
		return decoded{}, fmt.Errorf("its %s can't be read: %w", format, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return decoded{}, fmt.Errorf("it is %d×%d, larger than an image read here", cfg.Width, cfg.Height)
	}
	var img image.Image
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

// read is the lines e reads in the image in data, and the image decoded.
func read(e Engine, data string) ([]Line, decoded, error) {
	img, err := decode(data)
	if err != nil {
		return nil, decoded{}, err
	}
	busy <- struct{}{}
	defer func() { <-busy }()
	lines, err := e.Read(rgba(img.img))
	if err != nil {
		return nil, decoded{}, fmt.Errorf("%s couldn't read it: %w", e.Name(), err)
	}
	return lines, img, nil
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

// cover is img with each of boxes painted over, encoded as it came (a
// WebP as a PNG, whose type t is then): its bytes.
func cover(img decoded, boxes []image.Rectangle) (t string, out []byte, err error) {
	b := img.img.Bounds()
	var m draw.Image
	ink := image.Image(image.Black)
	switch src := img.img.(type) {
	case *image.Paletted:
		p := image.NewPaletted(src.Rect, append(color.Palette(nil), src.Palette...))
		copy(p.Pix, src.Pix)
		ink = image.NewUniform(p.Palette[inkIndex(&p.Palette)])
		m = p
	case *image.RGBA, *image.NRGBA, *image.Gray, *image.RGBA64, *image.NRGBA64, *image.Gray16:
		m = cloneDraw(src)
	default:
		n := image.NewNRGBA(b)
		draw.Draw(n, b, src, b.Min, draw.Src)
		m = n
	}
	for _, r := range boxes {
		grow := max(2, int(float64(r.Dy())*pad+0.5))
		r = r.Inset(-grow).Add(b.Min).Intersect(b)
		draw.Draw(m, r, ink, image.Point{}, draw.Src)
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
// each image: the image decoded too when it was read now, nil when its
// lines were read before.
func readCached(e Engine, sum [32]byte, data string) ([]Line, *decoded, error) {
	k := readKey{sum, e.Name()}
	if l, ok := reads.get(k); ok {
		return l, nil, nil
	}
	lines, img, err := read(e, data)
	if err != nil {
		return nil, nil, err
	}
	reads.put(k, lines)
	return lines, &img, nil
}

func outKey(sum [32]byte, boxes []image.Rectangle) [32]byte {
	h := sha256.New()
	h.Write(sum[:])
	for _, r := range boxes {
		fmt.Fprintf(h, "%d,%d,%d,%d;", r.Min.X, r.Min.Y, r.Max.X, r.Max.Y)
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
