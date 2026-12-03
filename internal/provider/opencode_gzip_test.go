package provider

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
)

// CorrectRoad on X: Zen's free tier served magpie one request, then 429
// FreeUsageLimitError, while OpenCode on the same computer was served.
// OpenCode 2.4.3 and later gzip every body they send OpenCode's gateway
// (commit 1564bd56ea; packages/core/src/model-resolver.ts gzipProviders,
// packages/ai/src/protocols/shared.ts compressBody), and 2.4.4 sent its
// free request so (testdata/opencode-2.4.4-chat.json). A POST over https
// to opencode.ai or a name under it goes gzipped, its header as zlib in
// OpenCode's Bun writes it; nothing else does, and nothing goes twice.
func TestOpenCodeCompressedAsOpenCode(t *testing.T) {
	t.Cleanup(OpenCodeGzipForTests(true))
	var capture struct {
		Headers      [][2]string `json:"headers"`
		BodyEncoding string      `json:"bodyEncoding"`
	}
	b, err := os.ReadFile("testdata/opencode-2.4.4-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &capture); err != nil || capture.BodyEncoding != "gzip" {
		t.Fatalf("capture: %v %q", err, capture.BodyEncoding)
	}
	body := []byte(`{"model":"deepseek-v4.1-flash-free","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("hello ", 200) + `"}]}`)
	ask := func(method, u string, h http.Header) (*http.Request, int) {
		req, _ := http.NewRequest(method, u, bytes.NewReader(body))
		for k, v := range h {
			req.Header[k] = v
		}
		req.Header.Set("Content-Type", "application/json")
		return req, OpenCodeCompressed(req, body)
	}
	for _, u := range []string{"https://opencode.ai/inference/openai/v1/chat/completions", "https://opencode.ai/zen/go/v1/messages", "https://api.OpenCode.ai./zen/v1/responses"} {
		req, n := ask("POST", u, nil)
		sent, _ := io.ReadAll(req.Body)
		if req.Header.Get("Content-Encoding") != "gzip" || n != len(sent) || req.ContentLength != int64(n) || n >= len(body) {
			t.Fatalf("%s: Content-Encoding %q, %d bytes sent of %d (length %d)", u, req.Header.Get("Content-Encoding"), len(sent), len(body), req.ContentLength)
		}
		// no name, no time, deflate, the OS byte of the system zlib runs on
		osByte := map[string]byte{"darwin": 19, "ios": 19, "windows": 10}[runtime.GOOS]
		if osByte == 0 {
			osByte = 3
		}
		if !bytes.Equal(sent[:10], []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, osByte}) {
			t.Errorf("%s: header % x", u, sent[:10])
		}
		zr, err := gzip.NewReader(bytes.NewReader(sent))
		if err != nil {
			t.Fatal(err)
		}
		plain, _ := io.ReadAll(zr)
		if !bytes.Equal(plain, body) || !bytes.Equal(OpenCodePlain(req.Header, sent), body) {
			t.Fatalf("%s: gunzipped %.60q", u, plain)
		}
		// asked again (a redirect, a retry): the same gzipped bytes
		again, _ := req.GetBody()
		if a, _ := io.ReadAll(again); !bytes.Equal(a, sent) {
			t.Errorf("%s: asked again with %d other bytes", u, len(a))
		}
		// never twice
		if n2 := OpenCodeCompressed(req, body); n2 != len(body) {
			t.Errorf("%s: gzipped twice", u)
		}
	}
	for name, c := range map[string]struct {
		method, u string
		h         http.Header
	}{
		"another host":    {"POST", "https://api.openai.com/v1/chat/completions", nil},
		"a name like it":  {"POST", "https://notopencode.ai/zen/v1/chat/completions", nil},
		"plain http":      {"POST", "http://opencode.ai/zen/v1/chat/completions", nil},
		"a GET":           {"GET", "https://opencode.ai/zen/v1/models", nil},
		"encoded already": {"POST", "https://opencode.ai/zen/v1/chat/completions", http.Header{"Content-Encoding": {"zstd"}}},
	} {
		req, n := ask(c.method, c.u, c.h)
		sent, _ := io.ReadAll(req.Body)
		if n != len(body) || !bytes.Equal(sent, body) || req.Header.Get("Content-Encoding") == "gzip" {
			t.Errorf("%s: sent %d bytes, Content-Encoding %q", name, n, req.Header.Get("Content-Encoding"))
		}
	}
	// a body OpenCode takes past 2 MiB goes at level 1, as its does
	big := bytes.Repeat([]byte("x"), openCodeGzipFast+1)
	z, err := openCodeGzip(big)
	if err != nil || z[8] != 4 {
		t.Errorf("past 2 MiB: %v, XFL %d", err, z[8])
	}
	if z, _ := openCodeGzip(body); z[8] != 0 {
		t.Errorf("default level: XFL %d", z[8])
	}
	// a plain body reads as it is
	if got := OpenCodePlain(http.Header{}, body); !bytes.Equal(got, body) {
		t.Error("a plain body changed")
	}
	// off for the other tests' fakes
	defer OpenCodeGzipForTests(false)()
	if req, n := ask("POST", "https://opencode.ai/zen/v1/chat/completions", nil); n != len(body) || req.Header.Get("Content-Encoding") != "" {
		t.Error("gzipped while off")
	}
}
