package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// ownFieldsAsked are fields a caller sends beside the images API's own.
const ownFieldsAsked = `"negative_prompt":"text","seed":42,"camera":{"pan":"left"},"moderation":"low","frame_count":4,"frame_duration_ms":120,` +
	`"input_fidelity":"high","store":false,"style":"vivid","stream":true,"partial_images":2`

// notMagpies are the fields of body magpie didn't put there itself.
func notMagpies(body map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range body {
		switch k {
		case "model", "prompt", "n", "size", "response_format":
		default:
			out[k] = v
		}
	}
	return out
}

// A field of the vendor's own went nowhere but Volcengine, MiniMax and
// Cloudflare: any other images API was asked without it (#11907, #3914), and
// a GIF of OpenAI's was drawn with the frames it draws by default (#5329,
// #11249). OpenAI's own models are sent only what OpenAI documents, as they
// refuse a request over a field they don't know.
func TestImagesAPIVendorFieldsReachTheVendor(t *testing.T) {
	s, e := easeled(t)
	art, err := provider.Find("art")
	if err != nil {
		t.Fatal(err)
	}
	saveListed(t, provider.Provider{ID: "relay", Name: "Relay", Chat: art.Chat, Key: "key",
		Models: []string{"seedream-5-pro", "openai/gpt-image-2.6-sunburst", "gpt-image-1.5", "dall-e-3"}})
	ref := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	all := `{"camera":{"pan":"left"},"frame_count":4,"frame_duration_ms":120,"input_fidelity":"high","moderation":"low","negative_prompt":"text","seed":42,"store":false,"style":"vivid"}`
	for _, c := range []struct{ model, drawn, edited string }{
		{"seedream-5-pro", all, all},
		{"openai/gpt-image-2.6-sunburst", `{"frame_count":4,"frame_duration_ms":120,"moderation":"low"}`, `{"frame_count":4,"frame_duration_ms":120,"moderation":"low","store":false}`},
		{"gpt-image-1.5", `{"frame_count":4,"frame_duration_ms":120,"moderation":"low"}`, `{"frame_count":4,"frame_duration_ms":120,"input_fidelity":"high","moderation":"low","store":false}`},
		{"dall-e-3", `{"style":"vivid"}`, `{"style":"vivid"}`},
	} {
		if err := provider.SetModelKind("relay/"+c.model, "image"); err != nil {
			t.Fatal(err)
		}
		for _, images := range []string{"", `,"images":["` + ref + `"]`} {
			path, want := "/v1/images/generations", c.drawn
			if images != "" {
				path, want = "/v1/images/edits", c.edited
			}
			n := len(e.got(path))
			body := `{"model":"relay/` + c.model + `","prompt":"a magpie",` + ownFieldsAsked + images + `}`
			if code, _, raw := postImages(t, s, path, "application/json", body); code != 200 {
				t.Fatalf("%s at %s: %d %s", c.model, path, code, raw)
			}
			sent := e.got(path)
			if len(sent) != n+1 {
				t.Fatalf("%s: %s asked %d times", c.model, path, len(sent)-n)
			}
			got := map[string]any{}
			if images == "" {
				json.Unmarshal([]byte(sent[n]), &got)
			} else {
				got = formFields(t, e.ctOf(path), sent[n])
			}
			if g := jsonOf(notMagpies(got)); g != want {
				t.Errorf("%s at %s: sent %s, want %s", c.model, path, g, want)
			}
		}
	}
	// magpie's own fields stand over the same ones of a caller's, and a
	// form's text goes as the JSON it is
	form, ct := formBody(t, map[string]string{"model": "relay/seedream-5-pro", "prompt": "a magpie", "seed": "42", "watermark": "false", "negative_prompt": "7 birds"})
	n := len(e.got("/v1/images/generations"))
	if code, _, raw := postImages(t, s, "/v1/images/generations", ct, form); code != 200 {
		t.Fatalf("a form: %d %s", code, raw)
	}
	var got map[string]any
	json.Unmarshal([]byte(e.got("/v1/images/generations")[n]), &got)
	if g := jsonOf(notMagpies(got)); g != `{"negative_prompt":"7 birds","seed":42,"watermark":false}` {
		t.Errorf("a form's fields: sent %s", g)
	}
}

// An Azure deployment draws with OpenAI's models under a name of its own.
func TestAnAzureDeploymentIsSentOpenAIsFields(t *testing.T) {
	d := drawing{Prompt: "a magpie", N: 1, Extra: map[string]any{"moderation": "low", "seed": 42.0}}
	p := provider.Provider{ID: "azure", Chat: "https://pictures.openai.azure.com/openai/v1"}
	if g := jsonOf(d.ownFields(p, "our-pictures")); g != `{"moderation":"low"}` {
		t.Errorf("sent %s", g)
	}
}

