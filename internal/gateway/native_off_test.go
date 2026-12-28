package gateway

import (
	"bytes"
	"encoding/binary"
	"mime/multipart"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/yetone/magpie/internal/provider"
)

// inUTF16 is s in UTF-16, little-endian, without a byte order mark.
func inUTF16(s string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return string(b)
}

// makeForm is a form of fields, name and value by turns ("file" a file), and
// its content type.
func makeForm(t *testing.T, fields ...string) (ctype, body string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for i := 0; i < len(fields); i += 2 {
		if fields[i] == "file" {
			f, err := w.CreateFormFile("file", "f.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.Write([]byte(fields[i+1]))
		} else if err := w.WriteField(fields[i], fields[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	_ = w.Close()
	return w.FormDataContentType(), b.String()
}

// A model the user turned off isn't reached on its provider's own API
// either, wherever that API's request names it: the path, the query, a
// form, a batch, JSON of any size or encoding. The same request for a model
// that is on goes, byte for byte.
func TestNativeOffWhereverItIsNamed(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"gem-off", "gem-on", "fal-ai/flux-off", "fal-ai/flux-on", "claude-off", "claude-off:1"}})
	if err := provider.SetDisabledModels([]string{"vendor/gem-off", "vendor/fal-ai/flux-off", "vendor/fal-ai/new-off", "vendor/claude-off"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.SetDisabledModels(nil) })
	h := nativeServe(t)
	const js = "application/json"
	form, formBody := makeForm(t, "file", "RIFF", "Model", "gem-off")
	form2, form2Body := makeForm(t, "file", "RIFF", "model", "gem-on", "fallback_models[]", `["gem-off"]`)
	batch, batchBody := makeForm(t, "file", `{"custom_id":"a","url":"/v1/chat/completions","body":{"model":"gem-on"}}`+"\n"+`{"custom_id":"b","url":"/v1/chat/completions","body":{"model":"gem-off"}}`+"\n", "purpose", "batch")
	for _, c := range []struct{ name, method, path, ctype, body string }{
		{"Google", "POST", "v1beta/models/gem-off:generateContent", js, `{"contents":[]}`},
		{"Google, no body", "POST", "v1beta/models/gem-off:generateContent", "", ""},
		{"Google, escaped", "POST", "v1beta/%6dodels%2Fgem%2Doff%3AgenerateContent", js, `{"contents":[]}`},
		{"Google, slashes", "POST", "v1beta/models/%2Fgem-off:generateContent", js, `{"contents":[]}`},
		{"Google, another in the body", "POST", "v1beta/models/gem-off:countTokens", js, `{"model":"gem-on"}`},
		{"Vertex AI", "POST", "v1/projects/p/locations/l/publishers/google/models/gem-off:streamGenerateContent", js, `{}`},
		{"Bedrock", "POST", "model/gem-off/invoke", js, `{}`},
		{"Azure", "POST", "openai/deployments/gem-off/chat/completions", js, `{"messages":[]}`},
		{"fal", "POST", "fal-ai/flux-off/requests", js, `{"prompt":"x"}`},
		{"fal, one no list has", "POST", "fal-ai/new-off", js, `{"prompt":"x"}`},
		{"a method said in a header", "GET", "v1beta/models/gem-off:generateContent", "", ""},
		{"query", "POST", "v1/listen?q=1&model=gem-off", "audio/wav", "RIFF"},
		{"query, a fallback", "POST", "v1/listen?model=gem-on&fallback_model=gem-off", "audio/wav", "RIFF"},
		{"form", "POST", "v1/audio/transcriptions", form, formBody},
		{"form, url encoded", "POST", "v1/speech", "application/x-www-form-urlencoded", "text=x&model=gem%2Doff"},
		{"a file of a batch", "POST", "v1/files", batch, batchBody},
		{"Anthropic's batch", "POST", "v1/messages/batches", js, `{"requests":[{"custom_id":"a","params":{"model":"gem-on"}},{"custom_id":"b","params":{"model":"gem-off"}}]}`},
		{"Google's batch", "POST", "v1beta/batches", js, `{"batch":{"input_config":{"requests":{"requests":[{"request":{"model":"gem-off"}}]}}}}`},
		{"Google's embeddings", "POST", "v1beta/x:batchEmbed", js, `{"requests":[{"model":"gem-off","content":{}}]}`},
		{"a long body", "POST", "v1/chat/completions", js, `{"messages":"` + strings.Repeat("x", 33<<20) + `","model":"gem-off"}`},
		{"more after the JSON", "POST", "v1/chat/completions", js, `{"model":"gem-off"} {}`},
		{"a byte order mark", "POST", "v1/chat/completions", js, "\xef\xbb\xbf" + `{"model":"gem-off"}`},
		{"UTF-16", "POST", "v1/chat/completions", js, inUTF16(`{"model":"gem-off"}`)},
		{"a fallback", "POST", "v1/messages", js, `{"model":"gem-on","fallbacks":[{"model":"claude-on"},{"model":"gem-off"}]}`},
		{"models, escaped", "POST", "v1/chat/completions", js, `{"model":"gem-on","model\u0073":["gem\u002doff"]}`},
		{"a tool's model", "POST", "v1/responses", js, `{"model":"gem-on","tools":[{"type":"openrouter:advisor","parameters":{"model":"gem-off"}}]}`},
		{"an advisor", "POST", "v1/messages", js, `{"model":"gem-on","tools":[{"type":"advisor_20260301","name":"advisor","model":"gem-off"}]}`},
		{"a field nobody knows", "POST", "v1/chat/completions", js, `{"model":"gem-on","router":{"judge-model":"gem-off"}}`},
		{"a batch's fallback", "POST", "v1/messages/batches", js, `{"requests":[{"custom_id":"a","params":{"model":"gem-on","fallbacks":[{"model":"gem-off"}]}}]}`},
		{"a fallback, more after the JSON", "POST", "v1/chat/completions", js, `{"models":["gem-off"]} {}`},
		{"a form's fallback", "POST", "v1/audio/transcriptions", form2, form2Body},
		{"UTF-16, marked", "POST", "v1/chat/completions", js, "\xff\xfe" + inUTF16(`{"model":"gem-off"}`)},
	} {
		for _, on := range []bool{false, true} {
			path, body := c.path, c.body
			if on {
				turnOn := strings.NewReplacer("-off", "-on", "%2Doff", "%2Don", "u002doff", "u002don", inUTF16("-off"), inUTF16("-on"))
				path, body = turnOn.Replace(path), turnOn.Replace(body)
			}
			hdr := []string{"Content-Type", c.ctype}
			if c.method == "GET" {
				hdr = append(hdr, "X-HTTP-Method-Override", "POST")
			}
			before := len(up.asked())
			rec := nativeDo(h, c.method, "http://127.0.0.1:3425"+NativePath+"vendor/"+path, "127.0.0.1:50000", body, hdr...)
			asked := up.asked()[before:]
			switch {
			case !on && (rec.Code != 403 || len(asked) > 0 || !strings.Contains(rec.Body.String(), "disabled in magpie")):
				t.Errorf("%s: %d, asked %v: %.200s", c.name, rec.Code, len(asked) > 0, rec.Body)
			case on && (rec.Code != 201 || len(asked) != 1 || asked[0].body != body):
				t.Errorf("%s, on: %d, asked %d times: %.200s", c.name, rec.Code, len(asked), rec.Body)
			}
		}
	}
}

// What only looks like a disabled model's name, or doesn't run it, goes: a
// lookup, a delete, a word of the path, a model whose id holds another's, a
// file that isn't a batch's.
func TestNativeOffLeavesTheRest(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"m", "claude", "claude:1", "fal/flux", "fal/flux/dev"}})
	if err := provider.SetDisabledModels([]string{"vendor/m", "vendor/claude", "vendor/fal/flux", "*image*"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.SetDisabledModels(nil) })
	h := nativeServe(t)
	const js = "application/json"
	file, fileBody := makeForm(t, "purpose", "assistants", "file", `{"model":"m"}`+"\n")
	for _, c := range []struct{ name, method, path, ctype, body string }{
		{"a lookup", "GET", "v1/models/m", "", ""},
		{"a delete", "DELETE", "v1/models/m", "", ""},
		{"a word of the path", "POST", "v1/images/generations", js, `{"model":"other"}`},
		{"a tag", "POST", "model/claude%3A1/invoke", js, `{}`},
		{"a longer id", "POST", "fal/flux/dev", js, `{}`},
		{"a method a pattern matches", "POST", "v1beta/models/claude:1:generateImages", js, `{}`},
		{"a file", "POST", "v1/files", file, fileBody},
		{"text", "POST", "v1/chat/completions", js, `{"model":"other","messages":[{"role":"user","content":"{\"model\":\"m\"}"}]}`},
		{"what a tool was asked", "POST", "v1/messages", js, `{"model":"other","messages":[{"role":"assistant","content":[{"type":"tool_use","input":{"model":"m"}}]}],"fallbacks":[{"model":"other"}]}`},
		{"what a tool was asked, in a batch", "POST", "v1/messages/batches", js, `{"requests":[{"params":{"model":"other","messages":[{"role":"assistant","content":[{"type":"tool_use","input":{"model":"m"}}]}]}}]}`},
		{"Google's", "POST", "v1beta/models/other:generateContent", js, `{"contents":[{"parts":[{"functionCall":{"args":{"model":"m"}}}]}],"tools":[{"functionDeclarations":[{"name":"f","parameters":{"properties":{"model":{"enum":["m"]}}}}]}]}`},
		{"a tool's argument", "POST", "v1/chat/completions", js, `{"model":"other","tools":[{"function":{"parameters":{"properties":{"model":"m"}}}}]}`},
	} {
		before := len(up.asked())
		rec := nativeDo(h, c.method, "http://127.0.0.1:3425"+NativePath+"vendor/"+c.path, "127.0.0.1:50000", c.body, "Content-Type", c.ctype)
		if asked := up.asked()[before:]; rec.Code != 201 || len(asked) != 1 || asked[0].body != c.body {
			t.Errorf("%s: %d, asked %d times: %.200s", c.name, rec.Code, len(asked), rec.Body)
		}
	}
	// a form nobody can read may name one
	for _, ctype := range []string{"multipart/form-data", "multipart/form-data; boundary=other", `multipart/form-data; boundary="`} {
		before := len(up.asked())
		rec := nativeDo(h, "POST", "http://127.0.0.1:3425"+NativePath+"vendor/v1/audio/transcriptions", "127.0.0.1:50000", "--b\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\nm\r\n--b--\r\n", "Content-Type", ctype)
		if rec.Code != 400 || len(up.asked()) > before {
			t.Errorf("%s: %d, asked %v: %.200s", ctype, rec.Code, len(up.asked()) > before, rec.Body)
		}
	}
	// and with nothing disabled no form is looked into
	if err := provider.SetDisabledModels(nil); err != nil {
		t.Fatal(err)
	}
	if rec := nativeDo(h, "POST", "http://127.0.0.1:3425"+NativePath+"vendor/v1/audio/transcriptions", "127.0.0.1:50000", "x", "Content-Type", "multipart/form-data"); rec.Code != 201 {
		t.Errorf("nothing disabled: %d %.200s", rec.Code, rec.Body)
	}
}

