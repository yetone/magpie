package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// scriptedPicture is SVG whose script a browser runs when it opens the
// picture on its own, and asks the gateway from the gateway's own address.
const scriptedPicture = `<svg xmlns="http://www.w3.org/2000/svg"><script>fetch("/v1/models")</script></svg>`

// pixelsPlain: a browser that opens this file on its own runs nothing of it
// on the gateway's address: its type is one a browser only draws or plays,
// or the answer is sandboxed.
func pixelsPlain(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	h := rec.Header()
	if rec.Code != 200 || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%s: %d %v", what, rec.Code, h)
	}
	csp := h.Get("Content-Security-Policy")
	if strings.Contains(csp, "sandbox") && strings.Contains(csp, "default-src 'none'") {
		return
	}
	plain := []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp", "image/heic", "image/heif", "image/tiff", "image/x-icon", "video/mp4"}
	if ct := h.Get("Content-Type"); !slices.Contains(plain, ct) || csp != "" {
		t.Errorf("%s: served as %q with the policy %q: a browser may run it as the gateway's own page", what, ct, csp)
	}
}

// The type of a drawn picture is the vendor's word where the bytes don't
// say. Chromium and WebKit run the script of an SVG served as
// "image/SVG+xml", and Chromium that of HTML served as "image/png,
// text/html"; either was the type the picture's link was served with, on
// the address where a page asks the gateway without a key.
func TestDrawnPictureRunsNothing(t *testing.T) {
	const page = `<!doctype html><script>fetch("/v1/models")</script>`
	fresh(t)
	var mu sync.Mutex
	var said, drew string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"created": 1, "data": []any{map[string]string{
			"b64_json": base64.StdEncoding.EncodeToString([]byte(drew)), "media_type": said}}})
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "art", Name: "Art", Chat: up.URL + "/v1", Key: "key", Models: []string{"text", "gpt-image-1"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	h := lanGuard(s.Handler())
	for _, c := range []struct{ said, drew, served string }{
		{"image/svg+xml", scriptedPicture, "image/svg+xml"},
		{"image/SVG+xml", scriptedPicture, "image/svg+xml"},
		{" image/Svg+Xml; charset=utf-8", scriptedPicture, "image/svg+xml"},
		{"image/png, text/html", page, "image/png"},
		{"image/png,image/svg+xml", scriptedPicture, "image/png"},
		{"image/x-of-its-own+xml", scriptedPicture, "image/x-of-its-own+xml"},
		{"text/html", page, "image/png"},
		{"image/HEIC", "no picture Go knows", "image/heic"},
		{"image/svg+xml", string(pngBytes), "image/png"},
	} {
		mu.Lock()
		said, drew = c.said, c.drew
		mu.Unlock()
		m := readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateImageTool, map[string]any{"prompt": "a magpie"})))
		if m.Result.IsError || len(m.Result.Content) == 0 {
			t.Fatalf("%s: %+v", c.said, m)
		}
		urls := urlsIn(m.Result.Content[0].Text)
		if len(urls) != 1 {
			t.Fatalf("%s: %q", c.said, m.Result.Content[0].Text)
		}
		got := imageGet(h, "127.0.0.1:5000", urls[0], openedBy...)
		pixelsPlain(t, c.said, got)
		if ct := got.Header().Get("Content-Type"); ct != c.served || got.Body.String() != c.drew {
			t.Errorf("%s: served as %q, want %q: %.80q", c.said, ct, c.served, got.Body.String())
		}
	}
}

// The link is judged by what the file is said to be, whoever kept it: what
// isn't known to be pixels alone is sandboxed, and a picture or a video a
// browser only shows goes without a policy.
func TestKeptFileOfAnotherTypeRunsNothing(t *testing.T) {
	s, _ := easeled(t)
	h := lanGuard(s.Handler())
	s.imageStore.mu.Lock()
	if s.imageStore.files == nil {
		s.imageStore.files = map[string]*imageFile{}
	}
	s.imageStore.mu.Unlock()
	for _, mt := range []string{
		"image/SVG+xml", " image/svg+xml", "image/png, text/html", "image/x+xml", "video/mp4, text/html", "text/html", "",
		"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "video/mp4",
	} {
		s.imageStore.mu.Lock()
		s.imageStore.files["a"] = &imageFile{mime: mt, mem: []byte(scriptedPicture), size: len(scriptedPicture), made: time.Now()}
		s.imageStore.mu.Unlock()
		pixelsPlain(t, mt, imageGet(h, "127.0.0.1:5000", "http://127.0.0.1:3425"+ImageMCPFiles+"a", openedBy...))
	}
}

// A picture's data: URL names its type, which an edit writes at the head of
// the picture's part. Line breaks in it wrote more headers there: a second
// name for the part, which one parser reads and another doesn't.
func TestPictureTypeWritesNoHeader(t *testing.T) {
	s, e := easeled(t)
	b64 := base64.StdEncoding.EncodeToString(pngBytes)
	for _, meta := range []string{
		"image/png\r\nContent-Disposition: form-data; name=\"model\"\r\nX-More: 1",
		"image/png\nX-More: 1",
		"image/PNG; charset=binary",
		"",
	} {
		body, _ := json.Marshal(map[string]any{"model": "art/gpt-image-1", "prompt": "bluer",
			"image": "data:" + meta + ";base64," + b64, "mask": "data:" + meta + ";base64," + b64})
		code, _, raw := postImages(t, s, "/v1/images/edits", "application/json", string(body))
		if code != 200 {
			t.Fatalf("%q: %d %s", meta, code, raw)
		}
		e.mu.Lock()
		ct := e.ct["/v1/images/edits"]
		e.mu.Unlock()
		sent := e.got("/v1/images/edits")
		_, params, err := mime.ParseMediaType(ct)
		if err != nil {
			t.Fatal(err)
		}
		mr := multipart.NewReader(bytes.NewReader([]byte(sent[len(sent)-1])), params["boundary"])
		pictures := 0
		for {
			p, err := mr.NextRawPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%q: %v", meta, err)
			}
			if p.FileName() == "" {
				continue
			}
			pictures++
			if len(p.Header) != 2 || len(p.Header.Values("Content-Disposition")) != 1 || p.Header.Get("Content-Type") != "image/png" {
				t.Errorf("%q: the %s part's head is %v", meta, p.FormName(), p.Header)
			}
		}
		if pictures != 2 {
			t.Errorf("%q: %d pictures were sent", meta, pictures)
		}
	}
}

// An error passed on in the vendor's shape keeps its Content-Type where that
// says json, as "text/html; json" does, and the words in it are the
// vendor's, or the request's own said back.
func TestKeptErrorRunsNothing(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	up.answer = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		w.Header().Set("Content-Type", "text/html; json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"message":"<script>fetch('/v1/models')</script>","type":"invalid_request_error"}}`)
		return true
	}
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"m"}})
	rec := nativeDo(nativeServe(t), "POST", "http://127.0.0.1:3425/v1/chat/completions", "127.0.0.1:50000",
		`{"model":"vendor/m","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "/v1/models") {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	runsNothing(t, "a kept error", rec)
}
