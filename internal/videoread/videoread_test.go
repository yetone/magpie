package videoread

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// The clips in testdata are ffmpeg's own test pictures. In even.mp4 (10
// frames a second, 8 seconds) and uneven.mp4 (frame k comes on at 0.02·k²
// seconds) frame k has a white bar 4k pixels wide, so a picture says which
// frame it is; even.mp4 is silent but for a tone from 2 to 3 seconds, and
// late.mp4's sound track begins, with its tone, at 1.5. still.mp4 is a
// screen on which little happens: its clock goes from 12:04 to 12:05, in
// letters 6 pixels high as they are read, at 3 seconds, and a caret 2 pixels
// wide comes on at 5.

// eachDecoder runs f with every decoder this machine has, each by itself:
// macOS's own, and ffmpeg where it is installed.
func eachDecoder(t *testing.T, f func(t *testing.T, decode maker)) {
	if runtime.GOOS == "darwin" {
		t.Run("avfoundation", func(t *testing.T) { f(t, systemDecoders[0]) })
	}
	t.Run("ffmpeg", func(t *testing.T) { needFFmpeg(t); f(t, newFFmpeg) })
}

func needFFmpeg(t *testing.T) {
	t.Helper()
	if proc.FindTool("ffmpeg") == "" || proc.FindTool("ffprobe") == "" {
		t.Skip("SKIPPED: no ffmpeg and ffprobe on this machine, so ffmpeg's side is not tested here")
	}
}

func clip(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func num(v float64) *float64 { return &v }

func mustRead(t *testing.T, path string, ask Ask, decoders ...maker) *Clip {
	t.Helper()
	c, err := readWith(t.Context(), path, ask, decoders...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// bar is the frame a picture of even.mp4 or uneven.mp4 is.
func bar(t *testing.T, f Frame) int {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(f.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	b, white := img.Bounds(), 0
	for x := b.Min.X; x < b.Max.X; x++ {
		if r, _, _, _ := img.At(x, b.Dy()/2).RGBA(); r > 0x7fff {
			white++
		}
	}
	return int(math.Round(float64(white) / 4 * 320 / float64(b.Dx())))
}

func TestFramesAreTheOnesOnScreen(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		for _, x := range []struct {
			ask  Ask
			want []int
		}{
			{Ask{}, []int{0, 10, 20, 30, 40, 50, 60, 70}},
			{Ask{Start: num(1), End: num(2), FPS: num(5)}, []int{10, 12, 14, 16, 18}},
			{Ask{Start: num(4.35), End: num(4.65), FPS: num(10)}, []int{43, 44, 45}},
			{Ask{Start: num(7.95), End: num(100)}, []int{79}},
			// far apart, so each is sought by itself
			{Ask{Start: num(0.5), FPS: num(1 / 5.5)}, []int{5, 60}},
		} {
			c := mustRead(t, clip(t, "even.mp4"), x.ask, decode)
			if c.Duration != 8 || c.Width != 320 || c.Height != 180 || !c.HasSound || c.Cut != Whole || c.Missing+c.Repeated > 0 {
				t.Errorf("read as %+v", *c)
			}
			var got []int
			for _, f := range c.Frames {
				got = append(got, bar(t, f))
				if want := float64(bar(t, f)) / 10; math.Abs(f.At-want) > 0.001 {
					t.Errorf("frame %d is said to come on at %f", bar(t, f), f.At)
				}
			}
			if len(got) != len(x.want) {
				t.Fatalf("frames %v, want %v", got, x.want)
			}
			for i := range got {
				if got[i] != x.want[i] {
					t.Fatalf("frames %v, want %v", got, x.want)
				}
			}
		}
	})
}

// A screen recording has a frame when something changed: the one on screen
// is given with its own time, once, however many times fall on it.
func TestUnevenFramesKeepTheirTimes(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		c := mustRead(t, clip(t, "uneven.mp4"), Ask{Start: num(2.1), End: num(7.1), FPS: num(5)}, decode)
		want, last := []int{}, -1
		for i := range 25 {
			k := int(math.Sqrt((2.1+float64(i)/5)/0.02) + 1e-9)
			if k != last {
				want, last = append(want, k), k
			}
		}
		if len(c.Frames) != len(want) || c.Repeated != 25-len(want) {
			t.Fatalf("%d frames, %d repeated; want %d and %d", len(c.Frames), c.Repeated, len(want), 25-len(want))
		}
		for i, f := range c.Frames {
			if bar(t, f) != want[i] || math.Abs(f.At-0.02*float64(want[i]*want[i])) > 0.001 {
				t.Errorf("frame %d at %f, want %d at %f", bar(t, f), f.At, want[i], 0.02*float64(want[i]*want[i]))
			}
		}
	})
}

