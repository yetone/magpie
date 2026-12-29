package gateway

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"strings"
)

// geminiImageTypes are the image types Gemini reads, as Antigravity's
// model list gives them for Gemini 4 (supportedMimeTypes: png, jpeg,
// webp, heic, heif). Any other type in a request turns the whole call away
// with "Request contains an invalid argument." (fwxkogaia on X: Claude
// Desktop → gemini-4-carbon), and a history keeps the image, so every
// later turn is turned away too.
var geminiImageTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/webp": true, "image/heic": true, "image/heif": true,
}

// geminiInline is an image or file as the part Gemini takes it in, or the
// text that says it was left out. An image of a type Gemini doesn't read
// goes as a PNG when Go can read it (a GIF's first frame), a type that says
// nothing is named by its bytes, and one that can't be read is a note, not
// a refusal of the turn. Files that aren't images go as they are.
//
// room is what the request's images may still hold decoded, geminiFitMost
// at its start: an image is decoded only when its header says it fits
// there, and one that doesn't is a note as well.
func geminiInline(mediaType, data string, room *int) geminiPart {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	if mt == "" || mt == "application/octet-stream" || mt == "image" {
		if raw, err := base64.StdEncoding.DecodeString(firstChunk(data)); err == nil || len(raw) > 0 {
			if d := http.DetectContentType(raw); strings.HasPrefix(d, "image/") || mt == "" {
				mt = d
			}
		}
	}
	if !strings.HasPrefix(mt, "image/") || geminiImageTypes[mt] {
		return geminiPart{kind: gemMedia, name: cmp.Or(mt, mediaType), text: data}
	}
	if raw, err := base64.StdEncoding.DecodeString(data); err == nil {
		if img, free := decodeWithin(raw, room); img != nil {
			defer free()
			var out bytes.Buffer
			if png.Encode(&out, img) == nil {
				return geminiPart{kind: gemMedia, name: "image/png", text: base64.StdEncoding.EncodeToString(out.Bytes())}
			}
		}
	}
	return geminiPart{text: "[An image of type " + mt + " was left out: Gemini reads PNG, JPEG, WebP, HEIC and HEIF.]"}
}

// geminiFitMost is how many bytes of decoded image one request's images are
// made PNGs of, one after another. A header of a few bytes says how large an
// image is and a decoder makes room for all of it: a GIF of 32 bytes may ask
// for 4 GB, and 46 KB of one fill 67 million pixels, each made again as a PNG
// on every turn that carries it.
const geminiFitMost = 512 << 20

// decodeWithin is the image in raw, or nil: one that can't be read, holds
// more than codexImageMaxBytes decoded, or more than room has left, which
// it takes its own from. free gives back its part of picturesRoom, once
// nothing reads the image any more.
func decodeWithin(raw []byte, room *int) (img image.Image, free func()) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, nil
	}
	holds, ok := imageHolds(cfg, format)
	if !ok || holds > codexImageMaxBytes || holds > *room {
		return nil, nil
	}
	*room -= holds
	free = picturesHeld(cfg, format, raw)
	defer func() {
		if img == nil { // it couldn't be read, or its decoder panicked
			free()
		}
	}()
	img, _, _ = image.Decode(bytes.NewReader(raw))
	return img, free
}

// firstChunk is the start of base64 data, a multiple of four characters
// long, enough to tell its type.
func firstChunk(data string) string {
	if len(data) > 64 {
		data = data[:64]
	}
	return data[:len(data)/4*4]
}
