package imgmask

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/yetone/magpie/internal/redact"
)

// The values the fixtures show: a made-up key, an email and a phone
// number, none of them anyone's.
const (
	fakeKey   = "sk-proj-Da7aPr3f1xQm9Wt4Ry2Lk8Vn"
	fakeMail  = "li.wei@northwind-labs.io"
	fakePhone = "13912345678"
)

var both = redact.Options{Secrets: true, Personal: true}

// fake reads the words it was given, wherever they are, and counts its
// reads.
type fake struct {
	lines []Line
	err   error
	reads atomic.Int32
}

func (f *fake) Name() string { return "fake" }
func (f *fake) Read(*image.RGBA) ([]Line, error) {
	f.reads.Add(1)
	return f.lines, f.err
}

// decode is the image in base64 data.
func decode(data string) (decoded, error) {
	p, err := unpack(data)
	if err != nil {
		return decoded{}, err
	}
	return p.decode()
}

// readOnce is what e reads in the image in data, and the image decoded.
func readOnce(e Engine, data string) ([]Line, decoded, error) {
	lines, d, err := read(context.Background(), e, data)
	if err == nil {
		d.free()
	}
	return lines, d, err
}

// words is a line of words, each 20px high, side by side from x.
func words(y int, ws ...string) Line {
	var l Line
	x := 10
	for i, w := range ws {
		l = append(l, Word{Text: w, Box: image.Rect(x, y, x+len(w)*9, y+20), Space: i > 0})
		x += len(w)*9 + 9
	}
	return l
}

// blank is a w×h white image in format, as base64.
func blank(t testing.TB, format string, w, h int) string {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
	return encode(t, format, m)
}

func encode(t testing.TB, format string, m image.Image) string {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&b, m)
	case "jpeg":
		err = jpeg.Encode(&b, m, &jpeg.Options{Quality: 95})
	case "gif":
		err = gif.Encode(&b, m, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func decoded64(t testing.TB, data string) image.Image {
	t.Helper()
	d, err := decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return d.img
}

func dark(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return r < 0x2000 && g < 0x2000 && b < 0x2000
}

// filled says every pixel of r in m is ink.
func filled(m image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if !dark(m.At(x, y)) {
				return false
			}
		}
	}
	return true
}

// paintedOver says r in m is painted over, with its placeholder drawn in it
// or not: the box cover draws over r (grown as it grows a word's box) is
// ink at its edges, where no letter of a placeholder reaches but for a
// pixel or two, and in most of it.
func paintedOver(m image.Image, r image.Rectangle) bool {
	g := r.Inset(-max(2, int(float64(r.Dy())*pad+0.5))).Intersect(m.Bounds())
	edge, inkEdge := 0, 0
	for y := g.Min.Y; y < g.Max.Y; y++ {
		for x := g.Min.X; x < g.Max.X; x++ {
			if y != g.Min.Y && y != g.Max.Y-1 && x != g.Min.X && x != g.Max.X-1 {
				continue
			}
			edge++
			if dark(m.At(x, y)) {
				inkEdge++
			}
		}
	}
	ink := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if dark(m.At(x, y)) {
				ink++
			}
		}
	}
	return inkEdge*10 >= edge*9 && ink*2 > r.Dx()*r.Dy()
}

// light says some pixel of r in m is light: a placeholder's letters.
func light(m image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if r, g, b, _ := m.At(x, y).RGBA(); r > 0xc000 && g > 0xc000 && b > 0xc000 {
				return true
			}
		}
	}
	return false
}

// untouched says no pixel of r in m is ink.
func untouched(m image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if dark(m.At(x, y)) {
				return false
			}
		}
	}
	return true
}

