package gateway

import (
	"bytes"
	"encoding/json"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// BenchmarkImageWalk is the walks a request with images in its history
// takes on each try: hasImage, textOnlyBody and a walk that reads every
// image's source (seenBody's, withDeepSeekFiles'), over a body no request
// holds (one a route rewrote), as the gateway walks one several times.
func BenchmarkImageWalk(b *testing.B) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Responses} {
		body := bytes.Clone(imageConversation(proto, "fake/m1", 8))
		b.Run(string(proto)+"/hasImage", func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for range b.N {
				if !hasImage(proto, body) {
					b.Fatal("no image found")
				}
			}
		})
		b.Run(string(proto)+"/textOnly", func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for range b.N {
				if out, _ := textOnlyBody(proto, body); len(out) >= len(body) {
					b.Fatal("nothing omitted")
				}
			}
		})
		b.Run(string(proto)+"/sources", func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for range b.N {
				n := 0
				walkImages(proto, body, func(im imageAt) (json.RawMessage, error) {
					n += len(im.Src)
					return nil, nil
				})
				if n == 0 {
					b.Fatal("no source read")
				}
			}
		})
	}
}

// TestImageWalkCopiesNoImage holds the walks that don't read an image's
// source to allocating far less than the body: asking whether a body has
// an image, or putting text in each image's place, copied every turn and
// block of a body no request holds, 2.5 and 6 times its size.
func TestImageWalkCopiesNoImage(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Responses, provider.Gemini} {
		var body []byte
		if proto == provider.Gemini {
			var parts []any
			for range 3 {
				parts = append(parts, map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": string(bytes.Repeat([]byte("QUJD"), 500_000))}}, map[string]any{"text": "look"})
			}
			body, _ = json.Marshal(map[string]any{"contents": []any{map[string]any{"role": "user", "parts": parts}, map[string]any{"role": "model", "parts": []any{map[string]any{"text": "ok"}}}, map[string]any{"role": "user", "parts": []any{map[string]any{"text": "go on"}}}}})
		} else {
			body = bytes.Clone(imageConversation(proto, "fake/m1", 3))
		}
		allocated := func(f func()) uint64 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			f()
			runtime.ReadMemStats(&b)
			return b.TotalAlloc - a.TotalAlloc
		}
		if n := allocated(func() {
			if !hasImage(proto, body) {
				t.Fatalf("%s: no image found", proto)
			}
		}); n > uint64(len(body)/4) {
			t.Errorf("%s: hasImage allocated %d bytes for a %d-byte body", proto, n, len(body))
		}
		if n := allocated(func() {
			if out, _ := textOnlyBody(proto, body); len(out) >= len(body) {
				t.Fatalf("%s: nothing omitted", proto)
			}
		}); n > uint64(len(body)/4) {
			t.Errorf("%s: textOnlyBody allocated %d bytes for a %d-byte body", proto, n, len(body))
		}
	}
}
