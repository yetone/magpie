package imgmask

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"reflect"
	"slices"
	"testing"
)

// storedAs is the EXIF orientation of an image whose words run as way.
var storedAs = [4]int{1, 8, 3, 6}

// turnedLines is lines as they lie in a w×h image turned so that they run
// as way, with their edges if edges.
func turnedLines(lines []Line, way Turn, w, h int, edges bool) []Line {
	out := make([]Line, len(lines))
	size := image.Pt(w, h)
	if way&1 == 1 {
		size = image.Pt(h, w)
	}
	shift := way.Shift(size)
	for i, l := range lines {
		for _, word := range l {
			box := word.Box
			word.Box, word.Turn = way.Down(box.Sub(shift)), way
			if edges {
				n := len([]rune(word.Text))
				for k := range n + 1 {
					word.Edges = append(word.Edges, way.Edge(box.Min.X+k*box.Dx()/n-shift.X))
				}
			}
			out[i] = append(out[i], word)
		}
	}
	return out
}

// What covers a turned value is what covers it in the image turned back,
// pixel for pixel, its placeholder too: with the characters' places told
// and guessed, the value a whole word or the end of one.
func TestMaskCoversATurnedValue(t *testing.T) {
	const w, h = 640, 200
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w { // no two places alike
			m.SetRGBA(x, y, color.RGBA{uint8(180 + x%70), uint8(180 + y%70), uint8(200 + (x+y)%50), 255})
		}
	}
	lines := []Line{
		words(20, "export", "OPENAI_API_KEY="+fakeKey, "#mine"),
		words(70, "contact:", fakeMail, "or"),
		words(120, "phone", fakePhone),
	}
	for _, edges := range []bool{false, true} {
		var want *image.RGBA
		for way := range Turn(4) {
			e := &shownEye{lines: turnedLines(lines, way, w, h, edges)}
			restore := SetEngine(e)
			purge()
			res := Mask("image/png", encode(t, "png", stored(m, storedAs[way])), both)
			restore()
			if res.Unread != nil || len(res.Hits) != 3 {
				t.Fatalf("turn %d: %d values found, unread %v", way, len(res.Hits), res.Unread)
			}
			got := seenAs(decoded64(t, res.Data), storedAs[way])
			if way == 0 {
				want = got
				if bytes.Equal(want.Pix, m.Pix) {
					t.Fatal("nothing was covered")
				}
				continue
			}
			if off := unlike(got, want); off > 0 {
				t.Errorf("turn %d, edges %v: %d pixels aren't as they are in the image turned back", way, edges, off)
			}
		}
	}
}

// unlike is how many pixels of a and b, of one size, aren't the same.
func unlike(a, b *image.RGBA) (n int) {
	if a.Rect != b.Rect {
		return a.Rect.Dx() * a.Rect.Dy()
	}
	for i := 0; i < len(a.Pix); i += 4 {
		if !bytes.Equal(a.Pix[i:i+4], b.Pix[i:i+4]) {
			n++
		}
	}
	return n
}

// An image whose bounds don't begin at (0, 0) is seen turned as any other.
func TestSeenTurned(t *testing.T) {
	m := image.NewRGBA(image.Rect(7, -3, 7+5, -3+3))
	for i := range m.Pix {
		m.Pix[i] = uint8(i)
	}
	for way := range Turn(4) {
		v := seen(m, way)
		want := seenAs(m, storedAs[way])
		if way != 0 && v.Bounds() != want.Rect {
			t.Fatalf("turn %d: seen %v, not %v", way, v.Bounds(), want.Rect)
		}
		b := v.Bounds()
		for y := range want.Rect.Dy() {
			for x := range want.Rect.Dx() {
				if v.At(b.Min.X+x, b.Min.Y+y) != want.At(x, y) {
					t.Fatalf("turn %d: (%d, %d) is %v, not %v", way, x, y, v.At(b.Min.X+x, b.Min.Y+y), want.At(x, y))
				}
			}
		}
		red := color.RGBA{255, 0, 0, 255}
		n := image.NewRGBA(m.Rect)
		v = seen(n, way)
		v.(draw.Image).Set(v.Bounds().Min.X+1, v.Bounds().Min.Y+2, red)
		if got := seenAs(n, storedAs[way]).At(1, 2); got != red {
			t.Errorf("turn %d: what was drawn at (1, 2) is %v there", way, got)
		}
	}
}