// The words a value is in are covered with solid ink (its placeholder
// drawn in it where it fits), the words beside them are left, and the image keeps its size and its format: a PNG as a
// PNG, a JPEG as a JPEG, a GIF as a GIF, and a WebP, which nothing here
// writes, as a PNG under its new media type.
func TestMaskCoversTheValuesWords(t *testing.T) {
	const webp = "UklGRjQAAABXRUJQVlA4TCcAAAAvL8AFAA/wj/8n///jf/7jAYoBoIEyyd8ug77HBhDR/wlAXOaJDwEA" // 48×24, lossless
	f := &fake{}
	t.Cleanup(SetEngine(f))
	for _, c := range []struct {
		format, typ, data, wantType string
		w, h                        int
	}{
		{"png", "image/png", blank(t, "png", 400, 80), "image/png", 400, 80},
		{"jpeg", "image/jpeg", blank(t, "jpeg", 400, 80), "image/jpeg", 400, 80},
		{"gif", "image/gif", blank(t, "gif", 400, 80), "image/gif", 400, 80},
		{"webp", "image/webp", webp, "image/png", 48, 24},
	} {
		t.Run(c.format, func(t *testing.T) {
			purge()
			if c.format == "webp" {
				f.lines = []Line{{{Text: "to", Box: image.Rect(2, 2, 10, 10)}, {Text: "a@kelvarn.io", Box: image.Rect(26, 2, 44, 10), Space: true}}}
			} else {
				f.lines = []Line{words(10, "mail", fakeMail, "now"), words(45, "Build", "passed")}
			}
			r := Mask(c.typ, c.data, both)
			if r.Unread != nil {
				t.Fatal(r.Unread)
			}
			if r.Type != c.wantType || r.Data == c.data {
				t.Fatalf("type %q, changed %v", r.Type, r.Data != c.data)
			}
			if len(r.Hits) != 1 || r.Hits[0].Kind != "EMAIL" {
				t.Fatalf("hits %+v", r.Hits)
			}
			if got := redact.ImageFormat(r.Data); "image/"+got != c.wantType {
				t.Errorf("written as %q", got)
			}
			m := decoded64(t, r.Data)
			if m.Bounds() != image.Rect(0, 0, c.w, c.h) {
				t.Errorf("size %v", m.Bounds())
			}
			l := f.lines[0]
			if !paintedOver(m, l[1].Box) {
				t.Error("the email's word isn't covered")
			}
			if !untouched(m, l[0].Box) {
				t.Error("the word before it was covered too")
			}
			if c.format != "webp" && !untouched(m, image.Rect(10, 45, 200, 65)) {
				t.Error("the line with nothing in it was covered")
			}
		})
	}
}

