package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// tinyPNG is a whole PNG, 1x1.
const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

// A picture attached as a file is written as the image part its protocol
// has, by what its bytes are; the rest of the body keeps its bytes, and a
// file that is no picture is the file it was.
func TestImageFilesAsImages(t *testing.T) {
	heic := heicFixture(t, "opaque.heic")
	chat := func(file string) string {
		return `{"model":"m", "n" : 1,"messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"file","file":` + file + `}]}]}`
	}
	input := func(item string) string { return `{"model":"m", "n" : 1,"input":[` + item + `]}` }
	const url, chatAt, inAt = "data:image/png;base64," + tinyPNG, "messages.0.content.1", "input.0.content.0"
	for _, tc := range []struct {
		name  string
		proto provider.Protocol
		body  string
		at    string // where the image part is, "" for a body left as it came
		url   string
	}{
		{"chat", provider.Chat, chat(`{"filename":"a.png","file_data":"` + url + `"}`), chatAt, url},
		{"chat bare base64", provider.Chat, chat(`{"filename":"a.png","file_data":"` + tinyPNG + `"}`), chatAt, url},
		{"chat octet-stream, no name", provider.Chat, chat(`{"file_data":"data:application/octet-stream;base64,` + tinyPNG + `"}`), chatAt, url},
		{"chat PNG called JPEG", provider.Chat, chat(`{"filename":"a.jpg","file_data":"data:image/jpeg;base64,` + tinyPNG + `"}`), chatAt, url},
		{"chat HEIC", provider.Chat, chat(`{"filename":"a.heic","file_data":"` + heic + `"}`), chatAt, "data:image/heic;base64," + heic},
		{"chat tool", provider.Chat, `{"messages":[{"role":"tool","tool_call_id":"c","content":[{"type":"file","file":{"file_data":"` + url + `"}}]}]}`, "messages.0.content.0", url},
		{"responses", provider.Responses, input(`{"role":"user","content":[{"type":"input_file","filename":"a.png","file_data":"` + url + `"}]}`), inAt, url},
		{"responses nested", provider.Responses, input(`{"role":"user","content":[{"type":"input_file","file":{"filename":"a.png","file_data":"` + tinyPNG + `"}}]}`), inAt, url},
		{"responses tool", provider.Responses, input(`{"type":"function_call_output","call_id":"c","output":[{"type":"input_file","file_data":"` + url + `"}]}`), "input.0.output.0", url},
		{"responses, its own item", provider.Responses, input(`{"type":"input_file","filename":"a.png","file_data":"` + url + `"}`), inAt, url},

		{"chat PDF", provider.Chat, chat(`{"filename":"a.pdf","file_data":"data:application/pdf;base64,JVBERi0xLjQKJcOkw7zDtsOf"}`), "", ""},
		{"chat PDF called PNG", provider.Chat, chat(`{"filename":"a.png","file_data":"JVBERi0xLjQKJcOkw7zDtsOf"}`), "", ""},
		{"chat file by id", provider.Chat, chat(`{"filename":"a.png","file_id":"file-1"}`), "", ""},
		{"chat, words of one", provider.Chat, `{"messages":[{"role":"user","content":"{\"type\":\"file\",\"file\":{\"file_data\":\"` + url + `\"}}"}]}`, "", ""},
		{"responses PDF", provider.Responses, input(`{"type":"input_file","filename":"a.pdf","file_data":"data:application/pdf;base64,JVBERi0xLjQKJcOkw7zDtsOf"}`), "", ""},
		{"responses, the input words", provider.Responses, `{"input":"\"file_data\"","file_data":"x"}`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := imageFilesAsImages(tc.proto, []byte(tc.body))
			if tc.at == "" {
				if string(out) != tc.body {
					t.Fatalf("changed: %.300s", out)
				}
				return
			}
			part, kind, src := gjson.GetBytes(out, tc.at), "image_url", "image_url.url"
			if tc.proto == provider.Responses {
				kind, src = "input_image", "image_url"
			}
			if !json.Valid(out) || part.Get("type").Str != kind || part.Get(src).Str != tc.url {
				t.Fatalf("%.400s", out)
			}
			if !hasImage(tc.proto, out) || bytes.Contains(out, []byte("file_data")) {
				t.Fatalf("not an image to the rest: %.400s", out)
			}
			if i := strings.Index(tc.body, `{"type":"input_file"`); tc.name == "chat" && !strings.HasPrefix(string(out), tc.body[:strings.Index(tc.body, `{"type":"file"`)]) ||
				tc.name == "responses" && !strings.HasPrefix(string(out), tc.body[:i]) {
				t.Fatalf("the rest changed: %.400s", out)
			}
		})
	}
}

// Through the gateway: a vendor of another protocol is sent the picture, not
// words about it; a text-only model is not asked about one, and goes on with
// a conversation that had one before.
func TestImageFileReachesTheModel(t *testing.T) {
	fresh(t)
	noVision(t)
	var sent []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, string(body))
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/messages") {
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
			return
		}
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer up.Close()
	for _, p := range []provider.Provider{
		{ID: "ant", Name: "Ant", Anthropic: up.URL, Key: "key", Models: []string{"sees"}},
		{ID: "probe", Name: "Probe", Chat: up.URL + "/v1", Key: "key", Models: []string{"text"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := catalog.SaveLive("ant", up.URL, []catalog.Model{{ID: "sees", Images: true, ImageInput: imageInputBool(true)}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("probe", up.URL+"/v1", []catalog.Model{{ID: "text", ImageInput: imageInputBool(false)}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	send := func(path, body string) (int, string) {
		t.Helper()
		sent = nil
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	const file = `{"type":"file","file":{"filename":"a.png","file_data":"data:image/png;base64,` + tinyPNG + `"}}`
	const input = `{"type":"input_file","filename":"a.png","file_data":"data:image/png;base64,` + tinyPNG + `"}`
	for path, body := range map[string]string{
		"/v1/chat/completions": `{"model":"ant/sees","messages":[{"role":"user","content":[{"type":"text","text":"look"},` + file + `]}]}`,
		"/v1/responses":        `{"model":"ant/sees","input":[{"role":"user","content":[{"type":"input_text","text":"look"},` + input + `]}]}`,
	} {
		code, out := send(path, body)
		if code != 200 || len(sent) != 1 || strings.Contains(sent[0], "[attachment") {
			t.Fatalf("%s: %d %s, sent %.600s", path, code, out, sent)
		}
		if im := gjson.Get(sent[0], `messages.0.content.#(type=="image").source`); im.Get("media_type").Str != "image/png" || im.Get("data").Str != tinyPNG {
			t.Fatalf("%s: sent %.600s", path, sent[0])
		}
	}
	code, out := send("/v1/chat/completions", `{"model":"probe/text","messages":[{"role":"user","content":[{"type":"text","text":"look"},`+file+`]}]}`)
	if code != 400 || len(sent) != 0 || !strings.Contains(out, "does not support image input") {
		t.Fatalf("a text-only model asked: %d %s, sent %.300s", code, out, sent)
	}
	code, out = send("/v1/chat/completions", `{"model":"probe/text","messages":[{"role":"user","content":[{"type":"text","text":"look"},`+file+`]},{"role":"assistant","content":"seen"},{"role":"user","content":"go on"}]}`)
	if code != 200 || len(sent) != 1 || strings.Contains(sent[0], tinyPNG) || !strings.Contains(sent[0], imageOmitted) || !strings.Contains(sent[0], "go on") {
		t.Fatalf("a conversation that had one: %d %s, sent %.600s", code, out, sent)
	}
}
