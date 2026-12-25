package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
)

const urlPrompt = "a bird for Nightjar 13812345678, key " + mediaSecret

// spelled are the ways a vendor writes the prompt it was sent into a URL.
var spelled = map[string]func(string) string{
	"raw":     func(s string) string { return strings.ReplaceAll(s, " ", "+") },
	"escaped": url.QueryEscape,
}

// noValueIn fails when s, a URL magpie asks for, holds a value the prompt
// was masked for.
func noValueIn(t *testing.T, what, s string) {
	t.Helper()
	plain, err := url.PathUnescape(s)
	if err != nil {
		t.Fatalf("%s: %v: %q", what, err, s)
	}
	for _, v := range []string{mediaSecret, "13812345678", "Nightjar"} {
		if strings.Contains(plain, v) {
			t.Errorf("%s holds %q: %s", what, v, plain)
		}
	}
}

// noValueFor is noValueIn for a URL an agent is told, which writes it into
// a call of its own: that call's placeholders are put back.
func noValueFor(t *testing.T, what, s string) {
	t.Helper()
	noValueIn(t, what, s)
	noValueIn(t, what+", written into a call,", redact.Restore(s, false))
}

// filesTestURLs are the strings at files.test in an answer, whatever their keys.
func filesTestURLs(v any) []string {
	var out []string
	switch v := v.(type) {
	case map[string]any:
		for _, x := range v {
			out = append(out, filesTestURLs(x)...)
		}
	case []any:
		for _, x := range v {
			out = append(out, filesTestURLs(x)...)
		}
	case string:
		if strings.HasPrefix(v, "http://files.test/") {
			out = append(out, v)
		}
	}
	return out
}

// echoURL answers with an image at a URL that holds the prompt as the
// vendor was sent it.
func echoURL(t *testing.T, spell func(string) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		prompt := r.FormValue("prompt") // an edit's form
		if prompt == "" {
			b, _ := io.ReadAll(r.Body)
			prompt = gjson.GetBytes(b, "prompt").String()
		}
		if prompt == "" || strings.Contains(prompt, mediaSecret) {
			t.Errorf("%s was sent %q", r.URL.Path, prompt)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"created": 1, "data": []any{
			map[string]any{"url": "http://files.test/bird.png?d=" + spell(prompt), "revised_prompt": prompt}}})
	}
}

// Codex's image call at a relay reached with a key: the image's URL is
// asked for as the relay wrote it, never with the values put back in it.
func TestCodexImageFetchHoldsNoMaskedValue(t *testing.T) {
	for name, spell := range spelled {
		for _, gone := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				s, px := relayed(t, echoURL(t, spell))
				if !gone {
					px.files["/bird.png"] = pngBytes
				}
				mediaRedactionOn(t)
				setCodexImages(t, "relay/gpt-image-2.5-sunburst")
				ask, _ := json.Marshal(map[string]string{"model": "gpt-image-2", "prompt": urlPrompt})
				w := codexBackendCall(t, s, "/images/generations", string(ask))
				raw := w.Body.String()
				if w.Code != 200 || gjson.Get(raw, "data.0.revised_prompt").String() != urlPrompt {
					t.Fatalf("%d %.400s", w.Code, raw)
				}
				asked := px.got()
				if len(asked) != 1 {
					t.Fatalf("asked for %q", asked)
				}
				noValueIn(t, "the image's request", asked[0])
				b64, u := gjson.Get(raw, "data.0.b64_json").String(), gjson.Get(raw, "data.0.url").String()
				if gone {
					if b64 != "" || !strings.HasPrefix(u, "http://files.test/bird.png?d=") {
						t.Fatalf("%.400s", raw)
					}
					noValueFor(t, "the answer's URL", u)
				} else if b64 != base64.StdEncoding.EncodeToString(pngBytes) || u != "" {
					t.Fatalf("%.400s", raw)
				}
			})
		}
	}
}