// With no reader, a reader that fails, or an image it can't open, an
// image is unread: as it came, nothing found in it, and never told as
// masked.
func TestMaskUnread(t *testing.T) {
	png1 := blank(t, "png", 40, 20)
	t.Run("no reader", func(t *testing.T) {
		t.Cleanup(SetEngine(nil))
		r := Mask("image/png", png1, both)
		if !errors.Is(r.Unread, ErrNoReader) || r.Data != png1 || len(r.Hits) != 0 {
			t.Errorf("%+v", r)
		}
		if Available() != "" {
			t.Errorf("Available %q", Available())
		}
	})
	f := &fake{lines: []Line{words(0, fakeMail)}}
	t.Cleanup(SetEngine(f))
	frames := func() string {
		g := &gif.GIF{}
		for range 2 {
			p := image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.White, color.Black})
			g.Image, g.Delay = append(g.Image, p), append(g.Delay, 10)
		}
		var b bytes.Buffer
		if err := gif.EncodeAll(&b, g); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}()
	for name, data := range map[string]string{
		"svg":          base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>` + fakeMail + `</text></svg>`)),
		"bad base64":   "iVBORw0KGgo!!!",
		"cut png":      png1[:len(png1)/2],
		"animated gif": frames,
	} {
		r := Mask("image/png", data, both)
		if r.Unread == nil || r.Data != data || len(r.Hits) != 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	f.err = errors.New("the reader broke")
	if r := Mask("image/png", png1, both); r.Unread == nil || r.Data != png1 {
		t.Errorf("a failed read: %+v", r)
	}
}

// A value the user set to warn of is told and left as it is; one set to
// block is covered and told as blocked, for the request to be held back.
func TestMaskActions(t *testing.T) {
	f := &fake{lines: []Line{words(10, "mail", fakeMail)}}
	t.Cleanup(SetEngine(f))
	data := blank(t, "png", 400, 40)
	o := both
	o.Actions = map[string]string{"EMAIL": redact.Warn}
	r := Mask("image/png", data, o)
	if r.Data != data || len(r.Hits) != 1 || r.Hits[0].Action != redact.Warn {
		t.Errorf("warn: changed %v, hits %+v", r.Data != data, r.Hits)
	}
	o.Actions = map[string]string{"EMAIL": redact.Block}
	r = Mask("image/png", data, o)
	if r.Data == data || len(r.Hits) != 1 || r.Hits[0].Action != redact.Block {
		t.Errorf("block: changed %v, hits %+v", r.Data != data, r.Hits)
	}
}

// An image sent again (a screenshot each turn of a conversation carries)
// is read once, and covered once.
func TestMaskReadsAnImageOnce(t *testing.T) {
	f := &fake{lines: []Line{words(10, fakeKey)}}
	t.Cleanup(SetEngine(f))
	data := blank(t, "png", 400, 40)
	first := Mask("image/png", data, both)
	for range 5 {
		if r := Mask("image/png", data, both); r.Data != first.Data || len(r.Hits) != 1 {
			t.Fatalf("again: %+v", r.Hits)
		}
	}
	if n := f.reads.Load(); n != 1 {
		t.Errorf("read %d times", n)
	}
	// told another way (a made-up key of its form, not a placeholder),
	// the same words are covered from the same read, with what they go
	// as now drawn in them
	o := both
	o.Shape = true
	if r := Mask("image/png", data, o); r.Data == first.Data || len(r.Hits) != 1 || r.Hits[0].Placeholder == first.Hits[0].Placeholder {
		t.Errorf("the other way drew the same: %+v", r.Hits)
	}
	if n := f.reads.Load(); n != 1 {
		t.Errorf("read %d times", n)
	}
}

// A value is covered and not the rest of the word or line it is in, as
// tight as the reader tells where its characters are, and the box has
// the placeholder the value goes as drawn in it, which is kept for the
// replies: a reply naming it comes back with the value (rigentei on X).
func TestMaskDrawsThePlaceholder(t *testing.T) {
	const pre = "key="
	f := &fake{}
	t.Cleanup(SetEngine(f))
	data := blank(t, "png", 600, 80)
	for _, c := range []struct {
		name  string
		edges bool
	}{{"guessed", false}, {"read", true}} {
		t.Run(c.name, func(t *testing.T) {
			purge()
			l := words(10, "build", "ok", pre+fakeKey)
			w := &l[2]
			if c.edges {
				for i := range len(w.Text) + 1 {
					w.Edges = append(w.Edges, w.Box.Min.X+9*i)
				}
			}
			f.lines = []Line{l, words(45, "Build", "passed")}
			r := Mask("image/png", data, both)
			if len(r.Hits) != 1 || r.Hits[0].Kind != "API_KEY" {
				t.Fatalf("hits %+v", r.Hits)
			}
			ph := r.Hits[0].Placeholder
			if !strings.HasPrefix(ph, "{{API_KEY_") {
				t.Fatalf("placeholder %q", ph)
			}
			m := decoded64(t, r.Data)
			key := image.Rect(w.Box.Min.X+9*len(pre), w.Box.Min.Y, w.Box.Max.X, w.Box.Max.Y)
			// the key= before it: all of it as read, all but its = as guessed
			// (the box is grown 4px past the key's, and a guessed cut a
			// character more, 9px, give or take)
			keep := image.Rect(w.Box.Min.X, w.Box.Min.Y, key.Min.X-4, w.Box.Max.Y)
			if !c.edges {
				keep.Max.X -= 9 + 2
			}
			if !paintedOver(m, key) {
				t.Error("the key isn't covered")
			}
			if !untouched(m, keep) || !untouched(m, l[0].Box.Union(l[1].Box)) {
				t.Error("the words beside the key were covered too")
			}
			if !untouched(m, image.Rect(0, 40, 600, 80)) {
				t.Error("the line with nothing in it was covered")
			}
			if !light(m, key) {
				t.Error("no placeholder drawn in the key's box")
			}
			if got := redact.Restore("Rotate "+ph+" today", false); got != "Rotate "+fakeKey+" today" {
				t.Errorf("a reply naming it comes back as %q", got)
			}
		})
	}
	// a box too small to draw it in legibly is covered all the same, and
	// the value kept for the replies
	purge()
	f.lines = []Line{{{Text: fakeMail, Box: image.Rect(10, 10, 60, 16)}}}
	r := Mask("image/png", blank(t, "png", 100, 30), both)
	if len(r.Hits) != 1 {
		t.Fatalf("hits %+v", r.Hits)
	}
	m := decoded64(t, r.Data)
	if !filled(m, f.lines[0][0].Box) {
		t.Error("the small box isn't all ink")
	}
	if got := redact.Restore(r.Hits[0].Placeholder, false); got != fakeMail {
		t.Errorf("restored as %q", got)
	}
}

// A reader's own edges for its characters are taken when they go left
// to right across the word, and left for a guess when they don't.
func TestBadEdgesGuessed(t *testing.T) {
	box := image.Rect(100, 0, 160, 10)
	// edges that leave a character no width are a reader's slip, not
	// where it is: the guess covers it
	w := Word{Text: "abcd", Box: box, Edges: []int{100, 160, 160, 160, 160}}
	if r := w.part("abcd", 3, 4); r.Empty() || r.Min.X > 145 || r.Max.X != 160 {
		t.Errorf("a reader's bad edges taken: %v", r)
	}
}

// A guessed cut never leaves a character of the value outside its box,
// in the monospace text a terminal or an editor shows: a long name in
// capitals before the value (or after it) was guessed wider than it is,
// and the cut put inside the value.
func TestGuessedCutLeavesNoneOfTheValue(t *testing.T) {
	const cw = 9
	for _, c := range []struct{ pre, val, post string }{
		{"MY_VERY_LONG_PRODUCTION_DATABASE_PASSWORD=", "q7x2m9k4w1z8p3v6n5b0c7y2t4r8s1d6f3g9h2j5k8l1a4e7u0", ""},
		{"AWS_SECRET_ACCESS_KEY=", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", ""},
		{"pw:", "q7x2m9k4w1z8p3v6", ";EXPORTED_FOR_THE_PRODUCTION_ENVIRONMENT"},
		{"key=", "sk-0123456789abcdefghij", ""},
	} {
		typed := c.pre + c.val + c.post
		n := len(typed)
		w := Word{Text: typed, Box: image.Rect(100, 0, 100+n*cw, 20)}
		r := w.part(typed, len(c.pre), len(c.pre)+len(c.val))
		start, end := 100+len(c.pre)*cw, 100+(len(c.pre)+len(c.val))*cw
		if r.Min.X > start || r.Max.X < end {
			t.Errorf("%s…: box %d to %d, value at %d to %d", c.pre, r.Min.X, r.Max.X, start, end)
		}
		// and the name before it stays mostly in sight
		if c.pre != "" && r.Min.X < start-2*cw {
			t.Errorf("%s…: box starts at %d, %d characters before the value", c.pre, r.Min.X, (start-r.Min.X)/cw)
		}
	}
}

// Words of a script written without spaces are joined without one, so a
// value split into characters by the reader is found whole.
func TestTextOfJoinsAsWritten(t *testing.T) {
	lines := []Line{
		{{Text: "电"}, {Text: "话", Space: spaced("电", "话")}, {Text: fakePhone, Space: spaced("话", fakePhone)}},
		{{Text: "mail"}, {Text: fakeMail, Space: true}},
	}
	text, pos := textOf(lines)
	if text != "电话 "+fakePhone+"\nmail "+fakeMail {
		t.Errorf("text %q", text)
	}
	if len(pos) != 5 || text[pos[2].start:pos[2].end] != fakePhone || pos[4].line != 1 {
		t.Errorf("at %+v", pos)
	}
}

// A value a reader read with dashes for its hyphens, or with full-width
// @ and dots, is found as typed, and its words covered.
func TestMaskReadsAsTyped(t *testing.T) {
	f := &fake{lines: []Line{words(10, "key", "sk—proj—Da7aPr3f1xQm9Wt4Ry2Lk8Vn"), words(40, "li．wei＠northwind‐labs．io")}}
	t.Cleanup(SetEngine(f))
	r := Mask("image/png", blank(t, "png", 500, 70), both)
	kinds := map[string]bool{}
	for _, h := range r.Hits {
		kinds[h.Kind] = true
	}
	if !kinds["API_KEY"] || !kinds["EMAIL"] {
		t.Fatalf("hits %+v", r.Hits)
	}
	m := decoded64(t, r.Data)
	if !paintedOver(m, f.lines[0][1].Box) || !paintedOver(m, f.lines[1][0].Box) || !untouched(m, f.lines[0][0].Box) {
		t.Error("covered the wrong words")
	}
}

// screenshot is a PNG of lines of text as a terminal shows them, in Go's
// own font: dark on light, or light on dark.
func screenshot(t testing.TB, w, h int, darkTheme bool, lines ...string) string {
	t.Helper()
	ft, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: 26, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	bg, fg := color.Color(color.RGBA{250, 250, 247, 255}), color.Color(color.RGBA{30, 30, 30, 255})
	if darkTheme {
		bg, fg = color.RGBA{28, 30, 36, 255}, color.RGBA{220, 223, 228, 255}
	}
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Rect, image.NewUniform(bg), image.Point{}, draw.Src)
	d := font.Drawer{Dst: m, Src: image.NewUniform(fg), Face: face}
	for i, l := range lines {
		d.Dot = fixed.P(24, 48+i*44)
		d.DrawString(l)
	}
	return encode(t, "png", m)
}

// realReaders are the real readers there are here: this system's own
// (none on Linux without tesseract), and PP-OCR where its files are
// (ppTestFiles). The test is skipped with neither.
func realReaders(t testing.TB) []Engine {
	t.Helper()
	var out []Engine
	if e := platform(); e != nil {
		out = append(out, e)
	}
	if _, _, _, ok := ppTestFiles(); ok {
		out = append(out, ppEngine{})
	}
	if len(out) == 0 {
		t.Skip("this system has no reader, and no PP-OCR files are given")
	}
	return out
}

// useReader has images read by e for the test; PP-OCR from ppTestFiles.
func useReader(t testing.TB, e Engine) {
	t.Helper()
	if _, ok := e.(ppEngine); ok {
		usePPTestFiles(t)
	}
	t.Cleanup(SetEngine(e))
}

// readText is every word e reads in m, a line a line.
func readText(t testing.TB, e Engine, m image.Image) (string, []Line) {
	t.Helper()
	lines, err := e.Read(rgba(m))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := textOf(lines)
	return text, lines
}

// boxOf is the box of the word e read that has s in it.
func boxOf(lines []Line, s string) (image.Rectangle, bool) {
	for _, l := range lines {
		for _, w := range l {
			if strings.Contains(asTyped(w.Text), s) {
				return w.Box, true
			}
		}
	}
	return image.Rectangle{}, false
}

// On each real reader, a generated screenshot with a made-up key, an
// email and a phone number in it goes with all three covered: read
// again, none of them is there, each is read as its placeholder, and
// the words beside them and the line with nothing to mask are still
// read as they were.
func TestMaskRealScreenshot(t *testing.T) {
	for _, e := range realReaders(t) {
		t.Run(e.Name(), func(t *testing.T) {
			useReader(t, e)
			for _, darkTheme := range []bool{false, true} {
				purge()
				data := screenshot(t, 1100, 260, darkTheme,
					"export OPENAI_API_KEY="+fakeKey,
					"contact: "+fakeMail,
					"phone "+fakePhone,
					"Build passed in 12 seconds",
				)
				before, lines := readText(t, e, decoded64(t, data))
				for _, v := range []string{fakeMail, fakePhone, "Build passed"} {
					if !strings.Contains(before, v) {
						t.Fatalf("dark %v: %s didn't read %q in the original:\n%s", darkTheme, e.Name(), v, before)
					}
				}
				if !strings.Contains(before, "sk-proj-") {
					t.Fatalf("dark %v: the key wasn't read:\n%s", darkTheme, before)
				}
				r := Mask("image/png", data, both)
				if r.Unread != nil {
					t.Fatal(r.Unread)
				}
				kinds := map[string]bool{}
				for _, h := range r.Hits {
					kinds[h.Kind] = true
				}
				if !kinds["API_KEY"] || !kinds["EMAIL"] || !kinds["PHONE"] {
					t.Errorf("dark %v: found %v in\n%s", darkTheme, kinds, before)
				}
				out := decoded64(t, r.Data)
				if out.Bounds() != image.Rect(0, 0, 1100, 260) || r.Type != "image/png" {
					t.Errorf("as %s %v", r.Type, out.Bounds())
				}
				for _, v := range []string{"sk-proj-", fakeMail, fakePhone} {
					if _, ok := boxOf(lines, v); !ok {
						t.Fatalf("no word with %q", v)
					}
				}
				after, _ := readText(t, e, out)
				// what is drawn over each value is read as its placeholder,
				// which a reply naming it brings back: but for the letters a
				// reader takes for one another (Vision reads Go Mono's I as
				// ] now and then), and for two slips at most (Vision has
				// read a 3 as } and put a comma after EMAIL)
				for _, h := range r.Hits {
					if near(alike(after), alike(strings.Trim(h.Placeholder, "{}"))) > 2 {
						t.Errorf("dark %v: %s's placeholder %s isn't read in the masked image:\n%s", darkTheme, h.Kind, h.Placeholder, after)
					}
				}
				// and the words it shared a line or a word with still are:
				// whole where the reader tells where each character is,
				// and but for the character at the cut where it is guessed
				// (part). Read as alike, and with no _ or space, since a
				// reader drops one now and then from a line with a
				// placeholder in it.
				name := "OPENAI_API_KEY"
				if _, ok := e.(ppEngine); !ok {
					name = "OPENAI_API_K"
				}
				bare := strings.NewReplacer("_", "", " ", "")
				for _, v := range []string{name, "contact:", "phone"} {
					if !strings.Contains(alike(bare.Replace(after)), alike(bare.Replace(v))) {
						t.Errorf("dark %v: %q isn't read any more:\n%s", darkTheme, v, after)
					}
				}
				for _, v := range []string{fakeMail, fakePhone, "13912", "northwind", "sk-proj", "Da7aPr3f"} {
					if strings.Contains(after, v) {
						t.Errorf("dark %v: %q is read in the masked image:\n%s", darkTheme, v, after)
					}
				}
				if !strings.Contains(after, "Build passed") {
					t.Errorf("dark %v: the line with nothing in it isn't read any more:\n%s", darkTheme, after)
				}
			}
		})
	}
}

// near is how few edits make pat out of some part of text.
func near(text, pat string) int {
	t, p := []rune(text), []rune(pat)
	prev := make([]int, len(t)+1) // a match may start anywhere: row 0 is 0
	for i := 1; i <= len(p); i++ {
		cur := make([]int, len(t)+1)
		cur[0] = i
		for j := 1; j <= len(t); j++ {
			sub := prev[j-1]
			if p[i-1] != t[j-1] {
				sub++
			}
			cur[j] = min(sub, prev[j]+1, cur[j-1]+1)
		}
		prev = cur
	}
	return slices.Min(prev)
}

// alike is s in lower case with the letters a reader takes for one
// another made one.
func alike(s string) string {
	return strings.NewReplacer("]", "l", "[", "l", "|", "l", "!", "l", "1", "l", "i", "l", "0", "o").Replace(strings.ToLower(s))
}

// BenchmarkMaskScreenshot is what masking a screenshot costs on each
// real reader, read afresh each time (no cache): a 1440×900 window
// with a key, an email and a phone number among twenty lines.
func BenchmarkMaskScreenshot(b *testing.B) {
	lines := []string{"$ make test", "ok  github.com/acme/api  4.2s", "contact: " + fakeMail, "export OPENAI_API_KEY=" + fakeKey, "phone " + fakePhone}
	for i := range 15 {
		lines = append(lines, fmt.Sprintf("go: downloading example.com/module%d v1.2.%d done in 120ms", i, i))
	}
	data := screenshot(b, 1440, 900, true, lines...)
	for _, e := range realReaders(b) {
		b.Run(e.Name(), func(b *testing.B) {
			useReader(b, e)
			for range b.N {
				purge()
				if r := Mask("image/png", data, both); r.Unread != nil || r.Data == data {
					b.Fatalf("unread %v", r.Unread)
				}
			}
		})
	}
}
