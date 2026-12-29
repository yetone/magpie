package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// An image whose bytes end early or don't hold together breaks the whole
// request at most vendors, and with it every later turn, which carries
// the image in its history: Copilot's Gemini answered a Claude Code
// conversation holding a PNG cut off before its IEND chunk 400 "invalid
// request body", each turn and the compaction alike (yuushabu_buyinn on
// X). brokenImagesOut puts a short text in each such image's place before
// anything reads the body, so every route has it so: a provider's own
// protocol, one translated to, a plugin's fetch, a describer. The text
// tells the model a picture was there and couldn't be read, where a
// dropped block would leave a turn of nothing, which some vendors turn
// away too.
//
// It judges the formats whose ends it can find without decoding the
// pixels: PNG, JPEG, GIF and WebP, by their bytes, not the type the
// request gives them. Any other image, one by URL, and base64 that
// doesn't decode where it is read go as they came, and the vendor says
// what it says of them.

// imageUnreadable is what an image that can't be read is replaced with.
// It names nobody: it goes to the vendor as part of the prompt.
const imageUnreadable = "[Image omitted: its data is incomplete or corrupted, so it could not be read.]"

// brokenImagesOut is the body with each image whose bytes are cut short
// or malformed (imageBroken) replaced by imageUnreadable; the body as it
// came when there is none.
func brokenImagesOut(proto provider.Protocol, body []byte) []byte {
	out, err := walkImages(proto, body, func(im imageAt) (json.RawMessage, error) {
		if !imageBroken(im.Src) {
			return nil, nil
		}
		return textBlock(proto, imageUnreadable), nil
	})
	if err != nil {
		return body
	}
	return out
}

// imageBroken is whether src, an image's data: URL, holds an image of a
// format it knows (PNG, JPEG, GIF, WebP) whose bytes end before the
// format's end, or no bytes at all; one whose header isn't whole is not
// judged. Only the parts that say where the file ends are decoded, not
// the whole of it: a conversation's images go with every turn.
func imageBroken(src string) bool {
	rest, ok := strings.CutPrefix(src, "data:")
	if !ok {
		return false
	}
	head, b64, ok := strings.Cut(rest, ",")
	if !ok || !strings.HasSuffix(head, ";base64") {
		return false
	}
	d, ok := newB64Reader(b64)
	if !ok {
		return false
	}
	if d.size == 0 {
		return true
	}
	sig, ok := d.at(0, min(d.size, 16))
	if !ok {
		return false
	}
	switch {
	case bytes.HasPrefix(sig, []byte("\x89PNG\r\n\x1a\n")):
		return pngBroken(d)
	case bytes.HasPrefix(sig, []byte{0xFF, 0xD8, 0xFF}):
		return jpegBroken(d)
	case bytes.HasPrefix(sig, []byte("GIF87a")) || bytes.HasPrefix(sig, []byte("GIF89a")):
		return gifBroken(d)
	case len(sig) >= 16 && string(sig[0:4]) == "RIFF" && string(sig[8:12]) == "WEBP":
		// RIFF's size is of what follows its first 8 bytes
		return 8+int64(binary.LittleEndian.Uint32(sig[4:8])) > int64(d.size)
	}
	return false
}

// pngBroken walks a PNG's chunks after its IHDR, each one's length
// within the file, up to IEND. One cut short, or no IEND, is broken. A
// file whose IHDR isn't whole is not judged: a few bytes that only begin
// as a PNG's (a probe's, a test's) say nothing of a picture.
func pngBroken(d b64Reader) bool {
	const ihdrEnd = 8 + 12 + 13
	if d.size < ihdrEnd {
		return false
	}
	if h, ok := d.at(8, 8); !ok || binary.BigEndian.Uint32(h[0:4]) != 13 || string(h[4:8]) != "IHDR" {
		return false
	}
	off := ihdrEnd
	for i := 0; ; i++ {
		if i > 1<<16 {
			return false // more chunks than any picture has: not judged
		}
		if off+12 > d.size {
			return true // the file ends before a chunk, or IEND, does
		}
		h, ok := d.at(off, 8)
		if !ok {
			return false
		}
		n := binary.BigEndian.Uint32(h[0:4])
		if n > 1<<31-1 {
			return true
		}
		next := int64(off) + 12 + int64(n)
		if next > int64(d.size) {
			return true
		}
		if string(h[4:8]) == "IEND" {
			return false
		}
		off = int(next)
	}
}

