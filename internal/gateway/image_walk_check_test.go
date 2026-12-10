package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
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
		// a Responses body with a picture at detail original, for
		// originalAsHigh's walk
		orig := bytes.Replace(body, []byte(`"input_image"`), []byte(`"input_image","detail":"original"`), 1)
		var mu sync.Mutex
		var parts []int
		seen := func(data []byte) {
			if len(data) != len(body) && len(data) != len(orig) {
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
			if proto != provider.Gemini {
				dsInlineImage(proto, im) // reads the block's detail
			}
			return nil, nil
		})
		if proto == provider.Responses {
			if out := originalAsHigh(orig); !bytes.Contains(out, []byte(`"detail":"high"`)) {
				t.Errorf("responses: original not sent as high")
			}
		}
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

// withDeepSeekFiles hashes each picture once a try and gives each block
// its own picture's file: one sent twice gets the same file both times,
// one at detail low is skipped by both walks and stays inline, and the
// one after it still gets its own.
func TestDeepSeekFilesEachBlockItsOwn(t *testing.T) {
	s, u := dsSetup(t)
	png3 := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nthird image"))
	block := func(img, detail string) string {
		return `{"type":"image_url","image_url":{"url":"data:image/png;base64,` + img + `"` + detail + `}}`
	}
	body := `{"model":"deepseek/deepseek-flash","stream":false,"messages":[{"role":"user","content":[` +
		block(dsPNG1, "") + `,` + block(dsPNG2, `,"detail":"low"`) + `,` + block(png3, "") + `,` + block(dsPNG1, "") + `]}]}`
	for turn := range 2 {
		if code, reply := postTo(t, s, "/v1/chat/completions", body); code != 200 {
			t.Fatalf("turn %d: %d %s", turn, code, reply)
		}
		var sent struct {
			Messages []struct {
				Content []map[string]json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		got := u.last("/v1/chat/completions")
		if err := json.Unmarshal([]byte(got), &sent); err != nil || len(sent.Messages) != 1 || len(sent.Messages[0].Content) != 4 {
			t.Fatalf("turn %d: sent %s (%v)", turn, got, err)
		}
		c := sent.Messages[0].Content
		file := func(i int) string {
			var id string
			json.Unmarshal(c[i]["file_id"], &id)
			return id
		}
		if file(0) == "" || file(0) != file(3) || file(2) == "" || file(2) == file(0) {
			t.Errorf("turn %d: files %q %q %q: %s", turn, file(0), file(2), file(3), got)
		}
		if !strings.Contains(string(c[1]["image_url"]), dsPNG2) {
			t.Errorf("turn %d: the low picture not inline: %s", turn, c[1]["image_url"])
		}
	}
}
