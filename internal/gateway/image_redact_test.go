package gateway

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// mailReader reads one email in any image.
type mailReader struct{}

func (mailReader) Name() string { return "test" }
func (mailReader) Read(*image.RGBA) ([]imgmask.Line, error) {
	return []imgmask.Line{{{Text: "li.wei@northwind-labs.io", Box: image.Rect(8, 8, 220, 28)}}}, nil
}

// rigentei on X: an image a request carried went to the vendor as it
// was, whatever its text said. With masking on, the email in a
// screenshot is covered before the request leaves; with no reader on the
// computer the image goes as written and the record says so, never that
// it was masked; with the strict choice the request is held back.
func TestImageInARequestIsMasked(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 240, 40))
	draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
	var pb bytes.Buffer
	if err := png.Encode(&pb, m); err != nil {
		t.Fatal(err)
	}
	shot := base64.StdEncoding.EncodeToString(pb.Bytes())

	var got atomic.Value
	var hit atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Add(1)
		b, _ := io.ReadAll(r.Body)
		got.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer up.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	body := `{"model":"fake/m1","messages":[{"role":"user","content":[{"type":"text","text":"what is this?"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + shot + `"}}]}]}`
	send := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		return rec
	}
	last := func() maskrec.Record {
		rs, _ := maskrec.List(0, 1, maskrec.Filter{})
		if len(rs) != 1 {
			t.Fatalf("records %+v", rs)
		}
		return rs[0]
	}
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}

	t.Run("covered", func(t *testing.T) {
		t.Cleanup(imgmask.SetEngine(mailReader{}))
		if rec := send(); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		sent, _ := got.Load().(string)
		if strings.Contains(sent, shot) || !strings.Contains(sent, "data:image/png;base64,") || !strings.Contains(sent, "what is this?") {
			t.Fatalf("sent %.300s", sent)
		}
		r := last()
		if r.N != 1 || len(r.Values) != 1 || r.Values[0].Kind != "EMAIL" || !r.Values[0].Image || r.Values[0].Action != "" {
			t.Fatalf("recorded %+v", r)
		}
	})

	t.Run("unread", func(t *testing.T) {
		t.Cleanup(imgmask.SetEngine(nil))
		if rec := send(); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if sent, _ := got.Load().(string); !strings.Contains(sent, shot) {
			t.Fatalf("sent %.300s", sent)
		}
		r := last()
		if r.N != 0 || len(r.Values) != 1 || r.Values[0].Action != maskrec.Unread || r.Values[0].Kind != "IMAGE" || len(r.Snips) != 0 {
			t.Fatalf("recorded %+v", r)
		}
	})

	t.Run("strict", func(t *testing.T) {
		if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true, RedactImagesStrict: true}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(imgmask.SetEngine(nil))
		before := hit.Load()
		rec := send()
		if rec.Code == 200 || !strings.Contains(rec.Body.String(), "image") {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if hit.Load() != before {
			t.Fatal("the vendor was sent the request")
		}
	})
}

// A long request's pictures are looked for when it says "image/" anywhere,
// with its slash escaped or not, and only then.
func TestLongBodyImagesAreMasked(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 240, 40))
	draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
	var pb bytes.Buffer
	if err := png.Encode(&pb, m); err != nil {
		t.Fatal(err)
	}
	shot := base64.StdEncoding.EncodeToString(pb.Bytes())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true, RedactModelOff: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(imgmask.SetEngine(mailReader{}))
	long := strings.Repeat("a long talk ", validMemoMin/10)
	for _, picture := range []string{"image/png", `image\/png`} {
		body := []byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"` + long + `"},{"type":"image_url","image_url":{"url":"data:` + picture + `;base64,` + shot + `"}}]}]}`)
		off := holdBodyScoped(body, nil)
		out, _, err := maskJSONHits(t.Context(), masking.Masker{}, body)
		off()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(out, []byte(shot)) || !bytes.Contains(out, []byte(long)) {
			t.Errorf("%s: went as it came", picture)
		}
	}
}