// A path of many segments isn't looked through for a disabled model: each
// run of them may be its id, and a path of 5 KB kept a core busy for 27 s.
func TestNativeOffLongPathIsRefused(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"m-off", "m-on"}})
	h := nativeServe(t)
	ask := func(path string) (int, string, int) {
		before := len(up.asked())
		rec := nativeDo(h, "POST", "http://127.0.0.1:3425"+NativePath+"vendor/"+path, "127.0.0.1:50000", `{"model":"m-on"}`, "Content-Type", "application/json")
		return rec.Code, rec.Body.String(), len(up.asked()) - before
	}
	many, long := strings.Repeat("models/", 400)+"x", "v1/"+strings.Repeat("a", 5<<10)
	for _, p := range []string{many, long} {
		if code, said, asked := ask(p); code != 201 || asked != 1 {
			t.Errorf("no model is disabled, %.20s…: %d, asked %d times: %.200s", p, code, asked, said)
		}
	}
	if err := provider.SetDisabledModels([]string{"vendor/m-off"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.SetDisabledModels(nil) })
	for _, p := range []string{many, long, "v1/" + strings.Repeat("a%2F", 100) + "b"} {
		if code, said, asked := ask(p); code != 400 || asked != 0 || !strings.Contains(said, "path is too long") {
			t.Errorf("%.20s…: %d, asked %d times: %.200s", p, code, asked, said)
		}
	}
	for _, c := range []struct {
		path string
		code int
	}{
		{strings.Repeat("a/", 60) + "models/m-on:x", 201},
		{strings.Repeat("a/", 60) + "models/m-off:x", 403},
		{"v1/" + strings.Repeat("a", 4000), 201},
	} {
		if code, said, _ := ask(c.path); code != c.code {
			t.Errorf("%.20s…: %d, want %d: %.200s", c.path, code, c.code, said)
		}
	}
}
