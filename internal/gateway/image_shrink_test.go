package gateway

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// shrinkShot is a screenshot-like image of w by h in format, noisy
// enough that it is large as it comes, seeded so each is told apart.
func shrinkShot(t *testing.T, format string, w, h, seed int) string {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	x := uint32(seed*2654435761 + 1)
	for i := 0; i < len(m.Pix); i += 4 {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		p := i / 4
		m.Pix[i] = uint8(p%w*255/w) ^ uint8(x&0x1f)
		m.Pix[i+1] = uint8(p/w*255/h) ^ uint8(x>>8&0x1f)
		m.Pix[i+2] = uint8(x >> 16)
		m.Pix[i+3] = 255
	}
	var b bytes.Buffer
	var err error
	if format == "jpeg" {
		err = jpeg.Encode(&b, m, &jpeg.Options{Quality: 95})
	} else {
		err = png.Encode(&b, m)
	}
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// shrinkSeen is the size and format of an image's base64, failing when
// it can't be read.
func shrinkSeen(t *testing.T, b64 string) (image.Config, string) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("not base64: %v", err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("not an image: %v", err)
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("a %s that doesn't decode: %v", format, err)
	}
	return cfg, format
}

// shrinkFake saves provider id with only a proto URL, side its image
// size, on a fake that answers in proto and keeps every body.
func shrinkFake(t *testing.T, id string, proto provider.Protocol, side int) *[]string {
	t.Helper()
	var mu sync.Mutex
	var bodies []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		switch proto {
		case provider.Anthropic:
			io.WriteString(w, anthropicSSE("SEEN"))
		case provider.Responses:
			io.WriteString(w, responsesSSE("SEEN"))
		case provider.Gemini:
			io.WriteString(w, geminiSSE("SEEN"))
		default:
			io.WriteString(w, sse(
				`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"SEEN"}}]}`,
				`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`,
				`data: [DONE]`))
		}
	}))
	t.Cleanup(up.Close)
	p := provider.Provider{ID: id, Name: id, Key: "k", Models: []string{"m1"}, ImageSide: side}
	switch proto {
	case provider.Anthropic:
		p.Anthropic = up.URL + "/v1"
	case provider.Responses:
		p.Responses = up.URL + "/v1"
	case provider.Gemini:
		p.Gemini = up.URL + "/v1beta"
	default:
		p.Chat = up.URL + "/v1"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	return &bodies
}

// shrinkSent is each inline image's base64 in a body sent in proto, in
// order, with the media type it was named.
func shrinkSent(t *testing.T, proto provider.Protocol, body string) (data, mimes []string) {
	t.Helper()
	walk := func(v gjson.Result) {}
	walk = func(v gjson.Result) {
		switch {
		case v.IsObject():
			if u := v.Get("image_url"); u.Exists() {
				if u.IsObject() {
					u = u.Get("url")
				}
				mime, b64, ok := strings.Cut(strings.TrimPrefix(u.String(), "data:"), ";base64,")
				if ok {
					data, mimes = append(data, b64), append(mimes, mime)
				}
				return
			}
			if s := v.Get("source"); v.Get("type").String() == "image" && s.Get("type").String() == "base64" {
				data, mimes = append(data, s.Get("data").String()), append(mimes, s.Get("media_type").String())
				return
			}
			for _, k := range []string{"inlineData", "inline_data"} {
				if d := v.Get(k); d.IsObject() {
					data, mimes = append(data, d.Get("data").String()), append(mimes, d.Get("mimeType").String()+d.Get("mime_type").String())
					return
				}
			}
			v.ForEach(func(_, c gjson.Result) bool { walk(c); return true })
		case v.IsArray():
			v.ForEach(func(_, c gjson.Result) bool { walk(c); return true })
		}
	}
	walk(gjson.Parse(body))
	return data, mimes
}

// shrinkChat is a chat conversation whose earlier user turn has a PNG
// screenshot and whose latest has a JPEG photo, both data URLs.
func shrinkChat(model, pngShot, jpegShot string) string {
	return fmt.Sprintf(`{"model":%q,"stream":true,"messages":[`+
		`{"role":"user","content":[{"type":"text","text":"the first screen"},{"type":"image_url","image_url":{"url":"data:image/png;base64,%s"}}]},`+
		`{"role":"assistant","content":"seen it"},`+
		`{"role":"user","content":[{"type":"text","text":"and this photo"},{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,%s"}}]}]}`,
		model, pngShot, jpegShot)
}

