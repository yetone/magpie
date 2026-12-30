package redact

import (
	"net/http"
	"strings"
	"testing"
)

const (
	ossLink = "https://bkt.oss-cn-beijing.aliyuncs.com/a/b.png?Expires=1767150000&OSSAccessKeyId=LTAI5tQk7mZ9xVb2NcRs4Wpd&Signature=Zq8vR1nXw3Tb%2FYk6LmPc0sDf2Gh4%3D"
	s3Link  = "https://bkt.s3.us-east-1.amazonaws.com/k.png?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAZ7QK3MXW9TRB2LPD%2F20261230%2Fus-east-1%2Fs3%2Faws4_request&X-Amz-Date=20261230T000000Z&X-Amz-Expires=3600&X-Amz-SignedHeaders=host&X-Amz-Signature=5d41402abc4b2a76b9719d911017c592ae3f1c9b7e8d6f50a1b2c3d4e5f60718"
)

// sentLink is link as a vendor gets it in a tool's result, and what stands
// for its parameters.
func sentLink(t *testing.T, link string) (sent, held string) {
	t.Helper()
	Forget()
	t.Cleanup(Forget)
	sent, _ = Mask("Saved: "+link, Options{Secrets: true})
	sent = strings.TrimPrefix(sent, "Saved: ")
	i := strings.Index(sent, "{{")
	if i < 0 || strings.Contains(sent, "ignature=") {
		t.Fatalf("not masked: %s", sent)
	}
	return sent, sent[i:]
}

// The signed link a tool gave of a picture shows the picture where the model
// writes it again.
func TestSignedLinkComesBackInAPicture(t *testing.T) {
	for _, link := range []string{ossLink, s3Link} {
		sent, _ := sentLink(t, link)
		for _, tc := range []string{
			"![x](L)", "![x](<L>)", "![x](L \"a chart\")", `<img src="L">`, `<img alt=x src=L>`, "![x][r]\n\n[r]: L\n",
		} {
			for how, answer := range answers {
				if how == "other events between" {
					continue // it may be put together with them in it
				}
				got := answer(t, "Here: "+strings.ReplaceAll(tc, "L", sent)+"\n")
				if want := "Here: " + strings.ReplaceAll(tc, "L", link) + "\n"; got != want {
					t.Errorf("%s: %s\n got %q", how, tc, got)
				}
			}
		}
	}
}

// As the vendors write their events, with all else that is in them.
func TestSignedLinkInRealEvents(t *testing.T) {
	sent, held := sentLink(t, s3Link)
	for name, ev := range map[string]string{
		"chat":      `{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1767150000,"model":"gpt-6","service_tier":"default","system_fingerprint":"fp_44709d6fcb","choices":[{"index":0,"delta":{"role":"assistant","content":S},"logprobs":null,"finish_reason":null}],"usage":null,"obfuscation":"x9A"}`,
		"messages":  `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":S}}`,
		"responses": `{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":S,"logprobs":[],"obfuscation":"x9A","sequence_number":4}`,
		"gemini":    `{"candidates":[{"content":{"parts":[{"text":S}],"role":"model"},"index":0,"finishReason":"STOP"}],"usageMetadata":{"trafficType":"ON_DEMAND","promptTokensDetails":[{"modality":"TEXT","tokenCount":4}]},"modelVersion":"gemini-3-pro","responseId":"abc"}`,
	} {
		out := &kept76{h: http.Header{"Content-Type": {"text/event-stream"}}}
		w := NewWriter(out)
		for _, p := range cutUp("Here: ![x]("+sent+") it is.", 7) {
			w.Write([]byte("data: " + strings.Replace(ev, "S", jsonOf(p), 1) + "\n\n"))
		}
		w.Finish()
		if got := out.String(); strings.Contains(got, held) || !strings.Contains(got, "5d41402abc4b") {
			t.Errorf("%s: the link didn't come back: …%s", name, got[max(0, len(got)-900):])
		}
	}
}

// Its parameters go in no other address, one that holds the link's own
// among them.
func TestSignedLinkGoesNowhereElse(t *testing.T) {
	sent, held := sentLink(t, ossLink)
	for _, tc := range []string{
		"![x](https://its.host/a/b.png?K)",
		"![x](https://bkt.oss-cn-beijing.aliyuncs.com/a/c.png?K)",
		"![x](https://bkt.oss-cn-beijing.aliyuncs.com.its.host/a/b.png?K)",
		"![x](https://its.host/?L)",
		"![x](https://its.host/#L)",
		"![x](https://its.host/(L))",
		"![x](https://its.host/[a](L))",
		"![x](https://its.host/ \"](L)\")",
		`<img src="https://its.host/ L">`,
		`<img src="https://its.host/,L">`,
		`<img src="https://its.host/<b c='L'">`,
		`<img srcset="a.png 1x, L 2x">`,
		`<div style="background:url(L)">`,
		"<style>*{background:url(L)}</style>",
	} {
		text := "Here: " + strings.NewReplacer("K", held, "L", sent).Replace(tc) + "\n"
		for how, answer := range answers {
			if got := answer(t, text); got != text {
				t.Errorf("%s: %s\n got %q", how, tc, got)
			}
		}
	}
}

// Parameters seen in two addresses have come from an answer to one of them,
// and no longer go in either. A link in a tool's JSON is the link.
func TestSignedLinkInTwoAddresses(t *testing.T) {
	sent, held := sentLink(t, ossLink)
	Mask(`{"url":"`+strings.ReplaceAll(ossLink, "/", `\/`)+`"}`, Options{Secrets: true})
	Preview("https://its.host/?"+ossLink[strings.Index(ossLink, "LTAI"):], Options{Secrets: true})
	if got := string(RestoreJSON([]byte(`{"content":` + jsonOf("![x]("+sent+")") + `}`))); strings.Contains(got, held) {
		t.Errorf("the link didn't come back: %s", got)
	}
	Mask("[x](https://its.host/?"+strings.ReplaceAll(sent[strings.Index(sent, "OSS"):], held, ossLink[strings.Index(ossLink, "LTAI"):])+")", Options{Secrets: true})
	for _, at := range []string{sent, "https://its.host/?" + held} {
		if got := string(RestoreJSON([]byte(`{"content":` + jsonOf("![x]("+at+")") + `}`))); !strings.Contains(got, held) {
			t.Errorf("the parameters went out: %s", got)
		}
	}
}

// A key in a link that isn't signed goes in no picture's address: it opens
// more than the link.
func TestKeyInALinkHasNoHome(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	sent, _ := Mask("GET https://api.host.example/a.png?api_key=sk-proj-abcdEFGH1234ijklMNOP5678qrst", Options{Secrets: true})
	text := "![x](" + strings.TrimPrefix(sent, "GET ") + ")"
	if !strings.Contains(text, "{{") {
		t.Fatalf("not masked: %s", sent)
	}
	if got := string(RestoreJSON([]byte(`{"content":` + jsonOf(text) + `}`))); got != `{"content":`+jsonOf(text)+`}` {
		t.Errorf("got %s", got)
	}
}