// Lines that lie one way follow each other as they are read.
func TestLinesInTheOrderTheyAreRead(t *testing.T) {
	lines := []Line{words(10, "first"), words(50, "second", "more"), words(90, "third")}
	first := func(ls []Line) (out []string) {
		for _, l := range ls {
			out = append(out, l[0].Text)
		}
		return out
	}
	want := first(lines)
	for way := range Turn(4) {
		got := turnedLines(lines, way, 300, 120, false)
		if way != 0 {
			slices.SortFunc(got, func(a, b Line) int {
				return a[0].Box.Min.Y*1000 + a[0].Box.Min.X - b[0].Box.Min.Y*1000 - b[0].Box.Min.X
			})
		}
		if got := first(inOrder(got)); !slices.Equal(got, want) {
			t.Errorf("turn %d: %q", way, got)
		}
	}
	// two ways in one image: the longer text first, each together
	mixed := []Line{words(10, "a"), turnedLines([]Line{words(20, "much longer")}, 1, 300, 120, false)[0], words(30, "b")}
	if got := first(inOrder(mixed)); !slices.Equal(got, []string{"much longer", "a", "b"}) {
		t.Errorf("mixed: %q", got)
	}
}

func tries(ways ...Turn) func(reading) []Turn { return func(reading) []Turn { return ways } }

// A reader of upright text only is shown the image each way until it surely
// reads words, and each word is where it lies in the image as it came. What
// it made of the same text the wrong way up is dropped, and what is
// elsewhere in the image isn't.
func TestReadEveryWay(t *testing.T) {
	const w, h = 340, 120
	line := []Line{words(50, "contact:", fakeMail)}
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	mark := image.Pt(12, 100)
	m.SetRGBA(mark.X, mark.Y, color.RGBA{255, 0, 0, 255})
	for way := range Turn(4) {
		times := 0
		read := func(m *image.RGBA) (reading, error) {
			times++
			if m.Rect == image.Rect(0, 0, w, h) && m.RGBAAt(mark.X, mark.Y).R == 255 {
				return reading{[]Line{slices.Clone(line[0])}, 3}, nil
			}
			c := m.Rect.Max.Div(2)
			return reading{[]Line{
				{{Text: "same", Box: image.Rect(c.X-3, c.Y-3, c.X+3, c.Y+3)}},
				{{Text: "other", Box: image.Rect(0, 0, 3, 3)}},
			}, 1}, nil
		}
		got, err := everyWay(stored(m, storedAs[way]), tries(3, 1, 2), 3, 2, read)
		if err != nil {
			t.Fatal(err)
		}
		if want := turnedLines(line, way, w, h, false)[0]; !reflect.DeepEqual(got[0], want) || len(got) != times {
			t.Errorf("turn %d, read %d times: %v, not %v first", way, times, got, want)
		}
		for _, l := range got[1:] {
			if l[0].Text != "other" {
				t.Errorf("turn %d: %q was kept", way, l[0].Text)
			}
		}
		if way == 0 && times != 1 {
			t.Errorf("one read at once was read %d times", times)
		}
	}
	// none sure: everything read is kept, whichever way
	got, err := everyWay(m, tries(2), 3, 2, func(*image.RGBA) (reading, error) {
		return reading{[]Line{words(40, "9Wt4Ry2Lk8Vn")}, 0}, nil
	})
	if err != nil || len(got) != 2 || got[0][0].Turn != 0 || got[1][0].Turn != 2 {
		t.Errorf("none sure: %v, %v", got, err)
	}
}