// The images API's answer by URL, asked for or because the image couldn't
// be fetched, and generate_image, which asks for that URL itself and tells
// the agent to.
func TestImageURLsHoldNoMaskedValue(t *testing.T) {
	for name, spell := range spelled {
		t.Run(name, func(t *testing.T) {
			s, px := relayed(t, echoURL(t, spell))
			mediaRedactionOn(t)
			for _, path := range []string{"/v1/images/generations", "/v1/images/edits"} {
				for _, format := range []string{"", "url", "b64_json"} {
					ask := map[string]any{"model": "relay/gpt-image-2.5-sunburst", "prompt": urlPrompt}
					if format != "" {
						ask["response_format"] = format
					}
					if path == "/v1/images/edits" {
						ask["images"] = []any{map[string]string{"image_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)}}
					}
					body, _ := json.Marshal(ask)
					code, _, raw := postImages(t, s, path, "application/json", string(body))
					u := gjson.Get(raw, "data.0.url").String()
					if code != 200 || !strings.HasPrefix(u, "http://files.test/bird.png?d=") || gjson.Get(raw, "data.0.revised_prompt").String() != urlPrompt {
						t.Fatalf("%s, format %q: %d %s", path, format, code, raw)
					}
					noValueFor(t, path+"'s URL", u)
				}
			}

			var asked []string
			was := publicClient
			publicClient = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
				asked = append(asked, r.URL.String())
				return &http.Response{StatusCode: 404, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
			})}
			t.Cleanup(func() { publicClient = was })
			t.Cleanup(s.imageStore.running.Wait)
			m := readImageReply(t, imagePost(lanGuard(s.Handler()), "127.0.0.1:5000",
				imageToolCall(GenerateImageTool, map[string]any{"prompt": urlPrompt, "model": "relay/gpt-image-2.5-sunburst"})))
			text := m.Result.Content[0].Text
			_, at, ok := strings.Cut(text, "keeps it at ")
			u, _, _ := strings.Cut(at, " for a while")
			if !ok || len(asked) != 1 {
				t.Fatalf("asked for %q, said %s", asked, text)
			}
			noValueIn(t, "generate_image's request", asked[0])
			noValueFor(t, "generate_image's answer", u)
			for _, u := range px.got() {
				noValueIn(t, "the provider's proxy", u)
			}
		})
	}
}

// A video's URLs, in the answer to its creation and to each poll.
func TestVideoURLsHoldNoMaskedValue(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset,
		Chat: "https://office.test/v1", Key: "key", Models: []string{"grok-imagine-video"}}); err != nil {
		t.Fatal(err)
	}
	mediaRedactionOn(t)
	s := New()
	prompt := ""
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			prompt = gjson.GetBytes(b, "prompt").String()
		}
		b, err := json.Marshal(map[string]any{"id": "video-1", "model": "grok-imagine-video", "prompt": prompt, "status": "completed",
			"content": map[string]any{"video_url": "http://files.test/v.mp4?d=" + url.QueryEscape(prompt), "last_frame_url": "http://files.test/l.png?d=" + url.QueryEscape(prompt)}})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b))}, err
	})}
	ask, _ := json.Marshal(map[string]string{"model": "office/grok-imagine-video", "prompt": urlPrompt})
	code, obj, raw, _ := request(t, s, "POST", "/v1/videos", "application/json", string(ask))
	id, _ := obj["id"].(string)
	for _, step := range []string{"created", "polled"} {
		urls := filesTestURLs(obj)
		if code != 200 || obj["prompt"] != urlPrompt || len(urls) != 2 || prompt == urlPrompt {
			t.Fatalf("%s: %d %s", step, code, raw)
		}
		for _, u := range urls {
			noValueFor(t, step, u)
		}
		code, obj, raw, _ = request(t, s, "GET", "/v1/videos/"+id, "", "")
	}
}