// On a screen that stands still each picture is given once and says until
// when, though the video's compression makes no two of its frames alike; and
// the smallest thing that changes on it is a new picture.
func TestSmallChangeIsNeverLeftOut(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		c := mustRead(t, clip(t, "still.mp4"), Ask{FPS: num(4)}, decode)
		// how often the noise is over what still allows is the decoder's: such
		// a picture is given again, but never kept over a change
		var got [][2]float64
		begins := map[float64]bool{}
		for _, f := range c.Frames {
			got, begins[f.At] = append(got, [2]float64{f.At, f.Still}), true
		}
		over := slices.ContainsFunc(got, func(p [2]float64) bool { return p[0] < 3 && p[1] >= 3 || p[0] < 5 && p[1] >= 5 })
		if !begins[3] || !begins[5] || over || c.Repeated < 16 || len(c.Frames)+c.Repeated != 32 {
			t.Fatalf("pictures at and until %v, %d repeated; want new ones at 3 and 5, and most of the 32 left out", got, c.Repeated)
		}
		alike := 0
		all := mustRead(t, clip(t, "still.mp4"), Ask{Start: num(1), End: num(1.1), FPS: num(10)}, decode)
		for at := 1.5; at < 3; at += 0.5 {
			if one := mustRead(t, clip(t, "still.mp4"), Ask{Start: num(at), End: num(at + 0.1), FPS: num(10)}, decode); bytes.Equal(one.Frames[0].JPEG, all.Frames[0].JPEG) {
				alike++
			}
		}
		if alike == 3 {
			t.Error("the clip's frames are the same bytes: it has no noise to tell from a change")
		}
	})
}

// One block of one component is enough for another picture, wherever it is,
// at an edge that isn't a whole block too; noise all over isn't.
func TestStill(t *testing.T) {
	pic := func(w, h int, noise int, set func(*image.YCbCr)) []plane {
		m := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
		for i := range m.Y {
			m.Y[i] = byte(120 + noise*(i%2*2-1))
		}
		for i := range m.Cb {
			m.Cb[i], m.Cr[i] = 128, 128
		}
		if set != nil {
			set(m)
		}
		return split(m)
	}
	block := func(plane func(*image.YCbCr) ([]byte, int), x, y, n int, by byte) func(*image.YCbCr) {
		return func(m *image.YCbCr) {
			pix, stride := plane(m)
			for r := y; r < y+n; r++ {
				for c := x; c < x+n; c++ {
					pix[r*stride+c] += by
				}
			}
		}
	}
	y := func(m *image.YCbCr) ([]byte, int) { return m.Y, m.YStride }
	cr := func(m *image.YCbCr) ([]byte, int) { return m.Cr, m.CStride }
	plain := pic(50, 30, 0, nil)
	for name, c := range map[string]struct {
		other []plane
		same  bool
	}{
		"itself":               {plain, true},
		"noise all over":       {pic(50, 30, 4, nil), true},
		"a block":              {pic(50, 30, 0, block(y, 20, 12, 4, 6)), false},
		"the last corner":      {pic(50, 30, 0, block(y, 47, 27, 3, 40)), false},
		"a block's colour":     {pic(50, 30, 0, block(cr, 8, 4, 4, 5)), false},
		"another size":         {pic(50, 32, 0, nil), false},
		"one not decodable":    {planes([]byte("no JPEG")), false},
		"smaller than a block": {pic(3, 2, 0, nil), false},
	} {
		if got := still(plain, c.other); got != c.same {
			t.Errorf("%s: the same %v, want %v", name, got, c.same)
		}
	}
	if small := pic(3, 2, 0, nil); !still(small, small) || still(small, pic(3, 2, 0, block(y, 0, 0, 1, 90))) {
		t.Error("a picture smaller than a block")
	}
	if none := planes(nil); still(none, none) {
		t.Error("two that can't be decoded are the same")
	}
}

