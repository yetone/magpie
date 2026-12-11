package provider

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"slices"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// A picture fetched for a provider (its site's icon, an address typed for
// it, an import link's) is kept small: the window draws an icon at 20 to
// 64 points, so a heavy one only costs disk, backups and syncs
// (gaubeebangeel on X). One over iconShrinkOver is written again as a
// picture no longer than 256px on a side, or 128px when that is still
// over iconShrinkGood. It is a PNG, which keeps transparency, or a JPEG
// for a JPEG: Go reads WebP but has no encoder for it without cgo. A
// picture the user picked themselves is kept as they gave it (StoreIcon);
// the window is sent it scaled down anyway (IconServed).
const (
	iconShrinkOver = 20 << 10
	iconShrinkGood = 10 << 10
)

// iconShrinkSides are the sizes tried, the first one first.
var iconShrinkSides = []int{256, 128}

// shrinkIcon is b written again small, or b itself when it is small
// already, isn't a picture it can read and write again (an SVG, an animated
// GIF, anything that fails to decode) or comes out no smaller.
func shrinkIcon(b []byte) []byte {
	if len(b) <= iconShrinkOver || len(b) > MaxIcon {
		return b
	}
	src, asJPEG := iconImage(b)
	if src == nil {
		return b
	}
	var best []byte
	for _, side := range iconShrinkSides {
		out := scaledTo(src, side, asJPEG)
		if out != nil && (best == nil || len(out) < len(best)) {
			best = out
		}
		if best != nil && len(best) <= iconShrinkGood {
			break
		}
	}
	if best == nil || len(best) >= len(b) {
		return b
	}
	return best
}

// iconImage decodes a picture shrinkIcon can write again, nil when it
// can't; asJPEG is whether it is a JPEG, and so written again as one.
func iconImage(b []byte) (m image.Image, asJPEG bool) {
	switch http.DetectContentType(b) {
	case "image/png", "image/jpeg", "image/webp":
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); !fewPixels(cfg, err) {
			return nil, false
		}
		m, kind, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, false
		}
		return m, kind == "jpeg"
	case "image/gif":
		if !fewPixels(gif.DecodeConfig(bytes.NewReader(b))) {
			return nil, false
		}
		// an animated one would stop moving; counted from its blocks, since
		// DecodeAll would hold every frame at once
		if gifFrames(b) != 1 {
			return nil, false
		}
		m, err := gif.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, false
		}
		return m, false
	case "image/x-icon", "image/vnd.microsoft.icon":
		return icoImage(b), false
	}
	return nil, false
}

// gifFrames is how many pictures a GIF holds, counted from its blocks
// without decoding one, or -1 when they don't read as a GIF's. A frame can
// be as big as the GIF's screen, so DecodeAll of a 1MB file of a few dozen
// frames of one colour, each 64M pixels, would hold gigabytes; the count
// stops at the second frame.
func gifFrames(b []byte) int {
	if len(b) < 13 {
		return -1
	}
	i := 13
	if b[10]&0x80 != 0 { // the global colour table
		i += 3 << (b[10]&7 + 1)
	}
	n := 0
	for i < len(b) {
		switch b[i] {
		case 0x3b: // the trailer
			return n
		case 0x21: // an extension: its label, then its sub-blocks
			i += 2
		case 0x2c: // a picture: its descriptor, colours, code size, data
			if n++; n > 1 {
				return n
			}
			if i+10 > len(b) {
				return -1
			}
			flags := b[i+9]
			i += 10
			if flags&0x80 != 0 {
				i += 3 << (flags&7 + 1)
			}
			i++
		default:
			return -1
		}
		for { // sub-blocks, to the empty one
			if i >= len(b) {
				return -1
			}
			size := int(b[i])
			i += 1 + size
			if size == 0 {
				break
			}
		}
	}
	if i == len(b) {
		return n // no trailer, as some writers leave it
	}
	return -1
}

// fewPixels is whether a picture of cfg is small enough to decode: a
// small file can hold a huge one.
func fewPixels(cfg image.Config, err error) bool {
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= iconBigPixels/cfg.Height
}

