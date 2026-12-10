package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// pictureBytes is a small picture written as format: noisy, so its
// compressed data spans more than a few bytes.
func pictureBytes(t *testing.T, format string) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.NRGBA{uint8(x * 37 % 256), uint8(y * 53 % 256), uint8((x ^ y) * 11 % 256), 255})
		}
	}
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 80})
	case "gif":
		err = gif.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// cutPNG is the reporter's picture's kind: a PNG whose bytes end before
// its IEND chunk (the last 12 bytes).
func cutPNG(t *testing.T) []byte {
	p := pictureBytes(t, "png")
	if string(p[len(p)-8:len(p)-4]) != "IEND" {
		t.Fatal("the fixture's PNG doesn't end in IEND")
	}
	return p[:len(p)-12]
}

// webpBytes is a RIFF/WEBP file's frame around a payload of n bytes: the
// sizes are what is judged, not the picture.
func webpBytes(n int) []byte {
	b := []byte("RIFF\x00\x00\x00\x00WEBPVP8L")
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	b = append(b, bytes.Repeat([]byte{0x2f}, n)...)
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))
	return b
}

func pictureURL(mime string, raw []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
}

func TestImageBroken(t *testing.T) {
	pngOK, jpegOK, gifOK := pictureBytes(t, "png"), pictureBytes(t, "jpeg"), pictureBytes(t, "gif")
	b64 := base64.StdEncoding.EncodeToString
	wrapped := b64(cutPNG(t))
	wrapped = wrapped[:76] + "\n" + wrapped[76:]
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"a whole PNG", pictureURL("image/png", pngOK), false},
		{"a PNG cut before IEND", pictureURL("image/png", cutPNG(t)), true},
		{"a PNG cut in its data", pictureURL("image/png", pngOK[:len(pngOK)/2]), true},
		{"a PNG cut after its IHDR", pictureURL("image/png", pngOK[:40]), true},
		{"a PNG cut in its IHDR: not judged", pictureURL("image/png", pngOK[:20]), false},
		{"a PNG's signature alone: not judged", "data:image/png;base64,iVBORw0KGgo=", false},
		{"a JPEG's first bytes alone: not judged", pictureURL("image/jpeg", jpegOK[:5]), false},
		{"a JPEG cut in its first segment: not judged", pictureURL("image/jpeg", jpegOK[:12]), false},
		{"a PNG cut short, unpadded base64", "data:image/png;base64," + strings.TrimRight(b64(pngOK[:len(pngOK)-13]), "="), true},
		{"a PNG cut short, sent as JPEG", pictureURL("image/jpeg", cutPNG(t)), true},
		{"a PNG with bytes after IEND", pictureURL("image/png", append(append([]byte{}, pngOK...), 0, 0, 0)), false},
		{"no bytes", "data:image/png;base64,", true},
		{"a whole JPEG", pictureURL("image/jpeg", jpegOK), false},
		{"a JPEG cut short", pictureURL("image/jpeg", jpegOK[:len(jpegOK)*2/3]), true},
		{"a JPEG with a video after it", pictureURL("image/jpeg", append(append([]byte{}, jpegOK...), bytes.Repeat([]byte("ftypmp42"), 2000)...)), false},
		{"a whole GIF", pictureURL("image/gif", gifOK), false},
		{"a GIF cut short", pictureURL("image/gif", gifOK[:len(gifOK)-40]), true},
		{"a whole WebP", pictureURL("image/webp", webpBytes(300)), false},
		{"a WebP cut short", pictureURL("image/webp", webpBytes(300)[:200]), true},
		{"bytes of no format it knows", pictureURL("image/png", []byte("not a picture at all, as text")), false},
		{"base64 broken over lines", "data:image/png;base64," + wrapped, false},
		{"a URL", "https://example.com/a.png", false},
		{"no source", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := imageBroken(c.src); got != c.want {
				t.Fatalf("broken %v, want %v", got, c.want)
			}
		})
	}
}