func TestPictureIsTurnedAndMadeSmaller(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		for name, want := range map[string][4]int{"turned.mp4": {90, 160, 90, 160}, "large.mp4": {1600, 900, 768, 432}} {
			c := mustRead(t, clip(t, name), Ask{}, decode)
			got, err := jpeg.DecodeConfig(bytes.NewReader(c.Frames[0].JPEG))
			if err != nil {
				t.Fatal(err)
			}
			have := [4]int{c.Width, c.Height, got.Width, got.Height}
			if d := want[3] - have[3]; d == 1 { // macOS rounds down
				have[3]++
			}
			if have != want {
				t.Errorf("%s: %v, want %v", name, have, want)
			}
			if c.HasSound || c.WAV != nil {
				t.Errorf("%s has no sound, and some was given", name)
			}
		}
	})
}

// hdr.mp4 is sdr.mp4's colour bars as HLG in BT.2020. Read without
// converting them, its pure colours come out with the others mixed in.
func TestHDRIsNotWashedOut(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		for _, name := range []string{"sdr.mp4", "hdr.mp4"} {
			c := mustRead(t, clip(t, name), Ask{}, decode)
			if c.Washed {
				t.Skip("SKIPPED: this ffmpeg can't convert HDR, and the answer says so")
			}
			img, err := jpeg.Decode(bytes.NewReader(c.Frames[0].JPEG))
			if err != nil {
				t.Fatal(err)
			}
			at := func(column int) [3]uint32 { // of the seven bars
				r, g, b, _ := img.At(320*(2*column+1)/14, 60).RGBA()
				return [3]uint32{r >> 8, g >> 8, b >> 8}
			}
			red, blue, green := at(5), at(6), at(3)
			if red[0] < 80 || red[1] > 30 || green[1] < 80 || green[0] > 40 || blue[2] < 80 || blue[0] > 40 {
				t.Errorf("%s: red %v, blue %v, green %v", name, red, blue, green)
			}
		}
	})
}

// loud is whether the sound from second a to b is a tone all along.
func loud(t *testing.T, wav []byte, a, b float64) (some, all bool) {
	t.Helper()
	pcm, all := wav[wavHeader:], true
	for at := a; at < b-0.0199; at += 0.02 {
		peak := 0
		for i := int(at*soundRate) * 2; i < int((at+0.02)*soundRate)*2 && i+1 < len(pcm); i += 2 {
			peak = max(peak, int(math.Abs(float64(int16(binary.LittleEndian.Uint16(pcm[i:]))))))
		}
		some, all = some || peak > 2000, all && peak > 2000
	}
	return some, all
}

func TestSoundIsTheRangesOwn(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		for _, x := range []struct {
			name       string
			start, end float64
			on, off    float64 // the tone, in the sound given
		}{
			{"even.mp4", 0, 8, 2, 3},
			{"even.mp4", 1.25, 3.5, 0.75, 1.75},
			{"late.mp4", 0, 4, 1.5, 2.5}, // as late as it is in the video
			{"late.mp4", 1, 3, 0.5, 1.5},
		} {
			c := mustRead(t, clip(t, x.name), Ask{Start: num(x.start), End: num(x.end)}, decode)
			if c.SoundLost != "" {
				t.Fatalf("%s: %s", x.name, c.SoundLost)
			}
			w := c.WAV
			if string(w[:4]) != "RIFF" || string(w[8:16]) != "WAVEfmt " || binary.LittleEndian.Uint32(w[24:]) != soundRate || int(binary.LittleEndian.Uint32(w[40:])) != len(w)-wavHeader {
				t.Fatalf("not a WAV file as it should be: % x", w[:wavHeader])
			}
			if some, _ := loud(t, w, 0, x.on-0.06); some {
				t.Errorf("%s from %.2f: a tone before %.2f", x.name, x.start, x.on)
			}
			if _, all := loud(t, w, x.on+0.06, x.off-0.06); !all {
				t.Errorf("%s from %.2f: no tone from %.2f to %.2f", x.name, x.start, x.on, x.off)
			}
			if x.name == "even.mp4" {
				if some, _ := loud(t, w, x.off+0.06, x.end-x.start); some || math.Abs(c.SoundTo-x.end) > 0.03 {
					t.Errorf("%s from %.2f: a tone after %.2f, or it ends at %f", x.name, x.start, x.off, c.SoundTo)
				}
			}
		}
	})
}

