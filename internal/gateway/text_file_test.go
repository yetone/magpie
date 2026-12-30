package gateway

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// A text file attached to a message is written as its text, under its name;
// a file that isn't UTF-8 text, or is a medium of its own, stays the file it
// was, byte for byte (plugins#3133).
func TestTextFilesAsText(t *testing.T) {
	const note = "# log\ncode: KESTREL-4417\n"
	const want = "<file name=\"sensor.md\">\n# log\ncode: KESTREL-4417\n</file>"
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	chat := func(name, data string) string {
		return `{"model":"m", "n" : 1,"messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"file","file":{"filename":` + quote(name) + `,"file_data":` + quote(data) + `}}]}]}`
	}
	input := func(item string) string { return `{"model":"m", "n" : 1,"input":[` + item + `]}` }
	gem := func(key, typ, data string) string {
		return `{"contents":[{"role":"user","parts":[{"text":"look"},{"` + key + `":{"` + typ + `","data":"` + data + `"}}]}]}`
	}
	md := "data:text/markdown;base64," + b64(note)
	for _, tc := range []struct {
		name  string
		proto provider.Protocol
		body  string
		at    string // where the text is, "" for a body left as it came
		want  string
	}{
		{"chat", provider.Chat, chat("sensor.md", md), "messages.0.content.1.text", want},
		{"chat bare base64", provider.Chat, chat("sensor.md", b64(note)), "messages.0.content.1.text", want},
		{"chat unpadded", provider.Chat, chat("a.txt", strings.TrimRight(b64("ab?>"), "=")), "messages.0.content.1.text", "<file name=\"a.txt\">\nab?>\n</file>"},
		{"chat octet-stream", provider.Chat, chat("sensor.md", "data:application/octet-stream;base64,"+b64(note)), "messages.0.content.1.text", want},
		{"chat percent-encoded", provider.Chat, chat("a.txt", "data:text/plain,%E4%BD%A0%E5%A5%BD+1"), "messages.0.content.1.text", "<file name=\"a.txt\">\n你好+1\n</file>"},
		{"chat .ts, a browser's video", provider.Chat, chat("a.ts", "data:video/mp2t;base64,"+b64("let a = 1")), "messages.0.content.1.text", "<file name=\"a.ts\">\nlet a = 1\n</file>"},
		{"chat SVG", provider.Chat, chat("a.svg", "data:image/svg+xml;base64,"+b64("<svg/>")), "messages.0.content.1.text", "<file name=\"a.svg\">\n<svg/>\n</file>"},
		{"chat BOM, a name with quotes", provider.Chat, chat("a \"b\"\n.txt", b64("\ufeffhi")), "messages.0.content.1.text", "<file name=\"a &#34;b&#34; .txt\">\nhi\n</file>"},
		{"chat no name", provider.Chat, chat("", md), "messages.0.content.1.text", "<file>\n# log\ncode: KESTREL-4417\n</file>"},
		{"responses", provider.Responses, input(`{"role":"user","content":[{"type":"input_file","filename":"sensor.md","file_data":"` + md + `"}]}`), "input.0.content.0.text", want},
		{"responses nested", provider.Responses, input(`{"role":"user","content":[{"type":"input_file","file":{"filename":"sensor.md","file_data":"` + md + `"}}]}`), "input.0.content.0.text", want},
		{"responses tool", provider.Responses, input(`{"type":"function_call_output","call_id":"c","output":[{"type":"input_file","filename":"sensor.md","file_data":"` + md + `"}]}`), "input.0.output.0.text", want},
		{"responses, its own item", provider.Responses, input(`{"type":"input_file","filename":"sensor.md","file_data":"` + md + `"}`), "input.0.content.0.text", want},
		{"gemini", provider.Gemini, gem("inlineData", `displayName":"sensor.md","mimeType":"text/markdown`, b64(note)), "contents.0.parts.1.text", want},
		{"gemini snake case", provider.Gemini, gem("inline_data", `mime_type":"text/plain`, b64("hi")), "contents.0.parts.1.text", "<file>\nhi\n</file>"},

		{"chat PDF", provider.Chat, chat("a.pdf", "data:application/pdf;base64,"+b64("%PDF-1.4\nplain")), "", ""},
		{"chat PDF, no type", provider.Chat, chat("a", b64("%PDF-1.4\nplain")), "", ""},
		{"chat docx", provider.Chat, chat("a.docx", b64("PK\x03\x04\x14\x00\x00")), "", ""},
		{"chat sound", provider.Chat, chat("a.wav", "data:audio/wav;base64,"+b64("RIFF")), "", ""},
		{"chat GBK", provider.Chat, chat("a.txt", b64("\xc4\xe3\xba\xc3")), "", ""},
		{"chat empty", provider.Chat, chat("a.txt", "data:text/plain;base64,"), "", ""},
		{"chat not base64", provider.Chat, chat("a.txt", "data:text/plain;base64,# log"), "", ""},
		{"chat too long", provider.Chat, chat("a.txt", b64(strings.Repeat("a", textFileMax+1))), "", ""},
		{"gemini PDF", provider.Gemini, gem("inlineData", `mimeType":"application/pdf`, b64("%PDF-1.4\nplain")), "", ""},
		{"gemini sound", provider.Gemini, gem("inlineData", `mimeType":"audio/wav`, b64("RIFF")), "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filesAsParts(tc.proto, []byte(tc.body))
			if tc.at == "" {
				if string(out) != tc.body {
					t.Fatalf("changed: %.300s", out)
				}
				return
			}
			if got := gjson.GetBytes(out, tc.at).Str; !json.Valid(out) || got != tc.want {
				t.Fatalf("got %q in %.400s", got, out)
			}
			if tc.name == "chat" && !strings.HasPrefix(string(out), tc.body[:strings.Index(tc.body, `{"type":"file"`)]) {
				t.Fatalf("the rest changed: %.400s", out)
			}
		})
	}
}

