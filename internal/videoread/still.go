package videoread

import (
	"bytes"
	"image"
	"image/jpeg"
)

// A block of a picture is block pixels each way, and shows something else
// when its pixels differ by more than this on average, of 255. Two frames of
// a screen on which nothing happened are never the same bytes: the video was
// compressed, with noise of its own in each. Measured on 15 clips of a still
// screen, light, dark and a photo, as H.264 and HEVC at five qualities: the
// noise stays under these in three quarters of the frames, and what is over
// them is a picture given again, which costs only its tokens. No change of
// theirs is under them. The faintest is 5.6: a clock's digit five pixels
// high, on a photo that was compressed hard; the others are 11 and more. At 8
// it was taken for noise, and the model told that the time stood still.
const (
	block      = 4
	brightness = 5
	colour     = 4
)

// plane is one component of a picture.
type plane struct {
	pix          []byte
	stride, w, h int
	most         int
}

// planes takes a JPEG apart: nil when it can't be, and it is then like no
// other.
func planes(b []byte) []plane {
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return split(img)
}

func split(img image.Image) []plane {
	switch m := img.(type) {
	case *image.Gray:
		return []plane{{m.Pix, m.Stride, m.Rect.Dx(), m.Rect.Dy(), brightness}}
	case *image.YCbCr:
		w, h := m.Rect.Dx(), m.Rect.Dy()
		cw, ch := w, h
		switch m.SubsampleRatio {
		case image.YCbCrSubsampleRatio444:
		case image.YCbCrSubsampleRatio422:
			cw = (w + 1) / 2
		case image.YCbCrSubsampleRatio440:
			ch = (h + 1) / 2
		case image.YCbCrSubsampleRatio420:
			cw, ch = (w+1)/2, (h+1)/2
		default:
			return nil
		}
		return []plane{{m.Y, m.YStride, w, h, brightness}, {m.Cb, m.CStride, cw, ch, colour}, {m.Cr, m.CStride, cw, ch, colour}}
	}
	return nil
}

// still says two pictures show the same. One block that differs is enough
// for no: a digit, a tick or the pointer is that much of a whole screen, and
// no average over the picture would tell.
func still(a, b []plane) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].w != b[i].w || a[i].h != b[i].h || a[i].differs(b[i]) {
			return false
		}
	}
	return true
}

func (p plane) differs(q plane) bool {
	for y := 0; y < p.h; y += block {
		top := max(0, min(y, p.h-block)) // the last ones are whole too
		for x := 0; x < p.w; x += block {
			left, sum, n := max(0, min(x, p.w-block)), 0, 0
			for r := top; r < min(top+block, p.h); r++ {
				one, two := p.pix[r*p.stride+left:], q.pix[r*q.stride+left:]
				for c := range min(block, p.w) {
					d := int(one[c]) - int(two[c])
					sum, n = sum+max(d, -d), n+1
				}
			}
			if sum > p.most*n {
				return true
			}
		}
	}
	return false
}