func TestWebM(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		for _, name := range []string{"clip.webm", "live.webm"} { // live.webm doesn't say how long it is
			c, err := readWith(t.Context(), clip(t, name), Ask{End: num(3), FPS: num(2)}, decode)
			if strings.HasSuffix(t.Name(), "avfoundation") {
				if err != errKind {
					t.Errorf("%s: %v", name, err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(c.Duration-3) > 0.1 || len(c.Frames) != 6 || bar(t, c.Frames[5]) != 25 && bar(t, c.Frames[5]) != 24 || c.WAV == nil {
				t.Errorf("%s: %.3f s, %d frames, the last is %d, %d bytes of sound", name, c.Duration, len(c.Frames), bar(t, c.Frames[len(c.Frames)-1]), len(c.WAV))
			}
		}
	})
}

// A name goes to the decoder as it is, and nothing in it runs.
func TestAnyName(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		dir := t.TempDir()
		name := `it's $(touch x) %d é.mp4`
		if runtime.GOOS != "windows" {
			name = `-i "` + "`touch x`; \n" + name
		}
		p := filepath.Join(dir, name)
		copyFile(t, clip(t, "turned.mp4"), p)
		if c := mustRead(t, p, Ask{}, decode); c.Width != 90 {
			t.Errorf("read as %dx%d", c.Width, c.Height)
		}
		if all, _ := os.ReadDir(dir); len(all) != 1 {
			t.Errorf("the folder has %d files now", len(all))
		}
	})
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err == nil {
		err = os.WriteFile(to, b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// What was checked is what is decoded: a file moved into its place once it
// is open is never read.
func TestSwappedFileIsNotRead(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		dir := t.TempDir()
		p, other := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "b.mp4")
		copyFile(t, clip(t, "even.mp4"), p)
		copyFile(t, clip(t, "turned.mp4"), other)
		c, err := readWith(t.Context(), p, Ask{}, func(s *source) (decoder, error) {
			if err := os.Rename(other, p); err != nil && runtime.GOOS != "windows" {
				t.Fatal(err)
			}
			return decode(s)
		})
		if err != nil && !errors.Is(err, errReplaced) {
			t.Error(err)
		}
		if err == nil && c.Width != 320 {
			t.Errorf("the file put in its place was read: %dx%d", c.Width, c.Height)
		}
	})
}

// outside is a QuickTime movie whose pictures and sound are in another file,
// named by a URL or by a Mac alias, the one ffmpeg knows: turned.mp4 with
// its own media blanked.
func outside(t *testing.T, media string, alias bool) string {
	t.Helper()
	b, err := os.ReadFile(clip(t, "turned.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	kindOf, ref := "url ", append(make([]byte, 4), "file://"+filepath.ToSlash(media)+"\x00"...) // flags: not in this file
	if alias {
		path := filepath.ToSlash(media)
		path += strings.Repeat("\x00", len(path)%2)
		kindOf, ref = "alis", make([]byte, 154) // the volume, the name and the dates, all blank
		ref = binary.BigEndian.AppendUint16(ref, 2)
		ref = binary.BigEndian.AppendUint16(ref, uint16(len(path)))
		ref = append(append(ref, path...), 0xff, 0xff, 0, 0)
	}
	var grow func(b []byte) []byte
	grow = func(b []byte) []byte {
		var out []byte
		for len(b) >= 8 {
			n := int(binary.BigEndian.Uint32(b))
			kind, body := string(b[4:8]), bytes.Clone(b[8:n])
			switch kind {
			case "moov", "trak", "mdia", "minf", "dinf":
				body = grow(body)
			case "dref":
				body = append(body[:8:8], grow(body[8:])...)
			case "url ":
				kind, body = kindOf, ref
			case "mdat":
				clear(body)
			}
			out = binary.BigEndian.AppendUint32(out, uint32(8+len(body)))
			out = append(append(out, kind...), body...)
			b = b[n:]
		}
		return out
	}
	p := filepath.Join(t.TempDir(), "outside.mov")
	if err := os.WriteFile(p, grow(b), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVideoOpensNoOtherFile(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		media := filepath.Join(t.TempDir(), "media.mp4")
		copyFile(t, clip(t, "turned.mp4"), media)
		for _, alias := range []bool{false, true} {
			c, err := readWith(t.Context(), outside(t, media, alias), Ask{End: num(0.5), FPS: num(10)}, decode)
			if err != nil {
				continue
			}
			// ffmpeg decodes the blanks it finds in the file itself
			for _, f := range c.Frames {
				if hasWhite(t, f.JPEG) {
					t.Fatalf("a picture of the other file was read (alias %v)", alias)
				}
			}
		}
	})
}

func hasWhite(t *testing.T, b []byte) bool {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if r, g, bl, _ := img.At(x, y).RGBA(); r > 0xc000 && g > 0xc000 && bl > 0xc000 {
				return true
			}
		}
	}
	return false
}