// Through the gateway: a vendor whose API has no such file is sent its
// text, and what is masked in a message is masked in it.
func TestTextFileReachesTheModel(t *testing.T) {
	fresh(t)
	lateMasking(t, settings.Settings{})
	sent := lateVendor(t, func(string, gjson.Result) string {
		return "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	}, "m")
	s := New()
	data := "data:text/markdown;base64," + b64("code: KESTREL-4417\nmail "+lateMail+"\n")
	for path, body := range map[string]string{
		"/v1/responses":        `{"model":"probe/m","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"look"},{"type":"input_file","filename":"sensor.md","file_data":"` + data + `"}]}]}`,
		"/v1/chat/completions": `{"model":"probe/m","stream":true,"messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"file","file":{"filename":"sensor.md","file_data":"` + data + `"}}]}]}`,
	} {
		n := len(sent("m"))
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		all := sent("m")
		if rec.Code != 200 || len(all) != n+1 {
			t.Fatalf("%s: %d %.300s, sent %d", path, rec.Code, rec.Body, len(all)-n)
		}
		got := gjson.Get(all[n], "messages").Raw
		if !strings.Contains(got, "KESTREL-4417") || strings.Contains(got, "[attachment") {
			t.Fatalf("%s: the file's text didn't go: %.500s", path, got)
		}
		if strings.Contains(got, lateMail) || !latePlaceholder.MatchString(got) {
			t.Fatalf("%s: the file's address went unmasked: %.500s", path, got)
		}
	}
}

// A document Claude's agents send as text (its words under "data") reaches
// the model with what is private in it masked: a vendor that speaks
// Messages, and one it is translated for.
func TestTextDocumentMasked(t *testing.T) {
	const body = `{"model":"%s","max_tokens":64,"messages":[{"role":"user","content":[` +
		`{"type":"document","title":"notes","source":{"type":"text","media_type":"text/plain","data":"code: KESTREL-4417\nmail ` + lateMail + `\n"}},` +
		`{"type":"document","source":{"type":"text","media_type":"text/plain","data":"13800138000"}},` +
		`{"type":"text","text":"look"}]}]}`
	check := func(t *testing.T, got string) {
		t.Helper()
		if !strings.Contains(got, "KESTREL-4417") {
			t.Fatalf("the document didn't go: %.600s", got)
		}
		if strings.Contains(got, lateMail) || strings.Contains(got, "13800138000") || !latePlaceholder.MatchString(got) {
			t.Fatalf("the document went unmasked: %.600s", got)
		}
	}
	t.Run("messages", func(t *testing.T) {
		f := &fake{t: t, reply: "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"}
		setup(t, provider.Anthropic, f)
		lateMasking(t, settings.Settings{})
		post(t, "/v1/messages", fmt.Sprintf(body, "fake/m1"))
		check(t, string(f.got))
	})
	t.Run("chat", func(t *testing.T) {
		fresh(t)
		lateMasking(t, settings.Settings{})
		sent := lateVendor(t, func(string, gjson.Result) string {
			return "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
		}, "m")
		if code, out := post(t, "/v1/messages", fmt.Sprintf(body, "probe/m")); code != 200 || len(sent("m")) != 1 {
			t.Fatalf("%d %.300s", code, out)
		}
		check(t, sent("m")[0])
	})
}
