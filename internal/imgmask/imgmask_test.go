package imgmask

import (
	"bytes"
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

// The words a value is in are covered with solid ink, the words beside
// them are left, and the image keeps its size and its format: a PNG as a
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
			if !filled(m, l[1].Box) {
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
	f := &fake{lines: []Line{words(10, fakeMail)}}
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
	// the same words are covered from the same read
	o := both
	o.Shape = true
	if r := Mask("image/png", data, o); r.Data != first.Data {
		t.Error("the same boxes covered differently")
	}
	if n := f.reads.Load(); n != 1 {
		t.Errorf("read %d times", n)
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
	if !filled(m, f.lines[0][1].Box) || !filled(m, f.lines[1][0].Box) || !untouched(m, f.lines[0][0].Box) {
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
// again, none of them is there, every pixel of their words is ink, and
// the line with nothing to mask is still read as it was.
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
					box, ok := boxOf(lines, v)
					if !ok {
						t.Fatalf("no word with %q", v)
					}
					if !filled(out, box) {
						t.Errorf("dark %v: %q's box %v isn't all ink", darkTheme, v, box)
					}
				}
				after, _ := readText(t, e, out)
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