func TestNothingIsLeftBehind(t *testing.T) {
	eachDecoder(t, func(t *testing.T, decode maker) {
		tmp := t.TempDir()
		t.Setenv("TMPDIR", tmp)
		t.Setenv("TMP", tmp)
		mustRead(t, clip(t, "even.mp4"), Ask{}, decode)
		if _, err := readWith(t.Context(), clip(t, "even.mp4"), Ask{Start: num(9)}, decode); err == nil {
			t.Error("a range past the end was read")
		}
		if left, _ := filepath.Glob(filepath.Join(tmp, "magpie-video-*")); len(left) > 0 {
			t.Errorf("left behind: %v", left)
		}
	})
}

func TestNotAVideo(t *testing.T) {
	dir := t.TempDir()
	never := func(*source) (decoder, error) {
		t.Error("a decoder was started")
		return nil, errors.New("no")
	}
	ftyp := func(brand string) string { return "\x00\x00\x00\x18ftyp" + brand + "\x00\x00\x00\x00mif1heic" }
	for name, body := range map[string]string{
		"empty.mp4":    "",
		"text.mp4":     strings.Repeat("just words. ", 40),
		"moov.txt":     "The moov box is an MP4's index, and mdat its data.",
		"list.mp4":     "#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\nfile:///etc/passwd\n",
		"concat.mp4":   "ffconcat version 1.0\nfile /etc/passwd\n",
		"sdp.mp4":      "v=0\no=- 0 0 IN IP4 127.0.0.1\nm=video 5004 RTP/AVP 96\n",
		"picture.mp4":  "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 64),
		"picture.heic": ftyp("heic"),
		"picture.avif": ftyp("avif"),
		"sound.wav":    string(wav(make([]byte, 64))),
		"other.ebml":   "\x1a\x45\xdf\xa3\x8b\x42\x82\x88notvideo" + strings.Repeat("\x00", 32),
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readWith(t.Context(), p, Ask{}, never); err == nil || !strings.Contains(err.Error(), "not a video") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for path, want := range map[string]string{
		dir:                                   "folder",
		filepath.Join(dir, "none.mp4"):        "none.mp4 on the computer magpie runs on",
		filepath.Join("testdata", "even.mp4"): "absolute",
	} {
		if _, err := readWith(t.Context(), path, Ask{}, never); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	for want, head := range map[Kind]string{
		mp4:       "\x00\x00\x00\x20ftypisom",
		quickTime: "\x00\x00\x00\x14ftypqt  ",
		avi:       "RIFF\x00\x10\x00\x00AVI LIST",
		matroska:  "\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x84webm",
	} {
		if got := sniff([]byte(head)); got != want {
			t.Errorf("%q is taken for %d, want %d", head, got, want)
		}
	}
	if got := sniff([]byte("\x00\x00\x00\x08wide\x00\x01\x00\x00mdat")); got != quickTime {
		t.Errorf("a QuickTime file with no ftyp is taken for %d", got)
	}
}

func TestAskIsChecked(t *testing.T) {
	never := func(*source) (decoder, error) { return &fake{info: info{duration: 8, width: 2, height: 2}}, nil }
	for want, ask := range map[string]Ask{
		"negative":     {Start: num(-1)},
		"after start":  {Start: num(3), End: num(3)},
		"fps has":      {FPS: num(0)},
		"at most 240":  {FPS: num(241)},
		"past the end": {Start: num(8)},
	} {
		if _, err := readWith(t.Context(), clip(t, "even.mp4"), ask, never); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	for want, i := range map[string]info{
		"9000x9000": {duration: 8, width: 9000, height: 9000},
		"no length": {width: 2, height: 2},
	} {
		if _, err := readWith(t.Context(), clip(t, "even.mp4"), Ask{}, func(*source) (decoder, error) { return &fake{info: i}, nil }); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// fake is a decoder of a video there is none of.
type fake struct {
	info
	size  int          // each frame's bytes
	bad   map[int]bool // the frames that don't decode
	mute  error
	not   error // probe's answer
	dark  error // frames'
	asked []float64
	heard [2]float64
}

func (f *fake) probe(context.Context) (info, error) { return f.info, f.not }

func (f *fake) frames(_ context.Context, times []float64) ([]Frame, error) {
	f.asked = times
	got := make([]Frame, len(times))
	for i, t := range times {
		if got[i].At = t; !f.bad[i] {
			got[i].JPEG = make([]byte, max(1, f.size))
		}
	}
	return got, f.dark
}

func (f *fake) sound(_ context.Context, from, length float64) ([]byte, error) {
	f.heard = [2]float64{from, length}
	return make([]byte, int(length*soundRate)*2), f.mute
}

func (f *fake) read(t *testing.T, ask Ask) *Clip {
	t.Helper()
	f.width, f.height = 2, 2
	return mustRead(t, clip(t, "even.mp4"), ask, func(*source) (decoder, error) { return f, nil })
}

func TestAtMostSoManyFrames(t *testing.T) {
	long := func() *fake { return &fake{info: info{duration: 600, sound: true}} }
	// a rate that was asked for is kept, and the range cut
	f := long()
	c := f.read(t, Ask{Start: num(100), FPS: num(4)})
	if len(c.Frames) != MaxFrames || c.Cut != CutFrames || c.Got != (Range{100, 108, 4}) || c.Asked != (Range{100, 600, 4}) || f.heard != [2]float64{100, 8} || c.SoundTo != 108 {
		t.Errorf("%d frames, cut %d, got %v of %v, sound %v to %v", len(c.Frames), c.Cut, c.Got, c.Asked, f.heard, c.SoundTo)
	}
	// with none, they are spread over all of it
	f = long()
	c = f.read(t, Ask{})
	if len(c.Frames) != MaxFrames || c.Cut != Whole || c.Got.To != 600 || f.asked[31] != 31*600.0/32 {
		t.Errorf("%d frames, cut %d, got %v, the last at %v", len(c.Frames), c.Cut, c.Got, f.asked[len(f.asked)-1])
	}
	// exactly as many as there may be is no cut
	if c = long().read(t, Ask{End: num(32), FPS: num(1)}); len(c.Frames) != 32 || c.Cut != Whole {
		t.Errorf("%d frames, cut %d", len(c.Frames), c.Cut)
	}
}

func TestAtMostSoMuchSound(t *testing.T) {
	f := &fake{info: info{duration: 600, sound: true}}
	c := f.read(t, Ask{Start: num(30)})
	if f.heard != [2]float64{30, MaxSound} || !c.SoundCut || c.SoundTo != 90 || len(c.WAV) != wavHeader+MaxSound*pcmSecond {
		t.Errorf("heard %v, cut %v, to %v, %d bytes", f.heard, c.SoundCut, c.SoundTo, len(c.WAV))
	}
	if c = f.read(t, Ask{End: num(60)}); c.SoundCut {
		t.Error("60 seconds is said to be cut")
	}
}

func TestAtMostSoManyBytes(t *testing.T) {
	f := &fake{info: info{duration: 32, sound: true}, size: 400_000}
	c := f.read(t, Ask{})
	size := base64.StdEncoding.EncodedLen(len(c.WAV))
	for _, x := range c.Frames {
		size += base64.StdEncoding.EncodedLen(len(x.JPEG))
	}
	if size > MaxBytes || size < MaxBytes-700_000 {
		t.Errorf("%d bytes with %d frames", size, len(c.Frames))
	}
	if n := float64(len(c.Frames)); c.Cut != CutBytes || c.Got.To != n || c.SoundTo != n {
		t.Errorf("%v frames, cut %d, got %v, sound to %v", n, c.Cut, c.Got, c.SoundTo)
	}
}

func TestWhatCouldNotBeDecodedIsSaid(t *testing.T) {
	f := &fake{info: info{duration: 8, sound: true}, bad: map[int]bool{2: true, 3: true}, mute: errors.New("no such codec")}
	if c := f.read(t, Ask{}); len(c.Frames) != 6 || c.Missing != 2 || c.WAV != nil || c.SoundLost != "no such codec" {
		t.Errorf("%d frames, %d missing, %d bytes of sound, lost %q", len(c.Frames), c.Missing, len(c.WAV), c.SoundLost)
	}
}

// The next decoder is tried on a video the first can't read, or not all of,
// and on no other failure; and what it gives is taken only when it has all
// the first had, and more.
func TestNextDecoderReadsWhatTheFirstCannot(t *testing.T) {
	eight := info{duration: 8, width: 2, height: 2, sound: true}
	first, second := func(f fake) *fake { f.info, f.size = eight, 1; return &f }, func(f fake) *fake { f.info, f.size = eight, 2; return &f }
	lost, other, two := errors.New("no such codec"), errors.New("out of memory"), map[int]bool{2: true, 3: true}
	for name, x := range map[string]struct {
		first, second *fake
		none          error // there is no second decoder
		tried         bool
		took          int // whose clip
		err           error
		noFFmpeg      bool
	}{
		"all of it":                      {first: first(fake{}), took: 1},
		"not its kind":                   {first: first(fake{not: errKind}), second: second(fake{}), tried: true, took: 2},
		"no picture":                     {first: first(fake{dark: errKind}), second: second(fake{}), tried: true, took: 2},
		"some pictures":                  {first: first(fake{bad: two}), second: second(fake{}), tried: true, took: 2},
		"no sound":                       {first: first(fake{mute: lost}), second: second(fake{}), tried: true, took: 2},
		"no more pictures":               {first: first(fake{bad: two}), second: second(fake{bad: two}), tried: true, took: 1},
		"fewer pictures":                 {first: first(fake{mute: lost}), second: second(fake{bad: two}), tried: true, took: 1},
		"more pictures and no sound":     {first: first(fake{bad: two}), second: second(fake{mute: lost}), tried: true, took: 1},
		"some, and the second fails":     {first: first(fake{bad: two}), second: second(fake{not: other}), tried: true, took: 1},
		"some, and there is no second":   {first: first(fake{bad: two}), none: errNoFFmpeg, tried: true, took: 1, noFFmpeg: true},
		"another failure":                {first: first(fake{not: other}), err: other},
		"neither its kind":               {first: first(fake{not: errKind}), second: second(fake{not: other}), tried: true, err: other},
		"not its kind, and no second":    {first: first(fake{not: errKind}), none: errNoFFmpeg, tried: true, err: errNoFFmpeg},
		"partly, neither with any sound": {first: first(fake{bad: two, mute: lost}), second: second(fake{mute: lost}), tried: true, took: 2},
	} {
		t.Run(name, func(t *testing.T) {
			var a, b *source
			c, err := readWith(t.Context(), clip(t, "even.mp4"), Ask{},
				func(s *source) (decoder, error) { a = s; return x.first, nil },
				func(s *source) (decoder, error) { b = s; return x.second, x.none })
			if err != x.err || (b != nil) != x.tried || b != nil && b != a {
				t.Fatalf("ended with %v, the second tried: %v, over the same file: %v", err, b != nil, a == b)
			}
			if err == nil && (len(c.Frames[0].JPEG) != x.took || c.NoFFmpeg != x.noFFmpeg) {
				t.Errorf("took decoder %d's, want %d's; ffmpeg said missing: %v", len(c.Frames[0].JPEG), x.took, c.NoFFmpeg)
			}
		})
	}
}

// Once the request has ended or the time is up nothing more is started, and
// what was decoded by then is kept.
func TestNextDecoderHasTheSameTime(t *testing.T) {
	for name, x := range map[string]struct {
		in   int // the decoder it ends in
		want error
	}{"first": {1, context.Canceled}, "second": {2, nil}} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			partly := &fake{info: info{duration: 8, width: 2, height: 2}, bad: map[int]bool{1: true}}
			tried := 0
			at := func(n int) maker {
				return func(*source) (decoder, error) {
					if tried = n; n == x.in {
						cancel()
						return nil, errKind
					}
					return partly, nil
				}
			}
			c, err := readWith(ctx, clip(t, "even.mp4"), Ask{}, at(1), at(2), func(*source) (decoder, error) {
				t.Error("one more was started")
				return partly, nil
			})
			if err != x.want || tried != x.in || err == nil && len(c.Frames) != 7 {
				t.Errorf("ended with %v in decoder %d", err, tried)
			}
		})
	}
}

// recoded is even.mp4 with the codec of a track named from called to.
func recoded(t *testing.T, from, to string) string {
	t.Helper()
	b, err := os.ReadFile(clip(t, "even.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range b[:len(b)-20] { // a sample table's first entry
		if string(b[i:i+4]) == "stsd" && string(b[i+16:i+20]) == from {
			copy(b[i+16:], to)
			p := filepath.Join(t.TempDir(), to+".mp4")
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	t.Fatalf("no %s in even.mp4", from)
	return ""
}

// The tracks a file says it has don't depend on who can decode them.
func TestTracksOfAFile(t *testing.T) {
	for path, want := range map[string][2]bool{
		clip(t, "even.mp4"):        {true, true},
		recoded(t, "mp4a", "zz01"): {true, true},
		clip(t, "sdr.mp4"):         {true, false},
		clip(t, "clip.webm"):       {},
	} {
		s, err := open(path)
		if err != nil {
			t.Fatal(err)
		}
		video, sound := s.tracks()
		s.close()
		if got := [2]bool{video, sound}; got != want {
			t.Errorf("%s: %v, want %v", filepath.Base(path), got, want)
		}
	}
	// boxes that hold each other, claim more than there is, or never end
	box := func(size uint32, kind, body string) string {
		return string(binary.BigEndian.AppendUint32(nil, size)) + kind + body
	}
	hdlr := box(24, "hdlr", "\x00\x00\x00\x00\x00\x00\x00\x00soun\x00\x00\x00\x00")
	for name, x := range map[string]struct {
		body string
		want bool
	}{
		"to the end":   {box(0, "moov", box(0, "trak", box(0, "mdia", hdlr))), true},
		"64 bits":      {box(1, "moov", "\x00\x00\x00\x00\x00\x00\x00\x38"+box(40, "trak", box(32, "mdia", hdlr))), true},
		"too long":     {box(1000, "moov", hdlr), false},
		"too short":    {box(4, "moov", hdlr), false},
		"cut":          {box(0, "moov", hdlr[:18]), false},
		"huge":         {box(1, "moov", strings.Repeat("\xff", 8)+hdlr), false},
		"without end":  {strings.Repeat(box(8, "free", ""), maxBoxes) + box(0, "moov", hdlr), false},
		"too deep":     {strings.Repeat(box(0, "moov", ""), maxBoxes) + hdlr, false}, // each holds the rest
		"in no parent": {box(uint32(8+len(hdlr)), "junk", hdlr), false},
	} {
		p := filepath.Join(t.TempDir(), "a.mp4")
		if err := os.WriteFile(p, []byte(x.body), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		_, sound := (&source{file: f, kind: mp4}).tracks()
		f.Close()
		if sound != x.want {
			t.Errorf("%s: sound %v", name, sound)
		}
	}
}

// A picture that changes a little at a time is compared with the one given,
// not with the one before it, or no step of it would ever be a change. And
// after one that couldn't be decoded the next is given, whatever it shows.
func TestSlowChangeIsSeen(t *testing.T) {
	grey := func(v byte) []byte {
		m := image.NewGray(image.Rect(0, 0, 16, 16))
		for i := range m.Pix {
			m.Pix[i] = v
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 100}); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	var times []float64
	var frames []Frame
	for i, b := range [][]byte{grey(100), grey(102), grey(104), grey(106), grey(108), nil, grey(108)} {
		times, frames = append(times, float64(i)), append(frames, Frame{At: float64(i), JPEG: b})
	}
	c := &Clip{Got: Range{To: 7, FPS: 1}}
	c.fit(times, frames, nil)
	var got [][2]float64
	for _, f := range c.Frames {
		got = append(got, [2]float64{f.At, f.Still})
	}
	if want := [][2]float64{{0, 2}, {3, 4}, {6, 0}}; !slices.Equal(got, want) || c.Repeated != 3 || c.Missing != 1 {
		t.Errorf("pictures at and until %v, %d repeated, %d missing; want %v, 3 and 1", got, c.Repeated, c.Missing, want)
	}
}
