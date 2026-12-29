package gateway

// A group's classifier can be shown the user's image (Group.ClassifyImage):
// "what's wrong in this screenshot" says little by its words, and a
// classifier told only that an image came with it (imagesNote) judges it
// blind. Off by default: the classifier then reads text alone, at no image
// tokens, and no image of the user's goes to the classifier's provider.
//
// When it is on, the first image the message sends inline goes, made small
// as Switchyard's judge has it (384 px on the long side), and only to a
// classifier that takes images (classifierSees). An image sent by link is
// not fetched for it, and a decision model (Jev, OpenAI's Decisions API)
// is still told the count alone.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"golang.org/x/image/webp"

	"github.com/yetone/magpie/internal/provider"
)

// classifyThumbSide is the long side, in pixels, of the image a classifier
// is shown, and classifyThumbQuality the JPEG quality it is written at.
const (
	classifyThumbSide    = 384
	classifyThumbQuality = 70
)

// classifyThumbLimits keys the thumbnails in fitted, apart from the images
// fitted for Codex and Claude Code.
var classifyThumbLimits = imageLimits{side: classifyThumbSide, patches: -2}

// saidThumb is the first image the user's message the classifier is asked
// about sends inline (saidImages' message), made small (classifyThumb), as
// a data URL; "" when it sends none or that one can't be read.
func saidThumb(req *Request) string {
	at, _ := lastSaid(req, len(req.Messages))
	if at < 0 {
		return ""
	}
	for _, p := range req.Messages[at].Parts {
		if p.Kind != Image || p.Data == "" {
			continue
		}
		data := p.Data
		if ref, ok := strings.CutPrefix(data, imageRef); ok {
			// a picture a lean body kept apart (leanImages)
			if data, ok = keptImageOf(ref); !ok {
				return ""
			}
		}
		return classifyThumb(p.MediaType, data)
	}
	return ""
}

// classifyThumb is an inline image's base64 scaled to fit classifyThumbSide
// on its long side (never up), on white where it was clear, written as a
// JPEG, as a data URL; "" when it can't be read. Kept in fitted, so a turn
// asked about again, or by the next classifier, isn't decoded again.
func classifyThumb(mediaType, data string) string {
	if data == "" || len(data) > codexImageMaxBytes {
		return ""
	}
	key := fitKey(mediaType+";"+data, classifyThumbLimits)
	e, ok := fitted.get(key)
	if !ok {
		e = classifyThumbOf(data)
		fitted.put(key, e)
	}
	return e.url()
}

// classifyThumbOf is the thumbnail of an image's base64, or an entry with
// no data when it can't be read.
func classifyThumbOf(b64 string) fitEntry {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return fitEntry{}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return fitEntry{}
	}
	// what the pixels and the bytes they came in will hold together, so
	// that a header of a few bytes can't ask for a gigabyte
	holds, ok := imageHolds(cfg, format)
	if !ok || len(raw)+holds > codexImageMaxBytes {
		return fitEntry{}
	}
	defer picturesHeld(cfg, format, raw)()
	var src image.Image
	switch format {
	case "png":
		src, err = png.Decode(bytes.NewReader(raw))
	case "jpeg":
		src, err = jpeg.Decode(bytes.NewReader(raw))
	case "gif":
		src, err = gif.Decode(bytes.NewReader(raw))
	case "webp":
		src, err = webp.Decode(bytes.NewReader(raw))
	default:
		return fitEntry{}
	}
	if err != nil {
		return fitEntry{}
	}
	w, h := cfg.Width, cfg.Height
	if scale := float64(classifyThumbSide) / float64(max(w, h)); scale < 1 {
		w = max(int(math.Round(float64(w)*scale)), 1)
		h = max(int(math.Round(float64(h)*scale)), 1)
		src = triangleResize(src, w, h)
	}
	flat := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(flat, flat.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Rect, src, src.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if jpeg.Encode(&out, flat, &jpeg.Options{Quality: classifyThumbQuality}) != nil {
		return fitEntry{}
	}
	return fitEntry{mime: "image/jpeg", data: out.Bytes()}
}

// classifierSees is whether model, a classifier asked in words, takes
// images: the user's answer for it first (provider.SetModelImage), then
// its provider's list, then the catalog. One that turned an image away
// since magpie started (sightRefused) doesn't, and one nothing says
// anything of is taken not to: the image then stays here, and it is told
// how many there are, as it is when the group sends none.
func (s *Server) classifierSees(model string) bool {
	p, m, ok := provider.Resolve(model)
	if !ok {
		return false
	}
	if s.sightRefused(p.ID, m) {
		return false
	}
	if v, ok := provider.ImageOverride(p.ID, m); ok {
		return v
	}
	for _, am := range p.Available() {
		if am.ID == m && am.ImageInput != nil {
			return *am.ImageInput
		}
	}
	e, ok := provider.ServedEntryOf(p.ID + "/" + m)
	return ok && e.Images
}

// classifyContent is a classifier's question as a Chat message's content:
// the text alone, or, with a thumbnail, the text and then the image, at
// low detail (a few hundred tokens at most).
func classifyContent(text, thumb string) any {
	if thumb == "" {
		return text
	}
	return []map[string]any{
		{"type": "text", "text": text},
		{"type": "image_url", "image_url": map[string]string{"url": thumb, "detail": "low"}},
	}
}
