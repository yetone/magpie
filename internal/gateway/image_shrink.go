package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"golang.org/x/image/webp"

	"github.com/yetone/magpie/internal/provider"
)

// A relay strict about how many bytes a request may carry turned away a
// conversation of screenshots, and leaving its oldest images out
// (body_cap.go) took what the conversation was about with them (loved0ln
// on X). A provider given an image size (Provider.ImageSide, the
// editor's Advanced) has every inline image of a request fitted to that
// long edge and written again as small as it goes before it is sent: the
// whole conversation's, in every protocol, Messages' base64 blocks,
// Chat's and Responses' data URLs and Gemini's inline data alike. An
// image at a URL goes as it came, and so does one that wouldn't come out
// smaller, one that can't be read, and, with no size set, every one.

// shrinkPatches names the entries imagesShrunk keeps in fitted, apart
// from Codex's (patches > 0), Claude's (-1) and the classifier's (-2).
const shrinkPatches = -3

// shrinkLeast is the size under which an image that fits the side goes
// as it came: written again, it would save next to nothing.
const shrinkLeast = 64 << 10

// imagesShrunk is body with every inline image of its history fitted to
// p.ImageSide (shrinkRefit), the rest of it byte for byte as it came.
func imagesShrunk(ctx context.Context, p provider.Provider, to provider.Protocol, body []byte) []byte {
	if p.ImageSide <= 0 || !bodyHas(body, "base64") && !bodyHas(body, "nline") {
		return body
	}
	kind, path := to, historyOf(to)
	switch to {
	case provider.Chat, provider.Responses, provider.Anthropic, provider.Gemini:
	case provider.CodeAssist:
		// Gemini's request, inside Code Assist's envelope
		kind, path = provider.Gemini, "request.contents"
	default:
		return body
	}
	l := imageLimits{side: provider.NormalImageSide(p.ImageSide), patches: shrinkPatches}
	var jobs []fitJob
	var spots []shrinkSpot
	historyParts(kind, body, path, true, func(part gjson.Result) {
		if j, at, ok := shrinkJob(kind, body, part); ok {
			j.l, j.refit = l, shrinkRefit
			jobs = append(jobs, j)
			spots = append(spots, at)
		}
	})
	if len(jobs) == 0 {
		return body
	}
	fitAll(ctx, jobs)
	type edit struct {
		at, end int
		with    string
	}
	var edits []edit
	for i, j := range jobs {
		if !j.changed {
			continue
		}
		if spots[i].whole {
			edits = append(edits, edit{j.at, j.end, `"` + j.with + `"`})
			continue
		}
		mime, data, _ := strings.Cut(strings.TrimPrefix(j.with, "data:"), ";base64,")
		if was, _, _ := strings.Cut(strings.TrimPrefix(j.url, "data:"), ";base64,"); mime != was {
			m := spots[i].mime
			if !m.Exists() {
				continue // nowhere to say it is another format now
			}
			edits = append(edits, edit{m.Index, m.Index + len(m.Raw), `"` + mime + `"`})
		}
		edits = append(edits, edit{j.at, j.end, `"` + data + `"`})
	}
	if len(edits) == 0 {
		return body
	}
	// the rest of the request byte for byte as it came, for the prompt
	// cache
	slices.SortFunc(edits, func(a, b edit) int { return a.at - b.at })
	var out bytes.Buffer
	out.Grow(len(body))
	last := 0
	for _, e := range edits {
		if e.at < last {
			continue
		}
		out.Write(body[last:e.at])
		out.WriteString(e.with)
		last = e.end
	}
	out.Write(body[last:])
	return out.Bytes()
}

// shrinkSpot is where an image's data sits: a data URL whole, or base64
// apart from its media type, mime where that sits (none when the part
// names none).
type shrinkSpot struct {
	whole bool
	mime  gjson.Result
}

