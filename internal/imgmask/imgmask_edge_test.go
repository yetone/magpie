package imgmask

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/yetone/magpie/internal/redact"
)

// edgeCard is a card with a password on its last line, between before and
// after, drawn as each kind of screenshot has it.
type edgeCard struct {
	name                 string
	size                 float64
	italic, dark, jpeg   bool
	table                bool // in a table's cells, a rule on each side
	before, value, after string
}

// edgeCards are the cards PP-OCRv6 puts the value's start or end inside
// its first or last letter on (testdata/ppocr-edges.json).
var edgeCards = []edgeCard{
	{name: "light", size: 16, before: "Password: ", value: "Xk9#mPq2v7"},
	{name: "light, jpeg", size: 16, jpeg: true, italic: true, before: "Password: ", value: "Xk9#mPq2v7"},
	{name: "dark", size: 20, dark: true, before: "Password: ", value: "Wk9#mPq2v7"},
	{name: "dark, jpeg", size: 28, dark: true, jpeg: true, italic: true, before: "Password: ", value: "Xk9#mPq2vW"},
	{name: "words on both sides", size: 28, jpeg: true, italic: true, before: "Password: ", value: "Xk9#mPq2vj", after: " Port: 22"},
	{name: "words on both sides, dark", size: 16, dark: true, italic: true, before: "Password: ", value: "Xk9#mPq2v7", after: " Port: 22"},
	{name: "table", size: 16, table: true, before: "Password", value: "Xk9#mPq2vW"},
	{name: "table, dark", size: 28, table: true, dark: true, before: "Password", value: "Xk9#mPq2vj"},
	{name: "side by side", size: 16, before: "Password: ", value: "Wk9#mPq2v7", after: "      Host: 10.0.0.2"},
	{name: "side by side, dark", size: 16, dark: true, jpeg: true, italic: true, before: "Password: ", value: "Xk9#mPq2v7", after: "      Host: 10.0.0.2"},
	{name: "no space before it", size: 20, before: "Password:", value: "Wk9#mPq2v7"},
	{name: "no space before it, italic", size: 16, jpeg: true, italic: true, before: "Password:", value: "Xk9#mPq2v7"},
}