// TestBrokenImageGoesAsText: in each protocol's request, a PNG cut before
// its IEND, the user's or a tool's, goes as a line of text, and a whole
// one beside it as it came. A request with no broken image keeps its
// bytes.
func TestBrokenImageGoesAsText(t *testing.T) {
	cut := base64.StdEncoding.EncodeToString(cutPNG(t))
	whole := base64.StdEncoding.EncodeToString(pictureBytes(t, "png"))
	bodies := map[provider.Protocol]func(a, b string) string{
		provider.Anthropic: func(a, b string) string {
			return `{"model":"m","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + a + `"}},{"type":"text","text":"what is this"}]},` +
				`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{}}]},` +
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + b + `"}}]}]}]}`
		},
		provider.Chat: func(a, b string) string {
			return `{"model":"m","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,` + a + `"}},{"type":"text","text":"what is this"}]},` +
				`{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,` + b + `"}}]}]}`
		},
		provider.Responses: func(a, b string) string {
			return `{"model":"m","input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + a + `"},{"type":"input_text","text":"what is this"}]},` +
				`{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + b + `"}]}]}`
		},
		provider.Gemini: func(a, b string) string {
			return `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"image/png","data":"` + a + `"}},{"text":"what is this"}]},` +
				`{"role":"user","parts":[{"inlineData":{"mimeType":"image/png","data":"` + b + `"}}]}]}`
		},
	}
	for proto, body := range bodies {
		t.Run(string(proto), func(t *testing.T) {
			for _, order := range [][2]string{{cut, whole}, {whole, cut}} {
				in := []byte(body(order[0], order[1]))
				out := brokenImagesOut(proto, in)
				if !json.Valid(out) {
					t.Fatalf("not JSON: %s", out)
				}
				s := string(out)
				// the cut PNG's base64 begins the whole one's: it is
				// looked for with the quote that ends it
				if strings.Contains(s, cut+`"`) {
					t.Fatalf("the cut PNG went: %.300s", s)
				}
				if !strings.Contains(s, whole) {
					t.Fatalf("the whole PNG is gone: %.300s", s)
				}
				if strings.Count(s, imageUnreadable) != 1 {
					t.Fatalf("no text in the cut PNG's place: %.300s", s)
				}
			}
			in := []byte(body(whole, whole))
			if out := brokenImagesOut(proto, in); !bytes.Equal(out, in) {
				t.Fatal("a request with no broken image was written again")
			}
		})
	}
}

// TestImageUnreadableNamesNobody: the text goes to the vendor as part of
// the prompt, so it names neither magpie nor any vendor or model.
func TestImageUnreadableNamesNobody(t *testing.T) {
	l := strings.ToLower(imageUnreadable)
	for _, name := range []string{"magpie", "copilot", "github", "gemini", "google", "claude", "anthropic", "openai", "gpt", "codex", "vendor", "provider", "gateway", "proxy"} {
		if strings.Contains(l, name) {
			t.Fatalf("%q names %q", imageUnreadable, name)
		}
	}
}

// TestCutPNGReachesCopilotAsText is the report through the gateway: Claude
// Code's conversation on Copilot's Gemini holds a PNG cut before its IEND,
// which Copilot answers 400 "invalid request body". The turn is answered:
// the picture goes as a line of text, the rest as it was.
func TestCutPNGReachesCopilotAsText(t *testing.T) {
	cut := base64.StdEncoding.EncodeToString(cutPNG(t))
	var sent []string
	var refused atomic.Int32
	copilotTurnFake(t, map[string]string{"gemini-3.8-flash": `["/chat/completions"]`}, nil,
		func(m string, b []byte) bool {
			if bytes.Contains(b, []byte(cut[:200])) {
				refused.Add(1)
				return true
			}
			return false
		}, "invalid request body", http.StatusBadRequest, &sent)
	req := `{"model":"copilot/gemini-3.8-flash","max_tokens":100,"messages":[` +
		`{"role":"user","content":[{"type":"text","text":"read the screenshot"}]},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Read","input":{"file_path":"/tmp/shot.png"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + cut + `"}}]},{"type":"text","text":"what does it say?"}]}]}`
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(req)))
	if rec.Code != http.StatusOK || refused.Load() != 0 {
		t.Fatalf("%d, refused %d times: %s", rec.Code, refused.Load(), rec.Body.String())
	}
	if len(sent) != 1 || !strings.Contains(sent[0], imageUnreadable) || !strings.Contains(sent[0], "what does it say?") {
		t.Fatalf("sent %q", sent)
	}
}

// TestCopilotBareUnderWindowIsNoOverflowToClaudeCode: Copilot's bare 400
// for a Gemini turn under the model's window reaches Claude Code as the
// invalid request it is, not "prompt is too long", which had it compact,
// and its compaction refused the same way (yuushabu_buyinn on X).
func TestCopilotBareUnderWindowIsNoOverflowToClaudeCode(t *testing.T) {
	var sent []string
	copilotTurnFake(t, map[string]string{"gemini-3.8-flash": `["/chat/completions"]`}, nil,
		func(string, []byte) bool { return true }, "invalid request body", http.StatusBadRequest, &sent)
	var p *provider.Provider
	for _, e := range provider.Served() {
		if e.ID == "copilot/gemini-3.8-flash" {
			p = e.Provider
		}
	}
	if p == nil {
		t.Fatal("Copilot serves no gemini-3.8-flash")
	}
	if err := provider.SetContext(*p, "gemini-3.8-flash", 2000); err != nil {
		t.Fatal(err)
	}
	// about 1750 tokens of the 2000 window: past 0.8 of it, under it
	text := strings.Repeat("word ", 1400)
	req := `{"model":"copilot/gemini-3.8-flash","max_tokens":100,"messages":[{"role":"user","content":"` + text + `"}]}`
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(req)))
	body := rec.Body.String()
	if rec.Code != http.StatusBadRequest || overflowTold(body) || !strings.Contains(body, "invalid request body") || !strings.Contains(body, "invalid_request_error") {
		t.Fatalf("%d %s", rec.Code, body)
	}
}
