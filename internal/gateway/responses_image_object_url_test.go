package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A client may spell a Responses input_image's image_url as Chat does, an
// object with a url (#10872). The image has a source to carry, so a
// translated route sends it as it sends a string's; only one named by a
// vendor's file_id, with no source, is turned away (TestResponsesFileIDRouting).
func TestResponsesImageObjectURL(t *testing.T) {
	const b64 = "aGVsbG8="
	const image = `{"type":"input_image","image_url":{"url":"data:image/png;base64,` + b64 + `"}}`
	for _, tc := range []struct {
		name, endpoint, path, body string
		wantStatus                 int
		wantUpstream, wantAbsent   string
	}{
		{"chat", "chat", "/v1/responses", `{"model":"probe/m","input":[{"role":"user","content":[{"type":"input_text","text":"read"},` + image + `]}]}`, 200, b64, ""},
		{"anthropic", "anthropic", "/v1/responses", `{"model":"probe/m","input":[{"role":"user","content":[{"type":"input_text","text":"read"},` + image + `]}]}`, 200, b64, ""},
		{"chat-history", "chat", "/v1/responses", `{"model":"probe/m","input":[{"role":"user","content":[` + image + `]},{"role":"assistant","content":[{"type":"output_text","text":"seen"}]},{"role":"user","content":[{"type":"input_text","text":"now"}]}]}`, 200, b64, "Image omitted"},
		{"object-without-url", "chat", "/v1/responses", `{"model":"probe/m","input":[{"role":"user","content":[{"type":"input_image","image_url":{"file_id":"file-abc"}}]}]}`, 400, "", ""},
		{"native", "responses", "/v1/responses", `{"model":"probe/m","input":[{"role":"user","content":[` + image + `]}]}`, 200, `"image_url":{"url":"data:image/png;base64,` + b64 + `"}`, ""},
		{"responses-on-chat", "chat", "/v1/chat/completions", `{"model":"probe/m","input":[{"role":"user","content":[{"type":"input_text","text":"read"},` + image + `]}]}`, 200, b64, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			noVision(t)
			var sent []string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				sent = append(sent, string(b))
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.Contains(r.URL.Path, "/chat/completions"):
					if strings.Contains(string(b), `"stream":true`) {
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, sse(`data: {"id":"x","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`, `data: {"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, `data: [DONE]`))
					} else {
						io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
					}
				case strings.Contains(r.URL.Path, "/messages"):
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, sse(`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":7,"output_tokens":0}}}`,
						`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
						`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
						`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
						`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
						`event: message_stop`+"\n"+`data: {"type":"message_stop"}`))
				default:
					io.WriteString(w, `{"id":"x","output":[]}`)
				}
			}))
			defer up.Close()
			p := provider.Provider{ID: "probe", Key: "key", Models: []string{"m"}}
			switch tc.endpoint {
			case "chat":
				p.Chat = up.URL + "/v1"
			case "anthropic":
				p.Anthropic = up.URL + "/v1"
			case "responses":
				p.Responses = up.URL + "/v1"
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive("probe", up.URL+"/v1", []catalog.Model{{ID: "m", Images: true, ImageInput: imageInputBool(true)}}); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == 400 {
				if len(sent) != 0 || !strings.Contains(rec.Body.String(), "image") {
					t.Fatalf("want a clear refusal before any upstream request: sent %v, body %s", sent, rec.Body.String())
				}
				return
			}
			if len(sent) != 1 || !strings.Contains(sent[0], tc.wantUpstream) || tc.wantAbsent != "" && strings.Contains(sent[0], tc.wantAbsent) {
				t.Fatalf("upstream requests: %v, want %q and not %q", sent, tc.wantUpstream, tc.wantAbsent)
			}
		})
	}
}

// Sibling coverage: System One parts (decisions_systemone.go) and
// whitespace-prefixed object image_url in objectURLIn (#10872).
func TestResponsesImageObjectURLSiblings(t *testing.T) {
	const dataURL = "data:image/png;base64,aGVsbG8="
	if !objectURLIn([]byte(`  { "url" : "` + dataURL + `" }`)) {
		t.Fatal("objectURLIn missed whitespace-prefixed object url")
	}
	if objectURLIn([]byte(`  { "file_id" : "file-1" }`)) {
		t.Fatal("objectURLIn accepted object without url")
	}
	var got []string
	raw := []byte(`[{"type":"input_text","text":"look"},{"type":"input_image","image_url":{"url":"` + dataURL + `"}}]`)
	text, _, err := decisionsText(raw, "q", func(_ string, u string) error {
		got = append(got, u)
		return nil
	})
	if err != nil {
		t.Fatalf("systemOneParts failed: %v", err)
	}
	if text != "look" || len(got) != 1 || got[0] != dataURL {
		t.Fatalf("systemOneParts = text=%q got=%v, want look [%s]", text, got, dataURL)
	}
}
