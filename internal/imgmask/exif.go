package imgmask

import (
	"bytes"
	"encoding/binary"
	"image"
)

// orientationOf is how the pixels of image b lie, as its EXIF data says it
// (1 to 8, TIFF's Orientation): 1, upright, when it says nothing. A phone
// keeps a photo's pixels as its sensor lay and says here how to turn them,
// and Go's decoders don't look at it, so a photo's words were read lying
// on their side or upside down.
func orientationOf(b []byte, format string) int {
	switch format {
	case "jpeg":
		for i := 2; i+4 <= len(b); {
			m := b[i+1]
			switch {
			case b[i] != 0xff || m == 0xff || m == 0: // between two markers, as Go's decoder skips it
				i++
				continue
			case m == 0x01 || m >= 0xd0 && m <= 0xd8: // markers with no length
				i += 2
				continue
			case m == 0xd9 || m == 0xda: // the pixels begin: no EXIF comes after
				return 1
			}
			n := int(binary.BigEndian.Uint16(b[i+2:]))
			if n < 2 || i+2+n > len(b) {
				return 1
			}
			if t, ok := bytes.CutPrefix(b[i+4:i+2+n], []byte("Exif\x00\x00")); ok && m == 0xe1 {
				return tiffOrientation(t)
			}
			i += 2 + n
		}
	case "png":
		for i := 8; i+12 <= len(b); {
			n := int64(binary.BigEndian.Uint32(b[i:]))
			if n > int64(len(b)-i-12) {
				return 1
			}
			if string(b[i+4:i+8]) == "eXIf" {
				return tiffOrientation(b[i+8 : i+8+int(n)])
			}
			i += 12 + int(n)
		}
	case "webp":
		for i := 12; i+8 <= len(b); {
			n := int64(binary.LittleEndian.Uint32(b[i+4:]))
			if n > int64(len(b)-i-8) {
				return 1
			}
			if string(b[i:i+4]) == "EXIF" {
				t := b[i+8 : i+8+int(n)]
				t, _ = bytes.CutPrefix(t, []byte("Exif\x00\x00")) // some writers keep JPEG's prefix
				return tiffOrientation(t)
			}
			i += 8 + int(n) + int(n&1)
		}
	}
	return 1
}

// tiffOrientation is the Orientation in the first directory of t, EXIF's
// TIFF; 1 when there is none that makes sense.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var o binary.ByteOrder
	switch string(t[:4]) {
	case "II*\x00":
		o = binary.LittleEndian
	case "MM\x00*":
		o = binary.BigEndian
	default:
		return 1
	}
	at := int64(o.Uint32(t[4:]))
	if at+2 > int64(len(t)) {
		return 1
	}
	n := int(o.Uint16(t[at:]))
	for e := t[at+2:]; n > 0 && len(e) >= 12; n, e = n-1, e[12:] {
		if o.Uint16(e) != 0x0112 {
			continue
		}
		v := int64(o.Uint16(e[8:]))
		if o.Uint16(e[2:]) == 4 { // a LONG, where a SHORT is meant
			v = int64(o.Uint32(e[8:]))
		}
		if v >= 1 && v <= 8 {
			return int(v)
		}
		return 1
	}
	return 1
}

// upright is m, whose pixels lie as orientation o says, turned (and
// mirrored back) as it is meant to be seen.
func upright(m *image.RGBA, o int) *image.RGBA {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	// dst's pixel (x, y) is m's at first + x·right + y·down, in pixels
	var out *image.RGBA
	first, right, down := 0, 4, m.Stride
	switch o {
	case 2: // mirrored
		first, right = (w-1)*4, -4
	case 3: // upside down
		first, right, down = (h-1)*m.Stride+(w-1)*4, -4, -m.Stride
	case 4: // upside down, mirrored
		first, down = (h-1)*m.Stride, -m.Stride
	case 5: // on its side, mirrored
		right, down = m.Stride, 4
	case 6: // its top is at the left
		first, right, down = (h-1)*m.Stride, -m.Stride, 4
	case 7:
		first, right, down = (h-1)*m.Stride+(w-1)*4, -m.Stride, -4
	case 8: // its top is at the right
		first, right, down = (w-1)*4, m.Stride, -4
	default:
		return m
	}
	if o >= 5 {
		w, h = h, w
	}
	out = image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		row := out.Pix[y*out.Stride:][:w*4]
		at := first + y*down
		for x := 0; x < len(row); x += 4 {
			copy(row[x:x+4], m.Pix[at:at+4])
			at += right
		}
	}
	return out
}
