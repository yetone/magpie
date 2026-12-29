package gateway

// Cloudflare Workers AI has no images API: an image model is asked at
// POST …/accounts/<account>/ai/run/<model>, with a request of its own
// (provider.CloudflareDraws names them), and draws one image an answer.
//
//	flux-1-schnell   JSON {prompt, steps}: no size
//	flux-2-*         a multipart form, for a prompt alone too: prompt,
//	                 width, height, seed, guidance, steps (dev's alone),
//	                 input_image_0 … input_image_3
//	Leonardo's       JSON {prompt, width, height, guidance, seed, num_steps,
//	                 negative_prompt (Phoenix's alone)}
//
// Each answers {"result": {"image": <base64>}, "success": true}, but
// Phoenix, which answers with the JPEG itself.
// https://developers.cloudflare.com/workers-ai/models/flux-2-dev/ and each
// model's page beside it;
// https://developers.cloudflare.com/changelog/post/2025-11-25-flux-2-dev-workers-ai/

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// cloudflareRefs is how many images FLUX.2 draws from, and
// cloudflareRefSide the longest side one may have: "smaller than 512x512".
const (
	cloudflareRefs    = 4
	cloudflareRefSide = 511
)

// cloudflareSize is the width and height d asks for, as a model that draws
// sides of lo to hi takes them, or 0, 0 for none asked: the model's own. A
// ratio alone is drawn with a long side of 1024, and a size past what the
// model draws at the same ratio within it.
func cloudflareSize(d drawing, lo, hi int) (w, h int) {
	size := strings.ToLower(strings.TrimSpace(d.shape()))
	ratio := aspectOf(size)
	if ratio == "" {
		// an edit asked no size of its own: drawn at its image's shape
		ratio = editShape(d.Images)
	}
	if d.Tier != "" {
		size = tierPixels(d.Tier, ratio, false)
	} else if a, _, ok := strings.Cut(size, "x"); !ok || a == "" {
		if ratio == "" {
			return 0, 0
		}
		size = tierPixels("1K", ratio, false)
	}
	a, b, _ := strings.Cut(size, "x")
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	if err1 != nil || err2 != nil || !(x > 0 && y > 0) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return 0, 0
	}
	if f := float64(hi) / max(x, y); f < 1 {
		x, y = x*f, y*f
	}
	if f := float64(lo) / min(x, y); f > 1 {
		x, y = x*f, y*f
	}
	side := func(v float64) int { return min(max(int(math.Round(v)), lo), hi) }
	return side(x), side(y)
}

// cloudflareExtra are the fields of a model's own that the caller set, of
// names: numbers as numbers, those of a form too.
func cloudflareExtra(d drawing, names ...string) map[string]any {
	out := map[string]any{}
	for _, k := range names {
		v, ok := d.Extra[k]
		if !ok || k == "seed" && d.N > 1 {
			continue // the same seed would draw the same image n times
		}
		if d.Form {
			v = formValue(k, v, []string{"negative_prompt"})
		}
		out[k] = v
	}
	return out
}