// The same of an Ark task's, polled as an OpenAI video and at Ark's own
// path.
func TestArkVideoURLsHoldNoMaskedValue(t *testing.T) {
	fresh(t)
	prompt := ""
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			prompt = gjson.GetBytes(b, `content.#(type=="text").text`).String()
			io.WriteString(w, volcengineVideoCreateResponse)
			return
		}
		io.WriteString(w, strings.Replace(volcengineVideoSucceededResponse, "VIDEO_URL", "http://files.test/v.mp4?d="+url.QueryEscape(prompt), 1))
	}))
	t.Cleanup(up.Close)
	was := isArk
	isArk = func(p provider.Provider) bool { return p.ID == "ark" }
	t.Cleanup(func() { isArk = was })
	if err := provider.Save(provider.Provider{ID: "ark", Name: "Volcengine Ark", Chat: up.URL + "/api/v3", Key: "key", Models: []string{"doubao-seedance-2-0-260128"}}); err != nil {
		t.Fatal(err)
	}
	mediaRedactionOn(t)
	s := New()
	ask, _ := json.Marshal(map[string]string{"model": "ark/doubao-seedance-2-0-260128", "prompt": urlPrompt})
	code, obj, raw, _ := request(t, s, "POST", "/v1/videos", "application/json", string(ask))
	id, _ := obj["id"].(string)
	if code != 200 || id == "" || prompt == "" || strings.Contains(prompt, mediaSecret) {
		t.Fatalf("%d %s, prompt %q", code, raw, prompt)
	}
	code, obj, raw, _ = request(t, s, "GET", "/v1/videos/"+id, "", "")
	urls := filesTestURLs(obj)
	if code != 200 || obj["status"] != "completed" || len(urls) == 0 {
		t.Fatalf("%d %s", code, raw)
	}
	rec := arkNativeAsk(t, arkNativeMux(s), access.Identity{}, "GET", NativePath+"ark/contents/generations/tasks/cgt-20261008165954-4sc9n", "")
	u := gjson.Get(rec.Body.String(), "content.video_url").String()
	if rec.Code != 200 || u == "" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, u := range append(urls, u) {
		noValueFor(t, "the task's URL", u)
	}
}

// On a vendor's own API (/v1/magpie/native) the URLs of what it made are
// left as it wrote them, whatever that API's path is, and a chat's URL is
// put back: it can be a tool call's argument, and is what the tool opens.
func TestNativeURLsHoldNoMaskedValue(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		prompt := gjson.GetBytes(b, "prompt").String()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"text": prompt, "content": []any{map[string]any{"type": "tool_use", "name": "open",
			"input": map[string]any{"url": "http://files.test/x?d=" + url.QueryEscape(prompt)}}}})
	}))
	t.Cleanup(up.Close)
	fresh(t)
	mediaRedactionOn(t)
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"m"}})
	h := nativeServe(t)
	ask, _ := json.Marshal(map[string]string{"model": "m", "prompt": urlPrompt})
	for path, made := range map[string]bool{
		"v1/images/generations":                             true,
		"openai/deployments/m/images/edits":                 true,
		"v1/videos":                                         true,
		"api/v3/contents/generations/tasks":                 true,
		"v1/image_generation":                               true,
		"v1/video_generation":                               true,
		"api/v1/services/aigc/text2image/image-synthesis":   true,
		"api/v1/services/aigc/image-generation/generation":  true,
		"api/v1/services/aigc/video-generation/x":           true,
		"api/v1/services/aigc/multimodal-generation/x":      true,
		"v1/messages":                                       false,
		"v1/chat/completions":                               false,
		"openai/deployments/my-images-bot/chat/completions": false,
		"v1beta/models/gemini-3-pro-image:generateContent":  false,
		"api/v1/services/aigc/text-generation/generation":   false,
	} {
		t.Run(path, func(t *testing.T) {
			rec := nativeDo(h, "POST", "http://127.0.0.1:3425"+NativePath+"vendor/"+path, "127.0.0.1:50000", string(ask), "Content-Type", "application/json")
			raw := rec.Body.String()
			u := gjson.Get(raw, "content.0.input.url").String()
			if rec.Code != 200 || gjson.Get(raw, "text").String() != urlPrompt || u == "" {
				t.Fatalf("%d %s", rec.Code, raw)
			}
			if made {
				noValueFor(t, "the answer's URL", u)
			} else if p, _ := url.QueryUnescape(u); !strings.Contains(p, "Nightjar") {
				t.Errorf("not put back: %s", u)
			}
		})
	}
}