// What Windows OCR made of a screenshot upside down has no three words it
// is known by, and the screenshot has.
func TestWordsKnown(t *testing.T) {
	for text, want := range map[string]bool{
		"export contact: li.wei@northwind-labs.io phone 13912345678 Build passed in 12 seconds":              true,
		"go: downloading example.com/module0 vl.2.0 done in 120ms, then the server said it was ready":        true,
		"\u8bf7 \u8f93 \u5165 \u5bc6 \u7801":                                                                 true,
		"spuojas u! passed pung 8L9SbEZ16E1 auoqd :pewoj uodxa SPUD\u00f6S passed O!\u2022sqPl\u2014pu!M141": false,
		"waul JO auo Ixau amel 01 \u00c5pe\u00f61 sem mes lamas uat.p 'swozt u! auop azalnpow/woyaldwexa":    false,
		"E o o X o E o > o E E o u \u531a 0- \u4ec1 \u4eba \u5f50":                                           false,
	} {
		if n := wordsKnown([]Line{words(10, text)}); (n >= 3) != want {
			t.Errorf("%q: %d", text, n)
		}
	}
}

// Tesseract tells where a line on its side is, and not that it is.
func TestLineOnItsSide(t *testing.T) {
	up := words(10, "contact:", fakeMail)
	down := turnedLines([]Line{up}, 1, 300, 60, false)[0]
	for _, c := range []struct {
		l    Line
		want bool
	}{{up, false}, {down, true}, {down[:1], true}, {Line{{Text: "l", Box: image.Rect(0, 0, 6, 20)}}, false}, {nil, false}} {
		if got := c.l.onItsSide(); got != c.want {
			t.Errorf("%v: %v", c.l, got)
		}
	}
	if aside([]Line{up}) || !aside([]Line{down}) || !aside([]Line{up[:1], down}) || aside(nil) {
		t.Error("which way most of the text runs is told wrongly")
	}
}

// How an image lies is told only by EXIF data that is whole.
func TestOrientationOf(t *testing.T) {
	for _, format := range []string{"jpeg", "png", "webp"} {
		for _, big := range []bool{false, true} {
			var b []byte
			if format == "webp" {
				chunk := func(id string, p []byte) []byte {
					c := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(p)))
					return append(append(c, p...), make([]byte, len(p)&1)...)
				}
				body := bytes.Join([][]byte{[]byte("WEBP"), chunk("VP8X", make([]byte, 10)), chunk("VP8L", make([]byte, 7)), chunk("EXIF", exifOf(6, big))}, nil)
				b = append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
			} else {
				raw, err := base64.StdEncoding.DecodeString(blank(t, format, 8, 8))
				if err != nil {
					t.Fatal(err)
				}
				if o := orientationOf(raw, format); o != 1 {
					t.Errorf("%s with no EXIF data: %d", format, o)
				}
				b = withEXIF(raw, exifOf(6, big), format)
			}
			if o := orientationOf(b, format); o != 6 {
				t.Errorf("%s, big-endian %v: %d, not 6", format, big, o)
			}
			for n := range b { // cut anywhere: told, or not, and no more
				if o := orientationOf(b[:n], format); o != 1 && o != 6 {
					t.Errorf("%s cut at %d: %d", format, n, o)
				}
			}
			for i := range b { // any byte of it anything
				c := slices.Clone(b)
				for _, v := range []byte{0, 1, 0x7f, 0x80, 0xff} {
					c[i] = v
					if o := orientationOf(c, format); o < 1 || o > 8 {
						t.Errorf("%s with %#x at %d: %d", format, v, i, o)
					}
				}
			}
		}
	}
	for _, o := range []int{0, 9, 65535} {
		if got := tiffOrientation(exifOf(o, true)); got != 1 {
			t.Errorf("orientation %d is taken as %d", o, got)
		}
	}
}