// cloudflareDrawBody is d as Workers AI's model own takes it: takes is how
// (provider.CloudflareDraws). What it can't take is said before it is asked.
func (s *Server) cloudflareDrawBody(ctx context.Context, takes, own string, d drawing) (body []byte, contentType string, err error) {
	name := own[strings.LastIndex(own, "/")+1:]
	switch {
	case d.Mask != nil:
		return nil, "", errors.New(name + " takes no mask: say in the prompt what to change")
	case d.Markup != nil:
		return nil, "", errors.New(name + " takes no markup layer: say in the prompt what to change")
	case len(d.Images) > 0 && takes != provider.CloudflareFlux2:
		return nil, "", errors.New(name + " draws from a prompt alone, not from an image: pick a FLUX.2 model for that")
	case len(d.Images) > cloudflareRefs:
		return nil, "", fmt.Errorf("%s takes at most %d images", name, cloudflareRefs)
	}
	if takes != provider.CloudflareFlux2 {
		var req map[string]any
		if takes == provider.CloudflareFlux1 {
			req = cloudflareExtra(d, "steps")
		} else {
			hi := 2500
			fields := []string{"guidance", "seed", "num_steps"}
			if strings.HasPrefix(name, "phoenix") {
				hi, fields = 2048, append(fields, "negative_prompt")
			}
			req = cloudflareExtra(d, fields...)
			if w, h := cloudflareSize(d, 256, hi); w > 0 {
				req["width"], req["height"] = w, h
			}
		}
		req["prompt"] = d.Prompt
		body, err = json.Marshal(req)
		return body, "application/json", err
	}
	for i, pic := range d.Images {
		if pic.URL != "" {
			b, mt, err := s.fetchPicture(ctx, pic.URL)
			if err != nil {
				return nil, "", err
			}
			pic = picture{Mime: mt, Data: b}
		}
		if i == 0 {
			d.Images = append([]picture(nil), d.Images...) // the caller's stay as they are
		}
		d.Images[i] = pic
	}
	fields := []string{"guidance", "seed"}
	if strings.HasSuffix(name, "-dev") {
		fields = append(fields, "steps") // klein's are fixed
	}
	form := cloudflareExtra(d, fields...)
	form["prompt"] = d.Prompt
	if w, h := cloudflareSize(d, 256, 1920); w > 0 {
		form["width"], form["height"] = w, h
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, k := range []string{"prompt", "width", "height", "guidance", "seed", "steps"} {
		if v, ok := form[k]; ok {
			mw.WriteField(k, fieldText(v))
		}
	}
	for i, pic := range d.Images {
		if pic, err = cloudflareRef(pic); err != nil {
			return nil, "", fmt.Errorf("image %d: %w", i+1, err)
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="input_image_%d"; filename="image%d%s"`, i, i, extOf(pic.Mime)))
		h.Set("Content-Type", pic.Mime)
		part, _ := mw.CreatePart(h)
		part.Write(pic.Data)
	}
	mw.Close()
	return buf.Bytes(), mw.FormDataContentType(), nil
}

// fieldText is a JSON value as a form's field has it: a number with no
// exponent, a string as it is.
func fieldText(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// cloudflareRef is pic as FLUX.2 takes an image to draw from: a PNG or a
// JPEG, made smaller when a side is past cloudflareRefSide.
func cloudflareRef(pic picture) (picture, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(pic.Data))
	if err != nil {
		return pic, errors.New("not an image magpie can read")
	}
	long := max(cfg.Width, cfg.Height)
	if long <= cloudflareRefSide && (format == "png" || format == "jpeg") {
		pic.Mime = "image/" + format
		return pic, nil
	}
	if holds, ok := imageHolds(cfg, format); !ok || len(pic.Data)+holds > codexImageMaxBytes {
		return pic, errors.New("too large an image")
	}
	defer picturesHeld(cfg, format, pic.Data)()
	src, err := decodeImage(pic.Data, format)
	if err != nil {
		return pic, errors.New("not an image magpie can read")
	}
	if f := float64(cloudflareRefSide) / float64(long); f < 1 {
		fit := func(n int) int { return max(int(math.Round(float64(n)*f)), 1) }
		src = triangleResize(src, fit(cfg.Width), fit(cfg.Height))
	}
	var out bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&out, src, &jpeg.Options{Quality: 90})
		return picture{Mime: "image/jpeg", Data: out.Bytes()}, err
	}
	err = png.Encode(&out, src)
	return picture{Mime: "image/png", Data: out.Bytes()}, err
}

// drawCloudflare draws d with one of Workers AI's image models, asked once
// for each image.
func (s *Server) drawCloudflare(ctx context.Context, p provider.Provider, model string, d drawing) (drawn, int, error) {
	takes, url := p.DrawsOnCloudflare(model)
	if takes == "" {
		return drawn{}, http.StatusBadRequest, fmt.Errorf("magpie doesn't know how Workers AI's %s is asked to draw: pick a FLUX or Leonardo model", model)
	}
	body, ct, err := s.cloudflareDrawBody(ctx, takes, provider.UpstreamName(p, model), d)
	if err != nil {
		return drawn{}, http.StatusBadRequest, err
	}
	return s.eachDrawing(ctx, max(d.N, 1), func(ctx context.Context) (drawn, int, error) {
		b, code, err := s.send(ctx, p, url, ct, body, true)
		if err != nil {
			if said := provider.APIError(b, ""); said != "" {
				err = fmt.Errorf("%s: %d %s: %s", provider.HostOf(url), code, http.StatusText(code), said)
			}
			return drawn{}, code, err
		}
		return readCloudflareDrawing(url, b, code)
	})
}

// readCloudflareDrawing takes the image of an answer of /ai/run: the image
// itself, or its base64 in the envelope.
func readCloudflareDrawing(url string, b []byte, code int) (drawn, int, error) {
	if mt := http.DetectContentType(b); strings.HasPrefix(mt, "image/") {
		return drawn{Images: []picture{{Mime: mt, Data: b}}}, code, nil
	}
	var res struct {
		Success *bool `json:"success"`
		Result  struct {
			Image string `json:"image"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return drawn{}, http.StatusBadGateway, fmt.Errorf("%s's answer isn't Workers AI's: %v", provider.HostOf(url), err)
	}
	if res.Success != nil && !*res.Success {
		said := provider.APIError(b, "it said no more")
		return drawn{}, saidStatus(said), fmt.Errorf("%s: %s", provider.HostOf(url), said)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(res.Result.Image))
	if err != nil || len(raw) == 0 {
		return drawn{}, http.StatusBadGateway, fmt.Errorf("%s answered with no image", provider.HostOf(url))
	}
	return drawn{Images: []picture{{Mime: http.DetectContentType(raw), Data: raw}}}, code, nil
}
