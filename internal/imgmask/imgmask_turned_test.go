package imgmask

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
)

// uprightAt is where the pixel (x, y) of a W×H image, as it is meant to be
// seen, lies in one stored as EXIF orientation o says: 1 as it is seen, 2
// mirrored, 3 upside down, 4 both, 5 to 8 those on their side.
func uprightAt(o, x, y, w, h int) (int, int) {
	switch o {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6: // the first row stored is the right side, seen: turned clockwise
		return y, w - 1 - x
	case 7:
		return h - 1 - y, w - 1 - x
	case 8:
		return h - 1 - y, x
	}
	return x, y
}

// stored is m as orientation o stores it.
func stored(m image.Image, o int) *image.RGBA {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if o >= 5 {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			sx, sy := uprightAt(o, x, y, w, h)
			out.Set(sx, sy, m.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// seenAs is m, stored as orientation o has it, as it is meant to be seen.
func seenAs(m image.Image, o int) *image.RGBA {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	if o >= 5 {
		w, h = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			sx, sy := uprightAt(o, x, y, w, h)
			out.Set(x, y, m.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return out
}

// Text that lies on its side or upside down in an image was read as
// nothing, or read and only half covered: a photo of a screen taken with
// the phone held another way showed a key whole, or its last characters.
func TestMaskTurnedPicturesRealReaders(t *testing.T) {
	const w, h = 1100, 260
	lines := []string{"export OPENAI_API_KEY=" + fakeKey, "contact: " + fakeMail, "phone " + fakePhone, "Build passed in 12 seconds"}
	names := []string{"export OPENAI_API_KEY=", "contact: ", "phone "}
	m := decoded64(t, screenshot(t, w, h, false, lines...))
	bare := decoded64(t, screenshot(t, w, h, false, names[0], names[1], names[2], lines[3]))
	none := decoded64(t, screenshot(t, w, h, false))
	differ := func(a, b image.Image, x, y int) bool {
		return color.RGBAModel.Convert(a.At(x, y)) != color.RGBAModel.Convert(b.At(x, y))
	}
	for _, e := range realReaders(t) {
		useReader(t, e)
		for _, way := range []struct {
			name string
			o    int
		}{{"as it is", 1}, {"on its right side", 8}, {"upside down", 3}, {"on its left side", 6}} {
			t.Run(e.Name()+"/"+way.name, func(t *testing.T) {
				purge()
				res := Mask("image/png", encode(t, "png", stored(m, way.o)), both)
				if res.Unread != nil {
					t.Fatal(res.Unread)
				}
				out := seenAs(decoded64(t, res.Data), way.o)
				if out.Rect.Dx() != w || out.Rect.Dy() != h {
					t.Fatalf("a %d×%d image came back %v", w, h, out.Rect)
				}
				for i, l := range lines {
					// the pixels of its value's characters, and of the others'
					ofValue, left, ofRest, gone := 0, 0, 0, 0
					for y := 48 + i*44 - 30; y < 48+i*44+12; y++ {
						for x := range w {
							kept := !differ(out, m, x, y)
							switch {
							case differ(m, bare, x, y):
								ofValue++
								if kept {
									left++
								}
							case differ(m, none, x, y):
								ofRest++
								if !kept {
									gone++
								}
							}
						}
					}
					if left*50 > ofValue {
						t.Errorf("%q: %d of its value's %d pixels are still there", l, left, ofValue)
					}
					if gone*5 > ofRest {
						t.Errorf("%q: %d of the %d pixels beside its value are gone", l, gone, ofRest)
					}
				}
			})
		}
	}
}

// exifOf is EXIF data that says orientation o, big-endian or not.
func exifOf(o int, big bool) []byte {
	b, order := []byte("II*\x00"), binary.AppendByteOrder(binary.LittleEndian)
	if big {
		b, order = []byte("MM\x00*"), binary.BigEndian
	}
	b = order.AppendUint32(b, 8) // its first directory's place
	b = order.AppendUint16(b, 2) // of two entries
	b = order.AppendUint16(b, 0x010f)
	b = order.AppendUint16(b, 2)
	b = order.AppendUint32(b, 4)
	b = append(b, "cam\x00"...)
	b = order.AppendUint16(b, 0x0112)
	b = order.AppendUint16(b, 3)
	b = order.AppendUint32(b, 1)
	b = order.AppendUint16(b, uint16(o))
	b = append(b, 0, 0)
	return order.AppendUint32(b, 0)
}

// withEXIF is the image b, a JPEG or a PNG, with x as its EXIF data.
func withEXIF(b, x []byte, format string) []byte {
	if format == "jpeg" {
		seg := append([]byte("Exif\x00\x00"), x...)
		app := binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(seg)+2))
		return bytes.Join([][]byte{b[:2], app, seg, b[2:]}, nil)
	}
	c := append([]byte("eXIf"), x...)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(x)))
	chunk = binary.BigEndian.AppendUint32(append(chunk, c...), crc32.ChecksumIEEE(c))
	const ihdr = 8 + 8 + 13 + 4
	return bytes.Join([][]byte{b[:ihdr], chunk, b[ihdr:]}, nil)
}

// shownEye reads the lines it is given, and keeps the image it was shown.
type shownEye struct {
	lines []Line
	shown *image.RGBA
}

func (*shownEye) Name() string { return "shown" }
func (e *shownEye) Read(m *image.RGBA) ([]Line, error) {
	e.shown = image.NewRGBA(m.Rect)
	draw.Draw(e.shown, m.Rect, m, m.Rect.Min, draw.Src)
	return e.lines, nil
}

// A phone stores a photo as its sensor lies and says in EXIF data how it is
// meant to be seen. It was read as it is stored, where a reader finds
// little, and went out without that data once something in it was covered.
func TestMaskSeesAPhotoAsItIsMeant(t *testing.T) {
	const w, h = 480, 120
	blue := color.RGBA{0x20, 0x40, 0xe0, 0xff}
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
	corner := image.Rect(16, 88, 48, 104) // under the line, at the left
	draw.Draw(m, corner, image.NewUniform(blue), image.Point{}, draw.Src)
	isBlue := func(c color.Color) bool {
		r, g, b, _ := c.RGBA()
		return r < 0x6000 && g < 0x7000 && b > 0xb000
	}
	for _, format := range []string{"jpeg", "png"} {
		for _, big := range []bool{false, true} {
			for o := 1; o <= 8; o++ {
				raw, err := base64.StdEncoding.DecodeString(encode(t, format, stored(m, o)))
				if err != nil {
					t.Fatal(err)
				}
				raw = withEXIF(raw, exifOf(o, big), format)
				e := &shownEye{lines: []Line{words(40, "contact:", fakeMail)}}
				restore := SetEngine(e)
				purge()
				res := Mask("image/"+format, base64.StdEncoding.EncodeToString(raw), both)
				restore()
				if res.Unread != nil || len(res.Hits) != 1 {
					t.Fatalf("%s, orientation %d: %d values found, unread %v", format, o, len(res.Hits), res.Unread)
				}
				if e.shown.Rect != m.Rect || !isBlue(e.shown.At(32, 96)) {
					t.Errorf("%s, orientation %d: the reader was shown it %v, not as it is meant", format, o, e.shown.Rect)
					continue
				}
				out := decoded64(t, res.Data)
				if out.Bounds() != m.Rect || !isBlue(out.At(32, 96)) || !paintedOver(out, e.lines[0][1].Box) || !untouched(out, e.lines[0][0].Box.Inset(2)) {
					t.Errorf("%s, orientation %d: it went out %v, not as it is meant with the value covered", format, o, out.Bounds())
				}
				if b, _ := base64.StdEncoding.DecodeString(res.Data); bytes.Contains(b, exifOf(o, big)) {
					t.Errorf("%s, orientation %d: it still says to be turned", format, o)
				}
			}
		}
	}
}

// One with nothing in it to cover goes as it came, EXIF data and all.
func TestMaskLeavesAPhotoWithNothingInIt(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 64, 32)), nil); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(withEXIF(b.Bytes(), exifOf(6, true), "jpeg"))
	defer SetEngine(&shownEye{lines: []Line{words(4, "Build", "passed")}})()
	purge()
	if res := Mask("image/jpeg", data, both); res.Unread != nil || len(res.Hits) != 0 || res.Data != data {
		t.Errorf("%d values found, unread %v, its bytes the same: %v", len(res.Hits), res.Unread, res.Data == data)
	}
}
