package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

// picturesAt has publicClient answer every URL with img, and counts the
// downloads.
func picturesAt(t *testing.T, img []byte) *atomic.Int32 {
	t.Helper()
	n := &atomic.Int32{}
	client := publicClient
	publicClient = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		n.Add(1)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(img)), Request: r}, nil
	})}
	t.Cleanup(func() { publicClient = client })
	return n
}

// TestEditsPicturesByURLAreBounded: the images an edit names by URL are
// downloaded for a vendor that takes only files, each up to 64 MB and all
// held at once, so how many are is bounded, and one named twice is
// downloaded once.
func TestEditsPicturesByURLAreBounded(t *testing.T) {
	s, e := easeled(t)
	asked := picturesAt(t, pngBytes)
	edit := func(n, distinct int) (int, string) {
		var imgs []map[string]string
		for i := range n {
			imgs = append(imgs, map[string]string{"image_url": fmt.Sprintf("http://files.test/%d.png", i%distinct)})
		}
		b, _ := json.Marshal(map[string]any{"model": "art/gpt-image-1", "prompt": "both", "images": imgs})
		asked.Store(0)
		code, _, raw := postImages(t, s, "/v1/images/edits", "application/json", string(b))
		return code, raw
	}
	if code, raw := edit(300, 300); code != 400 || asked.Load() != 0 || !strings.Contains(raw, "300 images") {
		t.Errorf("300 images: %d, %d downloaded: %.300s", code, asked.Load(), raw)
	}
	n := len(e.got("/v1/images/edits"))
	if code, raw := edit(6, 2); code != 200 || asked.Load() != 2 {
		t.Errorf("two images named three times each: %d, %d downloaded: %.300s", code, asked.Load(), raw)
	}
	sent := e.got("/v1/images/edits")
	if len(sent) != n+1 || strings.Count(sent[n], string(pngBytes)) != 6 {
		t.Errorf("the vendor wasn't sent the six")
	}
}

// TestURLImagesKeptAreBounded: the images downloaded for the interactive
// mode are kept for the turns after by how much they are, not only how
// many: 32 of up to 64 MB each stayed for as long as magpie ran.
func TestURLImagesKeptAreBounded(t *testing.T) {
	fresh(t)
	clearKept := func() {
		urlImageBytes.Lock()
		clear(urlImageBytes.got)
		urlImageBytes.keys = nil
		urlImageBytes.Unlock()
	}
	clearKept()
	t.Cleanup(clearKept)
	img := make([]byte, 4<<20)
	copy(img, "\x89PNG\r\n\x1a\n")
	asked := picturesAt(t, img)
	turn := func(from, n int) []Message {
		var parts []Part
		for i := range n {
			parts = append(parts, Part{Kind: Image, URL: fmt.Sprintf("http://files.test/%d.png", from+i)})
		}
		msgs := []Message{{Role: "user", Parts: parts}}
		if err := fetchURLImages(context.Background(), msgs); err != nil {
			t.Fatal(err)
		}
		for i, p := range msgs[0].Parts {
			if p.MediaType != "image/png" || len(p.Data) != base64.StdEncoding.EncodedLen(len(img)) {
				t.Fatalf("image %d: %q, %d bytes", i, p.MediaType, len(p.Data))
			}
		}
		return msgs
	}
	for i := range 3 {
		turn(i*10, 10)
	}
	kept := 0
	urlImageBytes.Lock()
	for _, p := range urlImageBytes.got {
		kept += len(p.Data)
	}
	if len(urlImageBytes.got) != len(urlImageBytes.keys) {
		t.Errorf("%d kept, %d keys", len(urlImageBytes.got), len(urlImageBytes.keys))
	}
	urlImageBytes.Unlock()
	if kept > 80<<20 {
		t.Errorf("%d MB of images are kept", kept>>20)
	}
	// the last ones are still there for the next turn
	asked.Store(0)
	if turn(28, 2); asked.Load() != 0 {
		t.Errorf("%d of the last two images were downloaded again", asked.Load())
	}
}