// shrinkJob is the fitJob of an image part of kind's, its data's JSON
// string where it sits in body; ok is false for an image at a URL, or one
// whose data isn't where the part says.
func shrinkJob(kind provider.Protocol, body []byte, part gjson.Result) (j fitJob, spot shrinkSpot, ok bool) {
	in := func(r gjson.Result) bool {
		end := r.Index + len(r.Raw)
		return r.Type == gjson.String && r.Index > 0 && end <= len(body) && string(body[r.Index:end]) == r.Raw
	}
	var data, mime gjson.Result
	switch kind {
	case provider.Chat, provider.Responses:
		u := part.Get("image_url")
		if u.IsObject() {
			u = u.Get("url")
		}
		if !in(u) || !strings.HasPrefix(u.Str, "data:") || !strings.Contains(u.Str, ";base64,") {
			return j, spot, false
		}
		return fitJob{at: u.Index, end: u.Index + len(u.Raw), url: u.Str}, shrinkSpot{whole: true}, true
	case provider.Anthropic:
		src := part.Get("source")
		if src.Get("type").String() != "base64" {
			return j, spot, false
		}
		data, mime = src.Get("data"), src.Get("media_type")
	case provider.Gemini:
		for _, k := range []string{"inlineData", "inline_data"} {
			if d := part.Get(k); d.IsObject() {
				data, mime = d.Get("data"), d.Get("mimeType")
				if !mime.Exists() {
					mime = d.Get("mime_type")
				}
				break
			}
		}
	}
	if !in(data) {
		return j, spot, false
	}
	if mime.Exists() && !in(mime) {
		mime = gjson.Result{}
	}
	url := "data:" + mime.Str + ";base64," + data.Str
	return fitJob{at: data.Index, end: data.Index + len(data.Raw), url: url}, shrinkSpot{mime: mime}, true
}

// shrinkRefit is an image's base64 fitted to l's side, with Claude's and
// Codex's triangle filter, and written again in what comes out smallest:
// a JPEG as JPEG at quality 85, any other as PNG, or as JPEG at 85 when
// nothing in it is clear. An entry with no data, the image as it came,
// when nothing comes out smaller, the image can't be read, or it is small
// already and fits.
func shrinkRefit(b64 string, l imageLimits) fitEntry {
	if len(b64) > codexImageMaxBytes {
		return fitEntry{}
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return fitEntry{}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return fitEntry{}
	}
	holds, ok := imageHolds(cfg, format)
	if !ok || len(raw)+holds > codexImageMaxBytes {
		return fitEntry{}
	}
	w, h := cfg.Width, cfg.Height
	if max(w, h) <= l.side && len(raw) <= shrinkLeast {
		return fitEntry{}
	}
	defer picturesHeld(cfg, format, raw)()
	src, err := decodeImage(raw, format)
	if err != nil {
		return fitEntry{}
	}
	if scale := float64(l.side) / float64(max(w, h)); scale < 1 {
		w = max(int(math.Round(float64(w)*scale)), 1)
		h = max(int(math.Round(float64(h)*scale)), 1)
		src = triangleResize(src, w, h)
	}
	best := fitEntry{data: raw}
	var out bytes.Buffer
	try := func(mime string, err error) {
		if err == nil && out.Len() < len(best.data) {
			best = fitEntry{mime: mime, data: bytes.Clone(out.Bytes())}
		}
		out.Reset()
	}
	opaque := format == "jpeg"
	if o, ok := src.(interface{ Opaque() bool }); ok && !opaque {
		opaque = o.Opaque()
	}
	if format != "jpeg" {
		try("image/png", png.Encode(&out, src))
	}
	if opaque {
		try("image/jpeg", jpeg.Encode(&out, src, &jpeg.Options{Quality: 85}))
	}
	if best.mime == "" {
		return fitEntry{} // nothing came out smaller
	}
	return best
}

// decodeImage is raw decoded as format, as image.DecodeConfig read it.
func decodeImage(raw []byte, format string) (image.Image, error) {
	r := bytes.NewReader(raw)
	switch format {
	case "png":
		return png.Decode(r)
	case "jpeg":
		return jpeg.Decode(r)
	case "gif":
		return gif.Decode(r)
	case "webp":
		return webp.Decode(r)
	}
	return nil, image.ErrFormat
}