// A provider given an image size gets every image of the conversation,
// the earlier turn's and the latest's, fitted to it and smaller, each
// still an image its media type names, in each wire format: the request
// a relay strict about its bytes turned away (loved0ln on X). One with
// none set gets every image byte for byte as the agent sent it.
func TestImageSizeShrinksEveryWireFormat(t *testing.T) {
	pngShot := shrinkShot(t, "png", 1400, 900, 1)
	jpegShot := shrinkShot(t, "jpeg", 1600, 1200, 2)
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic, provider.Gemini} {
		t.Run(string(proto), func(t *testing.T) {
			fresh(t)
			on := shrinkFake(t, "small", proto, 1024)
			off := shrinkFake(t, "whole", proto, 0)
			s := New()
			for _, id := range []string{"small", "whole"} {
				if rec := postCapChat(t, s, shrinkChat(id+"/m1", pngShot, jpegShot)); rec.Code != 200 {
					t.Fatalf("%s: %d %s", id, rec.Code, rec.Body.String())
				}
			}
			if len(*on) != 1 || len(*off) != 1 {
				t.Fatalf("asked %d and %d times, want once each", len(*on), len(*off))
			}
			// none set: the images go byte for byte
			was, _ := shrinkSent(t, proto, (*off)[0])
			if len(was) != 2 || was[0] != pngShot || was[1] != jpegShot {
				t.Fatalf("with no image size the images were changed (%d sent)", len(was))
			}
			got, mimes := shrinkSent(t, proto, (*on)[0])
			if len(got) != 2 {
				t.Fatalf("%d images sent, not 2: %.400s", len(got), (*on)[0])
			}
			for i, came := range []string{pngShot, jpegShot} {
				cfg, format := shrinkSeen(t, got[i])
				if max(cfg.Width, cfg.Height) > 1024 {
					t.Errorf("image %d sent at %dx%d, past 1024", i, cfg.Width, cfg.Height)
				}
				if len(got[i]) >= len(came) {
					t.Errorf("image %d sent at %d bytes, no smaller than %d", i, len(got[i]), len(came))
				}
				if mimes[i] != "image/"+format {
					t.Errorf("image %d is a %s named %q", i, format, mimes[i])
				}
			}
			if !strings.Contains((*on)[0], "the first screen") || !strings.Contains((*on)[0], "and this photo") {
				t.Error("the conversation's text was lost")
			}
		})
	}
}

// imagesShrunk leaves a body with no image size the same bytes; with one,
// an image at a URL and a small one go as they came, and the rest of the
// body is byte for byte what it was, the image's data aside; a Code
// Assist request's images, inside its envelope, are fitted too.
func TestImagesShrunkLeavesTheRest(t *testing.T) {
	photo := shrinkShot(t, "jpeg", 2400, 1600, 3)
	tiny := shrinkShot(t, "png", 40, 30, 4)
	bodies := map[provider.Protocol]string{
		provider.Chat: `{"model":"m","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}},` +
			`{"type":"image_url","image_url":{"url":"data:image/png;base64,` + tiny + `"}},{"type":"image_url","image_url":"data:image/jpeg;base64,` + photo + `"}]}]}`,
		provider.Responses: `{"model":"m","input":[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"https://example.com/a.png"},` +
			`{"type":"input_image","image_url":"data:image/jpeg;base64,` + photo + `","detail":"high"}]},` +
			`{"type":"function_call_output","call_id":"c","output":[{"type":"input_image","image_url":"data:image/jpeg;base64,` + photo + `"}]}]}`,
		provider.Anthropic: `{"model":"m","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"` + photo + `"}}]},` +
			`{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}}]}]}`,
		provider.Gemini:     `{"contents":[{"role":"user","parts":[{"inline_data":{"mime_type":"image/jpeg","data":"` + photo + `"}},{"fileData":{"mimeType":"image/png","fileUri":"gs://b/a.png"}}]}]}`,
		provider.CodeAssist: `{"model":"m","project":"p","request":{"contents":[{"role":"user","parts":[{"text":"look"},{"inlineData":{"mimeType":"image/jpeg","data":"` + photo + `"}}]}]}}`,
	}
	for proto, body := range bodies {
		t.Run(string(proto), func(t *testing.T) {
			if got := imagesShrunk(t.Context(), provider.Provider{ID: "x"}, proto, []byte(body)); string(got) != body {
				t.Fatal("with no image size the body was changed")
			}
			got := string(imagesShrunk(t.Context(), provider.Provider{ID: "x", ImageSide: 768}, proto, []byte(body)))
			if got == body {
				t.Fatal("the photo was sent whole")
			}
			if strings.Contains(got, photo) {
				t.Error("a copy of the photo was sent whole")
			}
			// the photo's data put back, the body is what it was: the
			// URL images, the small one and every other byte untouched
			small := ""
			for _, d := range strings.Split(got, `"`) {
				if len(d) > 1000 && d != tiny && !strings.HasPrefix(d, "data:") {
					small = d
				} else if strings.HasPrefix(d, "data:image/jpeg;base64,") {
					small = strings.TrimPrefix(d, "data:image/jpeg;base64,")
				}
				if small != "" {
					break
				}
			}
			if small == "" {
				t.Fatalf("no fitted image found: %.300s", got)
			}
			if cfg, _ := shrinkSeen(t, small); max(cfg.Width, cfg.Height) > 768 {
				t.Errorf("fitted to %dx%d, past 768", cfg.Width, cfg.Height)
			}
			if back := strings.ReplaceAll(got, small, photo); back != body {
				t.Errorf("more than the photo changed:\n%.300s\nwas\n%.300s", back, body)
			}
		})
	}
}

// An image that wouldn't come out smaller goes as it came: a PNG with
// clear parts within the size, written again only as PNG.
func TestImageSizeNeverGrowsAnImage(t *testing.T) {
	// noise, too much to fit under shrinkLeast and nothing PNG can
	// write smaller again
	m := image.NewNRGBA(image.Rect(0, 0, 600, 400))
	x := uint32(7)
	for i := range m.Pix {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		m.Pix[i] = uint8(x)
	}
	m.Set(0, 0, color.NRGBA{0, 0, 0, 0})
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	if b.Len() <= shrinkLeast {
		t.Fatalf("%d bytes is small enough to go as it came anyway", b.Len())
	}
	b64 := base64.StdEncoding.EncodeToString(b.Bytes())
	if e := shrinkRefit(b64, imageLimits{side: 1024, patches: shrinkPatches}); e.data != nil {
		t.Fatalf("written again as %s at %d bytes, from %d", e.mime, len(e.data), b.Len())
	}
}