// Another magpie is sent every field, and judges for its own vendor.
func TestAnotherMagpieIsSentEveryImageField(t *testing.T) {
	d := drawing{Prompt: "a magpie", N: 1, Extra: map[string]any{"seed": 42.0, "input_fidelity": "high", "stream": true}}
	p := provider.Provider{ID: "desk", Preset: provider.RemoteMagpiePreset}
	if g := jsonOf(d.ownFields(p, "openai/gpt-image-2")); g != `{"input_fidelity":"high","seed":42}` {
		t.Errorf("sent %s", g)
	}
}

// Model Studio documents these four beside n and size; OpenRouter those of
// its Image API. Neither is sent any other field.
func TestDashScopeTakesItsOwnImageFields(t *testing.T) {
	s, d := dashScoped(t, provider.Provider{ID: "qwen", Name: "Qwen Token Plan", Preset: "qwen-token-plan", Models: []string{"qwen3.8-max", "qwen-image-3.0-pro"}})
	if code, _, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"qwen/qwen-image-3.0-pro","prompt":"一只喜鹊","prompt_extend":false,`+ownFieldsAsked+`,"watermark":"yes"}`); code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	params, _ := d.sent(t)["parameters"].(map[string]any)
	delete(params, "n")
	delete(params, "size")
	if g := jsonOf(params); g != `{"negative_prompt":"text","prompt_extend":false,"seed":42,"watermark":false}` {
		t.Errorf("sent %s", g)
	}
}

func TestOpenRouterTakesItsOwnImageFields(t *testing.T) {
	fresh(t)
	saveListed(t, provider.Provider{ID: "openrouter", Name: "OpenRouter", Chat: "https://openrouter.ai/api/v1", Key: "key", Models: []string{"openai/gpt-image-2"}})
	var got map[string]any
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		got = nil
		json.NewDecoder(r.Body).Decode(&got)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(pngBytes) + `","media_type":"image/png"}]}`))}, nil
	})}
	for size, ratio := range map[string]string{"": "21:9", `"size":"1024x1024",`: "1:1"} {
		if code, _, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"openrouter/openai/gpt-image-2","prompt":"a magpie",`+size+`"aspect_ratio":"21:9",`+ownFieldsAsked+`}`); code != 200 {
			t.Fatalf("%d %s", code, raw)
		}
		if g := jsonOf(notMagpies(got)); g != `{"aspect_ratio":"`+ratio+`","frame_count":4,"frame_duration_ms":120,"seed":42}` {
			t.Errorf("with %q: sent %s", size, g)
		}
	}
}

// A ChatGPT account and Copilot take a set of fields of their own.
func TestAccountsAreSentNoImageFieldOfACallers(t *testing.T) {
	d := drawing{Prompt: "a magpie", N: 1, Extra: map[string]any{"moderation": "low", "seed": 42.0}}
	for _, p := range []provider.Provider{
		{ID: "chatgpt", Responses: "https://example.test/codex", Account: &provider.Account{Agent: "codex"}},
		{ID: "copilot", Chat: "https://example.test", Account: &provider.Account{Agent: "copilot"}},
	} {
		if f := d.ownFields(p, "gpt-image-2"); len(f) != 0 {
			t.Errorf("%s: %v", p.ID, f)
		}
	}
}

// saveListed saves p with the models it lists, asking no one for more.
func saveListed(t *testing.T, p provider.Provider) {
	t.Helper()
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	live := make([]catalog.Model, len(p.Models))
	for i, m := range p.Models {
		live[i].ID = m
	}
	if err := catalog.SaveLive(p.ID, p.Chat, live); err != nil {
		t.Fatal(err)
	}
}

// formFields are the fields of a multipart body that aren't files, read as
// the JSON they are where they are any.
func formFields(t *testing.T, ct, body string) map[string]any {
	t.Helper()
	_, p, err := mime.ParseMediaType(ct)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for r := multipart.NewReader(strings.NewReader(body), p["boundary"]); ; {
		part, err := r.NextPart()
		if err != nil {
			return out
		}
		if part.FileName() != "" {
			continue
		}
		b, _ := io.ReadAll(part)
		var v any
		if json.Unmarshal(b, &v) != nil {
			v = string(b)
		}
		out[part.FormName()] = v
	}
}

func formBody(t *testing.T, fields map[string]string) (body, ct string) {
	t.Helper()
	var b strings.Builder
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	return b.String(), w.FormDataContentType()
}
