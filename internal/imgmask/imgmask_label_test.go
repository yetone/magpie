package imgmask

import (
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/yetone/magpie/internal/redact"
)

// The ssh login card rigentei on X sent through magpie: a password at a
// screenshot's own size, shorter than its placeholder.
const fakePassword = "Xk9#mPq2v7"

var sshCard = []string{"Protocol: SSH", "Host: 192.168.31.192", "User: root", "Password: " + fakePassword}

// card is sshCard's lines drawn at size px in Go Regular, dark on light
// as a login card is, as base64 PNG, and each word's box as a reader
// that tells words tells them.
func card(t testing.TB, size float64, lines ...string) (string, []Line) {
	t.Helper()
	ft, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	mt := face.Metrics()
	step := int(size * 2)
	m := image.NewRGBA(image.Rect(0, 0, 360, step*len(lines)+step/2))
	draw.Draw(m, m.Rect, image.NewUniform(color.RGBA{250, 250, 247, 255}), image.Point{}, draw.Src)
	d := font.Drawer{Dst: m, Src: image.NewUniform(color.RGBA{30, 30, 30, 255}), Face: face}
	var out []Line
	for i, l := range lines {
		y := step * (i + 1)
		x := fixed.I(16)
		var line Line
		for j, w := range strings.Split(l, " ") {
			if j > 0 {
				x += font.MeasureString(face, " ")
			}
			d.Dot = fixed.Point26_6{X: x, Y: fixed.I(y)}
			d.DrawString(w)
			end := x + font.MeasureString(face, w)
			line = append(line, Word{Text: w, Space: j > 0, Box: image.Rect(x.Floor(), y-mt.Ascent.Ceil(), end.Ceil(), y+mt.Descent.Ceil())})
			x = end
		}
		out = append(out, line)
	}
	return encode(t, "png", m), out
}

// A value shorter than its placeholder, a password at 13 to 16px, has
// its box widened over the blank after it for its placeholder, drawn at
// minLabel at least, and the words before it left; with words right up
// to it on both sides, it is covered as before and nothing beside it is.
// Before, every such box went plain: the placeholder fitted its width
// only below minLabel.
func TestMaskDrawsAShortValuesPlaceholder(t *testing.T) {
	f := &fake{}
	t.Cleanup(SetEngine(f))
	for _, size := range []float64{13, 14, 16} {
		purge()
		data, lines := card(t, size, sshCard...)
		f.lines = lines
		r := Mask("image/png", data, both)
		var ph string
		for _, h := range r.Hits {
			if h.Len == len(fakePassword) {
				ph = h.Placeholder
			}
		}
		if ph == "" {
			t.Fatalf("%vpx: no password in %+v", size, r.Hits)
		}
		m, was := decoded64(t, r.Data), decoded64(t, data)
		pw, name := lines[3][1].Box, lines[3][0].Box
		if !paintedOver(m, pw) {
			t.Errorf("%vpx: the password isn't covered", size)
		}
		if !same(m, was, name) || !same(m, was, lines[2][0].Box.Union(lines[2][1].Box)) {
			t.Errorf("%vpx: the words beside it were covered", size)
		}
		// the placeholder's letters, at minLabel at least: as wide as the
		// placeholder is in Go Mono Bold at 9px (each letter 0.6 of its
		// size), but for the sides of its first and last letter
		at9 := minLabel * 0.6 * float64(len(ph))
		lo, hi := lightSpan(m, pw.Min.Y, pw.Max.Y)
		if float64(hi-lo) < at9*0.9 {
			t.Errorf("%vpx: the placeholder drawn %d px wide (from %d), at minLabel it is %.0f", size, max(0, hi-lo), lo, at9)
		}
		if got := redact.Restore("ssh root@host, password "+ph, false); got != "ssh root@host, password "+fakePassword {
			t.Errorf("%vpx: a reply naming it comes back as %q", size, got)
		}
	}
	// words right up to it on both sides: covered, nothing beside it
	purge()
	data, lines := card(t, 14, "Password: "+fakePassword+" Port: 22")
	f.lines = lines
	r := Mask("image/png", data, both)
	if len(r.Hits) == 0 {
		t.Fatal("no password found")
	}
	m, was := decoded64(t, r.Data), decoded64(t, data)
	if !paintedOver(m, lines[0][1].Box) {
		t.Error("the password isn't covered")
	}
	for _, i := range []int{0, 2, 3} {
		if b := lines[0][i].Box; !same(m, was, b.Inset(1)) {
			t.Errorf("%q was covered", lines[0][i].Text)
		}
	}
}

