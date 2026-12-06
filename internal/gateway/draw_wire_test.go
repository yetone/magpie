package gateway

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A drawing names the model as the user said the vendor knows it (magpie
// model wire, or the id a rename kept), as a chat does: nice-cm's relay
// lists "image-2.6", renamed in magpie to gpt-image-2.6, and every draw went
// out as gpt-image-2.6 (#8958). What magpie decides by (the route, the
// size) still reads the model's own id.
func TestDrawingSendsTheWireName(t *testing.T) {
	fresh(t)
	type sent struct{ path, model string }
	var mu sync.Mutex
	var got []sent
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		model := ""
		if mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "multipart/form-data" {
			if form, err := multipart.NewReader(r.Body, params["boundary"]).ReadForm(1 << 20); err == nil && len(form.Value["model"]) > 0 {
				model = form.Value["model"][0]
			}
		} else {
			var b struct {
				Model string `json:"model"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			model = b.Model
		}
		mu.Lock()
		got = append(got, sent{r.URL.Path, model})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/chat/completions"):
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","images":[{"image_url":{"url":"data:image/png;base64,aW1hZ2U="}}]}}]}`)
		case strings.Contains(r.URL.Path, ":generateContent"):
			io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aW1hZ2U="}}]}}]}`)
		default:
			io.WriteString(w, `{"data":[{"b64_json":"aW1hZ2U="}]}`)
		}
	}))
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "key", Models: []string{"gpt-image-2.6", "gemini-3-pro-image"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	for ref, wire := range map[string]string{"relay/gpt-image-2.6": "image-2.6", "relay/gemini-3-pro-image": "nano-banana-pro"} {
		if err := provider.SetUpstreamName(ref, wire); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	edit := drawing{Prompt: "edit", N: 1, Images: []picture{{Mime: "image/png", Data: []byte("png")}}}
	for _, c := range []struct {
		name string
		draw func() (drawn, int, error)
		want sent
	}{
		{"images generations", func() (drawn, int, error) {
			return s.drawImages(context.Background(), p, "gpt-image-2.6", drawing{Prompt: "a cat", N: 1})
		}, sent{"/v1/images/generations", "image-2.6"}},
		{"images edits", func() (drawn, int, error) {
			return s.drawImages(context.Background(), p, "gpt-image-2.6", edit)
		}, sent{"/v1/images/edits", "image-2.6"}},
		{"chat", func() (drawn, int, error) {
			return s.drawChat(context.Background(), p, "gemini-3-pro-image", drawing{Prompt: "a cat", N: 1})
		}, sent{"/v1/chat/completions", "nano-banana-pro"}},
		{"gemini", func() (drawn, int, error) {
			return s.drawGemini(context.Background(), p, "gemini-3-pro-image", drawing{Prompt: "a cat", N: 1})
		}, sent{"/v1/models/nano-banana-pro:generateContent", ""}},
		{"ark", func() (drawn, int, error) {
			return s.drawArk(context.Background(), p, "gpt-image-2.6", drawing{Prompt: "a cat", N: 1})
		}, sent{"/v1/images/generations", "image-2.6"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			mu.Lock()
			got = nil
			mu.Unlock()
			out, code, err := c.draw()
			if err != nil || code != http.StatusOK || len(out.Images) != 1 {
				t.Fatalf("draw = %d images, %d, %v", len(out.Images), code, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("sent %+v, want %+v", got, c.want)
			}
		})
	}
}