// jpegBroken is whether a JPEG has no end-of-image marker (FF D9) after
// its scan. It is looked for in the file's last bytes first, where it is
// unless something follows it (a phone's motion photo puts a video
// there); then after the first scan's start, read whole. A file whose
// first segment isn't whole is not judged, as pngBroken's.
func jpegBroken(d b64Reader) bool {
	tail := min(d.size, 4096)
	if b, ok := d.at(d.size-tail, tail); ok && bytes.Contains(b, []byte{0xFF, 0xD9}) {
		return false
	}
	raw, ok := d.all()
	if !ok || len(raw) < 6 || raw[2] != 0xFF {
		return false
	}
	if first := 4 + int(binary.BigEndian.Uint16(raw[4:6])); raw[3] < 0xC0 || first > len(raw) {
		return false
	}
	// the markers before the scan, each with its length
	off := 2
	for {
		if off+4 > len(raw) {
			return true
		}
		if raw[off] != 0xFF {
			return true // not a marker where one must be
		}
		m := raw[off+1]
		switch {
		case m == 0xFF:
			off++ // fill
			continue
		case m == 0xD9:
			return true // the image ended before any scan
		case m >= 0xD0 && m <= 0xD7 || m == 0x01:
			off += 2
			continue
		}
		n := int(binary.BigEndian.Uint16(raw[off+2 : off+4]))
		if n < 2 || off+2+n > len(raw) {
			return true
		}
		if m == 0xDA {
			return !bytes.Contains(raw[off+2+n:], []byte{0xFF, 0xD9})
		}
		off += 2 + n
	}
}

// gifBroken is whether a GIF has no trailer (0x3B). Its last byte is the
// trailer unless something follows it; then its blocks are walked to it
// (gifEnds). One whose header (13 bytes) isn't whole is not judged, as
// pngBroken's.
func gifBroken(d b64Reader) bool {
	if d.size < 13 {
		return false // its header isn't whole: not judged
	}
	if b, ok := d.at(d.size-1, 1); ok && b[0] == 0x3B {
		return false
	}
	if d.size > 32<<20 {
		return false // too big to read on a request's way: not judged
	}
	raw, ok := d.all()
	return ok && !gifEnds(raw)
}

// gifEnds is whether the blocks of b, a GIF whose header is whole, lead to
// its trailer. No picture is decoded: the decoder makes room for a frame, up
// to 65535 pixels each way, before it reads the frame's data, so 32 bytes
// may ask for 4 GB, and it holds every frame at once.
func gifEnds(b []byte) bool {
	i := 13
	if b[10]&0x80 != 0 { // the global colour table
		i += 3 << (b[10]&7 + 1)
	}
	for i < len(b) {
		switch b[i] {
		case 0x3B:
			return true
		case 0x21: // an extension: its label, then its sub-blocks
			i += 2
		case 0x2C: // a picture: its descriptor, colours, code size, data
			if i+10 > len(b) {
				return false
			}
			flags := b[i+9]
			i += 10
			if flags&0x80 != 0 {
				i += 3 << (flags&7 + 1)
			}
			i++
		default:
			return false // not a block where one must be
		}
		for { // the sub-blocks, to the empty one
			if i >= len(b) {
				return false
			}
			n := int(b[i])
			i += 1 + n
			if n == 0 {
				break
			}
		}
	}
	return false
}

// b64Reader reads the bytes at any offset of a file given as base64,
// decoding only the characters that hold them.
type b64Reader struct {
	s    string // unpadded, standard alphabet
	size int    // the file's length in bytes
}

// newB64Reader reads s, standard base64 with its padding or without; ok
// is false for a length no base64 has, another alphabet (which
// stdBase64Body wrote as standard already, where it could), or spaces or
// line breaks in it: such an image is not judged.
func newB64Reader(s string) (b64Reader, bool) {
	s = strings.TrimRight(s, "=")
	if len(s)%4 == 1 {
		return b64Reader{}, false
	}
	// a line break or space the decoder would pass over moves every
	// offset after it; each is looked for alone, as IndexByte is fast
	for _, c := range []byte("-_\r\n \t") {
		if strings.IndexByte(s, c) >= 0 {
			return b64Reader{}, false
		}
	}
	return b64Reader{s: s, size: len(s) * 3 / 4}, true
}

// at is the n bytes from off; ok is false where the base64 there doesn't
// decode.
func (d b64Reader) at(off, n int) ([]byte, bool) {
	if off < 0 || n < 0 || off+n > d.size {
		return nil, false
	}
	from := off / 3 * 4
	to := min((off+n+2)/3*4, len(d.s))
	b, err := base64.RawStdEncoding.DecodeString(d.s[from:to])
	if err != nil || off%3+n > len(b) {
		return nil, false
	}
	return b[off%3 : off%3+n], true
}

// all is the whole file.
func (d b64Reader) all() ([]byte, bool) {
	b, err := base64.RawStdEncoding.DecodeString(d.s)
	return b, err == nil
}