// A password on the card that starts with $, % or * is covered with its
// sign and comes back with it; a variable there is left. Before, the $ of
// $k9#mPq2v1 was left beside the placeholder and the reply's password came
// back without it.
func TestMaskSignedPasswordOnACard(t *testing.T) {
	f := &fake{}
	t.Cleanup(SetEngine(f))
	for _, pass := range []string{"$k9#mPq2v1", "%Tr0ub4dor", "*Lk2!pQ9", "{k9#mPq2v1"} {
		purge()
		data, lines := card(t, 14, append(sshCard[:3:3], "Password: "+pass)...)
		f.lines = lines
		r := Mask("image/png", data, both)
		var ph string
		for _, h := range r.Hits {
			if h.Len == len(pass) {
				ph = h.Placeholder
			}
		}
		if ph == "" {
			t.Errorf("%s: not masked whole: %+v", pass, r.Hits)
			continue
		}
		m, was := decoded64(t, r.Data), decoded64(t, data)
		if !paintedOver(m, lines[3][1].Box) || !same(m, was, lines[3][0].Box) {
			t.Errorf("%s: want it covered and its label left", pass)
		}
		if got := redact.Restore("sshpass -p '"+ph+"' ssh root@h", false); got != "sshpass -p '"+pass+"' ssh root@h" {
			t.Errorf("%s: a reply naming it comes back as %q", pass, got)
		}
	}
	for _, v := range []string{"$DB_PASS2", "${DB_PASS2}", "%PASS2%", "<password2>", "********"} {
		purge()
		data, lines := card(t, 14, "Password: "+v)
		f.lines = lines
		if r := Mask("image/png", data, both); len(r.Hits) != 0 {
			t.Errorf("%s: masked: %+v", v, r.Hits)
		}
	}
}

// lightSpan is the leftmost and rightmost x, in m's rows from y0 to y1,
// of a pixel of pure white, which a placeholder's letters are drawn in
// and the card's paper isn't: where the placeholder is.
func lightSpan(m image.Image, y0, y1 int) (lo, hi int) {
	b := m.Bounds()
	lo, hi = b.Max.X, b.Min.X
	for y := y0; y < y1; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, g, bl, _ := m.At(x, y).RGBA(); r == 0xffff && g == 0xffff && bl == 0xffff {
				lo, hi = min(lo, x), max(hi, x+1)
			}
		}
	}
	return lo, hi
}

// same says r is in m as it was in was: nothing painted over it.
func same(m, was image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			r1, g1, b1, _ := m.At(x, y).RGBA()
			r2, g2, b2, _ := was.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 {
				return false
			}
		}
	}
	return true
}

// readSuffixes are the ends of placeholders that Vision, on macOS 26 and
// 27, and PP-OCRv6 each read whole on sshCard at 14 and 16px. A process
// makes its own for a value, and Vision on macOS 26 reads some 1 in 13
// short at 16px (jggzsnfn as "Ejgnfn"), so a test that reads whichever it
// was dealt fails now and then with nothing changed (#10652).
var readSuffixes = []string{
	"f6gbnnv5", "vfsrmzau", "mx5d5ods", "hac5lozf", "kg6alz3s", "xyhyd5wg",
	"xagr72kw", "amyxmi4y", "ox3zq5a4", "sbpv7cst", "nj5edsid", "ca3vzofa",
}

// On each real reader, the card drawn at a screenshot's size goes with
// the password covered and its placeholder read in the box, the rest of
// the card read as it was. Its colon isn't among that: the box is widened
// half over it.
func TestMaskShortValueRealReaders(t *testing.T) {
	for _, e := range realReaders(t) {
		t.Run(e.Name(), func(t *testing.T) {
			useReader(t, e)
			for _, size := range []float64{14, 16} {
				purge()
				data, _ := card(t, size, sshCard...)
				lines, img, err := readOnce(e, data)
				if err != nil {
					t.Fatal(err)
				}
				before, pos := textOf(lines)
				if !strings.Contains(alike(before), alike(fakePassword)) {
					t.Skipf("%s doesn't read the password at %vpx:\n%s", e.Name(), size, before)
				}
				var ps []patch
				for _, p := range redact.Drawn(before, both) {
					if p.Hit.Len == len(fakePassword) {
						ps = append(ps, patchesOf(lines, pos, before, p)...)
					}
				}
				if len(ps) != 1 {
					t.Fatalf("%vpx: the password is in %d boxes in\n%s", size, len(ps), before)
				}
				drawn := func(ph string) string {
					ps[0].label = ph
					_, out, err := cover(img, ps)
					if err != nil {
						t.Fatal(err)
					}
					return base64.StdEncoding.EncodeToString(out)
				}

				// what Mask sends is that card with its own placeholder in it
				r := Mask("image/png", data, both)
				if r.Unread != nil {
					t.Fatal(r.Unread)
				}
				var ph string
				for _, h := range r.Hits {
					if h.Len == len(fakePassword) {
						ph = h.Placeholder
					}
				}
				if ph == "" {
					t.Fatalf("%vpx: no password in %+v from\n%s", size, r.Hits, before)
				}
				if r.Data != drawn(ph) {
					t.Errorf("%vpx: Mask's image isn't the card with %s drawn in the password's box", size, ph)
				}

				for _, suffix := range readSuffixes {
					ph := "{{SECRET_" + suffix + "}}"
					after, _ := readText(t, e, decoded64(t, drawn(ph)))
					if near(alike(after), alike(strings.Trim(ph, "{}"))) > 2 {
						t.Errorf("%vpx: %s isn't read in the masked image:\n%s", size, ph, after)
					}
					for _, v := range []string{"Xk9", "mPq2"} {
						if strings.Contains(after, v) {
							t.Errorf("%vpx, %s: %q is read in the masked image:\n%s", size, ph, v, after)
						}
					}
					for _, v := range []string{"Password", "User", "root", "Protocol"} {
						if !strings.Contains(after, v) {
							t.Errorf("%vpx, %s: %q isn't read any more:\n%s", size, ph, v, after)
						}
					}
				}
			}
		})
	}
}