// drawn is the card, and the same card without its value; what the image
// sent is of the first.
func (c edgeCard) drawn(t testing.TB) (m, bare *image.RGBA, data string) {
	t.Helper()
	ttf := goregular.TTF
	if c.italic {
		ttf = goitalic.TTF
	}
	ft, err := opentype.Parse(ttf)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: c.size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	paper, ink := color.RGBA{250, 250, 247, 255}, color.RGBA{30, 30, 30, 255}
	if c.dark {
		paper, ink = color.RGBA{0, 0, 0, 255}, color.RGBA{255, 255, 255, 255}
	}
	px := int(c.size)
	draws := func(value bool) *image.RGBA {
		m := image.NewRGBA(image.Rect(0, 0, 30*px, 10*px))
		draw.Draw(m, m.Rect, image.NewUniform(paper), image.Point{}, draw.Src)
		d := font.Drawer{Dst: m, Src: image.NewUniform(ink), Face: face}
		say := func(x, y int, s string) int {
			d.Dot = fixed.P(x, y)
			d.DrawString(s)
			return d.Dot.X.Ceil()
		}
		for i, l := range []string{"Protocol: SSH", "Host: 192.168.31.192", "User: root"} {
			say(px, 2*px*(i+1), l)
		}
		rule := func(x int) {
			if c.table {
				draw.Draw(m, image.Rect(x, 8*px-int(c.size*1.3), x+1, 8*px+int(c.size*0.6)), image.NewUniform(ink), image.Point{}, draw.Src)
			}
		}
		x := say(px, 8*px, c.before)
		if c.table {
			x += px
		}
		rule(x - px/2)
		if value {
			say(x, 8*px, c.value)
		}
		x += font.MeasureString(face, c.value).Ceil()
		rule(x + px/2)
		say(x, 8*px, c.after)
		return m
	}
	m, bare = draws(true), draws(false)
	if !c.jpeg {
		return m, bare, encode(t, "png", m)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return m, bare, base64.StdEncoding.EncodeToString(b.Bytes())
}

// valuePatch is where the card's password is painted over, as lines,
// read off data, have it.
func (c edgeCard) valuePatch(t testing.TB, lines []Line) (patch, bool) {
	t.Helper()
	text, pos := textOf(lines)
	for _, p := range redact.Drawn(text, both) {
		if strings.Contains(alike(text[p.Start:p.End]), alike(c.value[1:8])) {
			ps := patchesOf(lines, pos, text, p)
			if len(ps) != 1 {
				t.Fatalf("%s: the password is in %d boxes", c.name, len(ps))
			}
			return ps[0], true
		}
	}
	return patch{}, false
}

// leaves is how many pixels of the value's ink r doesn't cover.
func leaves(m, bare *image.RGBA, r image.Rectangle) (n int) {
	for y := range m.Rect.Dy() {
		for x := range m.Rect.Dx() {
			if m.RGBAAt(x, y) != bare.RGBAAt(x, y) && !(image.Point{X: x, Y: y}).In(r) {
				n++
			}
		}
	}
	return n
}

// unmoved is p painted over as it was before its sides were moved out
// over the letters they cut.
func unmoved(img image.Image, p patch) image.Rectangle {
	p.guessLo, p.guessHi = true, true
	return painted(img, p)
}

// checkEdges has none of the value's ink outside what it is painted over
// with, that never less than it was, and with neighbours no more of what
// is beside it covered than was, where a space or more is between; it
// tells how many pixels were left before.
func (c edgeCard) checkEdges(t *testing.T, lines []Line, neighbours bool) (before int) {
	t.Helper()
	m, bare, data := c.drawn(t)
	img, err := decode(data)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.valuePatch(t, lines)
	if !ok {
		text, _ := textOf(lines)
		t.Fatalf("%s: no password found in\n%s", c.name, text)
	}
	was, is := unmoved(img.img, p), painted(img.img, p)
	if n := leaves(m, bare, is); n > 0 {
		t.Errorf("%s: %d pixels of the password are left beside %v, painted for %v", c.name, n, is, p.box)
	}
	if !was.In(is) || is.Min.Y != was.Min.Y || is.Max.Y != was.Max.Y {
		t.Errorf("%s: %v is painted over, less than the %v before", c.name, is, was)
	}
	if neighbours && !strings.HasSuffix(c.before, ":") {
		paper := bare.RGBAAt(0, 0)
		n := 0
		for y := is.Min.Y; y < is.Max.Y; y++ {
			for x := is.Min.X; x < is.Max.X; x++ {
				if at := (image.Point{X: x, Y: y}); !at.In(was) && bare.RGBAAt(x, y) != paper {
					n++
				}
			}
		}
		if n > 0 {
			t.Errorf("%s: %v covers %d more pixels of what is beside the password than %v did", c.name, is, n, was)
		}
	}
	return leaves(m, bare, was)
}

// PP-OCRv6 tells a word's start or end up to 13 pixels inside its first
// or last letter, and a masked image kept an edge of the password there:
// a stroke of its X or its j. Its box is moved out over the whole letter,
// with the words beside it left. The reads are PP-OCRv6's own of these
// cards, kept in testdata, so this runs with no model; that they still are
// is TestMaskLeavesNoEdgeRealReaders', where its files are.
func TestMaskLeavesNoEdgeOfAValue(t *testing.T) {
	reads := ppEdgeReads(t)
	for _, c := range edgeCards {
		lines, ok := reads[c.name]
		if !ok {
			t.Errorf("testdata has no read of %q", c.name)
			continue
		}
		if n := c.checkEdges(t, lines, true); n == 0 {
			t.Errorf("%s: nothing was left of the password before either: the card shows nothing", c.name)
		}
		// and Mask paints over all of that
		_, _, data := c.drawn(t)
		img, err := decode(data)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := c.valuePatch(t, lines)
		restore := SetEngine(&fake{lines: lines})
		purge()
		out := decoded64(t, Mask("image/png", data, both).Data)
		restore()
		is := painted(img.img, p)
		left, right := is, is
		left.Max.X, right.Min.X = is.Min.X+1, is.Max.X-1
		if !filled(out, left) || !filled(out, right) {
			t.Errorf("%s: the masked image isn't painted over from side to side of %v", c.name, is)
		}
	}
}

// Read by each real reader, no edge of the password is left either, and
// PP-OCRv6 reads the cards as testdata has them: with
// MAGPIE_RECORD_EDGES=1, testdata is written from what it reads.
func TestMaskLeavesNoEdgeRealReaders(t *testing.T) {
	for _, e := range realReaders(t) {
		t.Run(e.Name(), func(t *testing.T) {
			useReader(t, e)
			_, pp := e.(ppEngine)
			reads := map[string][]Line{}
			for _, c := range edgeCards {
				_, _, data := c.drawn(t)
				lines, _, err := readOnce(e, data)
				if err != nil {
					t.Fatal(err)
				}
				reads[c.name] = lines
				if _, ok := c.valuePatch(t, lines); !ok {
					text, _ := textOf(lines)
					t.Logf("%s: %s doesn't read the password:\n%s", c.name, e.Name(), text)
					continue
				}
				c.checkEdges(t, lines, pp)
			}
			if !pp {
				return
			}
			if os.Getenv("MAGPIE_RECORD_EDGES") != "" {
				var b bytes.Buffer
				b.WriteString("{")
				for i, c := range edgeCards {
					if i > 0 {
						b.WriteString(",")
					}
					name, _ := json.Marshal(c.name)
					read, _ := json.Marshal(reads[c.name])
					fmt.Fprintf(&b, "\n%s: %s", name, read)
				}
				b.WriteString("\n}\n")
				if err := os.WriteFile("testdata/ppocr-edges.json", b.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for name, kept := range ppEdgeReads(t) {
				if got, _ := json.Marshal(reads[name]); !sameReads(kept, reads[name]) {
					t.Errorf("%s: testdata isn't what PP-OCRv6 reads: %s", name, got)
				}
			}
		})
	}
}

// sameReads says a and b are the same words, each box and edge within a
// pixel: another processor's arithmetic may round one the other way.
func sameReads(a, b []Line) bool {
	near := func(a, b int) bool { return max(a-b, b-a) <= 1 }
	return slices.EqualFunc(a, b, func(a, b Line) bool {
		return slices.EqualFunc(a, b, func(a, b Word) bool {
			return a.Text == b.Text && a.Space == b.Space && slices.EqualFunc(a.Edges, b.Edges, near) &&
				near(a.Box.Min.X, b.Box.Min.X) && near(a.Box.Min.Y, b.Box.Min.Y) && near(a.Box.Max.X, b.Box.Max.X) && near(a.Box.Max.Y, b.Box.Max.Y)
		})
	})
}

// ppEdgeReads are PP-OCRv6's reads of edgeCards, by the card's name.
func ppEdgeReads(t testing.TB) map[string][]Line {
	t.Helper()
	b, err := os.ReadFile("testdata/ppocr-edges.json")
	if err != nil {
		t.Fatal(err)
	}
	var reads map[string][]Line
	if err := json.Unmarshal(b, &reads); err != nil {
		t.Fatal(err)
	}
	return reads
}
