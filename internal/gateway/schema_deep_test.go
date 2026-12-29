package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// nestedSchema is a schema 9,000 deep, as deep as a request may nest, with
// words of 8 MB in its innermost one and own beside its first.
func nestedSchema(own string) string {
	const deep = 9_000
	return `{"type":"object",` + own + strings.Repeat(`"not":{`, deep) +
		`"description":"` + strings.Repeat("a ", 4<<20) + `"` + strings.Repeat("}", deep) + `}`
}

// A tool's schema is read anew at each depth, for where the next one ends,
// so one of 8 MB nested 9,000 deep was read 9,000 times on its way to a
// Grok model or DeepSeek (its patterns) and to OpenRouter, Cline or Kilo
// (its oneOfs). It is read as far as a bound, and the first of what each
// looks for is still written.
func TestDeepToolSchemaReadInBounds(t *testing.T) {
	t.Run("patterns, through a relay's Grok", func(t *testing.T) {
		fresh(t)
		f := &fake{t: t, reply: chatSSEReply("OK")}
		up := refUp(t, f)
		if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: up + "/v1",
			Models: []string{"grok-4.6"}}); err != nil {
			t.Fatal(err)
		}
		body := `{"model":"relay/grok-4.6","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"a","parameters":` +
			nestedSchema(`"properties":{"p":{"type":"string","pattern":"^[^[]$"}},`) + `}}]}`
		inOneGo(t, "a tool 9,000 deep", func() {
			if code, said := post(t, "/v1/chat/completions", body); code != 200 {
				t.Fatalf("answered %d: %.200s", code, said)
			}
		})
		if got := gjson.GetBytes(f.got, "tools.0.function.parameters.properties.p.pattern").String(); got != `^[^\[]$` {
			t.Errorf("the pattern was sent as %q", got)
		}
	})
	t.Run("oneOfs", func(t *testing.T) {
		p := provider.Provider{ID: "or", Chat: "https://openrouter.ai/api/v1"}
		body := []byte(`{"model":"m","tools":[{"type":"function","function":{"name":"a","parameters":` +
			nestedSchema(`"properties":{"p":{"oneOf":[{"type":"string"}]}},`) + `}}]}`)
		var out []byte
		inOneGo(t, "a tool 9,000 deep", func() { out = toolOneOfAsAnyOf(p, provider.Chat, body) })
		if !gjson.GetBytes(out, "tools.0.function.parameters.properties.p.anyOf").Exists() {
			t.Error("the oneOf went as it came")
		}
	})
}

// A Gemini function's response holds parts, which may hold a function's
// response again: they are looked into for files a few deep, where each was
// read anew at each depth.
func TestDeepGeminiPartsReadInBounds(t *testing.T) {
	const deep = 3_000
	setup(t, provider.Chat, &fake{t: t, reply: chatSSEReply("OK")})
	body := `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"application/pdf","data":"` + strings.Repeat("ab-_", 32) + `"}},` +
		strings.Repeat(`{"functionResponse":{"name":"f","response":{},"parts":[`, deep) +
		`{"text":"` + strings.Repeat("a ", 4<<20) + `"}` + strings.Repeat(`]}}`, deep) + `]}]}`
	inOneGo(t, "parts 3,000 deep, read for base64", func() {
		out := stdBase64Body(provider.Gemini, []byte(body))
		if got := gjson.GetBytes(out, "contents.0.parts.0.inlineData.data").String(); got != strings.Repeat("ab+/", 32) {
			t.Fatalf("the file was written %q", got)
		}
	})
	inOneGo(t, "parts 3,000 deep, asked", func() {
		if code, said := post(t, "/v1beta/models/fake/m1:generateContent", body); code != 200 {
			t.Fatalf("answered %d: %.200s", code, said)
		}
	})
}

// An image given as {"image_url": {"image_url": …}}, or in lists of lists,
// is looked for a few deep: each was read three times over at each depth.
func TestDeepImageOfADrawingReadInBounds(t *testing.T) {
	const deep = 9_000
	words := `"data:image/png;base64,` + strings.Repeat("AAAA", 1<<20) + `"`
	for name, image := range map[string]string{
		"image_urls": strings.Repeat(`{"image_url":`, deep) + words + strings.Repeat("}", deep),
		"lists":      strings.Repeat("[", deep) + words + strings.Repeat("]", deep),
	} {
		t.Run(name, func(t *testing.T) {
			body := `{"model":"art/gpt-image-1","prompt":"a cat","image":` + image + `}`
			inOneGo(t, "an image 9,000 deep", func() {
				r := httptest.NewRequest("POST", "/v1/images/edits", strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				readDrawing(r)
			})
		})
	}
	for _, image := range []string{`"` + sourceURL() + `"`, `[{"image_url":{"url":"` + sourceURL() + `"}}]`, `[[{"image_url":"` + sourceURL() + `"}]]`} {
		r := httptest.NewRequest("POST", "/v1/images/edits", strings.NewReader(`{"model":"art/gpt-image-1","prompt":"a cat","image":`+image+`}`))
		r.Header.Set("Content-Type", "application/json")
		if d, err := readDrawing(r); err != nil || len(d.Images) != 1 {
			t.Errorf("%.40s… gave %d images, %v", image, len(d.Images), err)
		}
	}
}