// scaledTo is src no longer than side on a side (never made bigger), as a
// PNG or a JPEG; nil when it can't be written.
func scaledTo(src image.Image, side int, asJPEG bool) []byte {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	sw, sh := w, h
	if max(w, h) > side {
		sw, sh = side, max(1, h*side/w)
		if h > w {
			sw, sh = max(1, w*side/h), side
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	var out bytes.Buffer
	var err error
	if asJPEG {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, dst)
	}
	if err != nil {
		return nil
	}
	return out.Bytes()
}

// icoImage is the frame of an ICO best to draw from, decoded: the largest,
// then the one with the most colours; nil when none can be read. A frame
// is a PNG or a bitmap (icoBitmap).
func icoImage(b []byte) image.Image {
	if len(b) < 6 || binary.LittleEndian.Uint16(b) != 0 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		return nil
	}
	type frame struct {
		data      []byte
		side, bpp int
	}
	var frames []frame
	n := int(binary.LittleEndian.Uint16(b[4:]))
	for i := range n {
		e := b[min(len(b), 6+16*i):]
		if len(e) < 16 {
			break
		}
		size, off := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
		if uint64(off)+uint64(size) > uint64(len(b)) || size == 0 {
			continue
		}
		f := frame{data: b[off : off+size], bpp: int(binary.LittleEndian.Uint16(e[6:]))}
		w, h := int(e[0]), int(e[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		if bytes.HasPrefix(f.data, []byte("\x89PNG\r\n\x1a\n")) {
			// a PNG frame's own header says its size, past 256 too
			if cfg, err := png.DecodeConfig(bytes.NewReader(f.data)); err == nil {
				w, h, f.bpp = cfg.Width, cfg.Height, 32
			}
		} else if len(f.data) >= 16 {
			f.bpp = max(f.bpp, int(binary.LittleEndian.Uint16(f.data[14:])))
		}
		f.side = max(w, h)
		frames = append(frames, f)
	}
	slices.SortStableFunc(frames, func(a, b frame) int {
		if a.side != b.side {
			return b.side - a.side
		}
		return b.bpp - a.bpp
	})
	for _, f := range frames {
		if bytes.HasPrefix(f.data, []byte("\x89PNG\r\n\x1a\n")) {
			if fewPixels(png.DecodeConfig(bytes.NewReader(f.data))) {
				if m, err := png.Decode(bytes.NewReader(f.data)); err == nil {
					return m
				}
			}
			continue
		}
		if m := icoBitmap(f.data); m != nil {
			return m
		}
	}
	return nil
}

// icoBitmap decodes an ICO's bitmap frame: a BITMAPINFOHEADER, the
// colours for 1, 4 or 8 bits a pixel, the rows bottom up, then a mask of
// one bit a pixel that hides the pixels it sets. Its height counts the
// mask's rows too. A 32-bit frame carries its own alpha, and the mask is
// used only when every alpha is 0. nil for anything else (compressed
// frames among them).
func icoBitmap(d []byte) image.Image {
	if len(d) < 40 {
		return nil
	}
	le := binary.LittleEndian
	hdr := int(le.Uint32(d))
	w, h2 := int(int32(le.Uint32(d[4:]))), int(int32(le.Uint32(d[8:])))
	bpp, comp, used := int(le.Uint16(d[14:])), le.Uint32(d[16:]), int(le.Uint32(d[32:]))
	h := h2 / 2
	if hdr < 40 || hdr > len(d) || w <= 0 || w > 1024 || h <= 0 || h > 1024 || comp != 0 {
		return nil
	}
	var pal []color.NRGBA
	switch bpp {
	case 1, 4, 8:
		if used <= 0 || used > 1<<bpp {
			used = 1 << bpp
		}
		p := d[hdr:]
		if len(p) < 4*used {
			return nil
		}
		for i := range used {
			pal = append(pal, color.NRGBA{p[4*i+2], p[4*i+1], p[4*i], 255})
		}
	case 24, 32:
	default:
		return nil
	}
	pix := d[hdr+4*len(pal):]
	stride := (w*bpp + 31) / 32 * 4
	maskStride := (w + 31) / 32 * 4
	if len(pix) < stride*h {
		return nil
	}
	mask := pix[stride*h:]
	hasMask := len(mask) >= maskStride*h
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := range h {
		row := pix[(h-1-y)*stride:]
		for x := range w {
			var c color.NRGBA
			switch bpp {
			case 32:
				c = color.NRGBA{row[4*x+2], row[4*x+1], row[4*x], row[4*x+3]}
				anyAlpha = anyAlpha || c.A != 0
			case 24:
				c = color.NRGBA{row[3*x+2], row[3*x+1], row[3*x], 255}
			default:
				bit := x * bpp
				i := int(row[bit/8]>>(8-bpp-bit%8)) & (1<<bpp - 1)
				if i >= len(pal) {
					return nil
				}
				c = pal[i]
			}
			m.SetNRGBA(x, y, c)
		}
	}
	if bpp == 32 && anyAlpha {
		return m
	}
	for y := range h {
		for x := range w {
			hidden := hasMask && mask[(h-1-y)*maskStride+x/8]&(0x80>>(x%8)) != 0
			c := m.NRGBAAt(x, y)
			if hidden {
				c.A = 0
			} else {
				c.A = 255
			}
			m.SetNRGBA(x, y, c)
		}
	}
	return m
}
