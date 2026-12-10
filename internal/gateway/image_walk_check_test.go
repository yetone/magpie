package gateway

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A walk over a request's images checks and hashes its body as a whole
// at most, never a turn, a block or a picture inside it again: those are
// values a decode of the body gave, valid by how they were got. Each
// decode inside another checked every byte of the pictures in it again,
// four times a walk, and the walk runs several times a try.
func TestImageWalkChecksNoPartAgain(t *testing.T) {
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
		var mu sync.Mutex
		var parts []int
		seen := func(data []byte) {
			if len(data) != len(body) {
				mu.Lock()
				parts = append(parts, len(data))
				mu.Unlock()
			}
		}
		validScanned.Store(&seen)
		validHashed.Store(&seen)
		n := 0
		walkImages(proto, body, func(im imageAt) (json.RawMessage, error) {
			n += len(im.Src)
			return nil, nil
		})
		validScanned.Store(nil)
		validHashed.Store(nil)
		if n < 3_000_000 {
			t.Errorf("%s: %d B of pictures read", proto, n)
		}
		if len(parts) > 0 {
			t.Errorf("%s: parts of the body checked or hashed again, of %v B", proto, parts)
		}
	}
}

// decodePart decodes a value as decodeJSON and decodeJSONView do.
func TestDecodePartAsDecodeJSON(t *testing.T) {
	raws := []string{`null`, ` {"a":[1,2,{"b":"c"}],"d":"é\n"} `, `"x\"y"`, `[1,"2",null,true]`, `{"url":"data:image/png;base64,QUJD"}`, `12.5e3`, ``, `  `}
	for _, raw := range raws {
		for _, mk := range []func() any{
			func() any { return new(json.RawMessage) },
			func() any { return new(map[string]json.RawMessage) },
			func() any { return new([]json.RawMessage) },
			func() any { return new(string) },
			func() any {
				return new(struct {
					URL string `json:"url"`
				})
			},
			func() any { return new(any) },
		} {
			for _, share := range []jsonShare{copyAll, shareRaw} {
				a, b := mk(), mk()
				ea, eb := decodePart(json.RawMessage(raw), a, share), decodeJSONIn([]byte(raw), b, share)
				if (ea == nil) != (eb == nil) || ea != nil && ea.Error() != eb.Error() || !reflect.DeepEqual(a, b) {
					t.Errorf("%q into %T: %v %v, want %v %v", raw, a, a, ea, b, eb)
				}
			}
		}
	}
}
