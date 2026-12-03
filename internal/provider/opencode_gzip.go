package provider

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
)

// Since 2.4.3 (commit 1564bd56ea, "perf(core): gzip request bodies sent to
// OpenCode endpoints", 2026-11-29) OpenCode sends every request body to
// its own gateway gzipped: the opencode and opencode-go providers, over
// https to opencode.ai or a name under it (packages/core/src/
// model-resolver.ts, gzipProviders and defaultEncoding), at zlib's
// default level, level 1 past 2 MiB (packages/ai/src/protocols/shared.ts,
// compressBody), with content-encoding gzip. 2.4.4 sent Zen's free tier
// nothing else on 2026-12-02 (testdata/opencode-2.4.4-chat.json). A plain
// body under a User-Agent of 2.4.3 or later is a request no OpenCode
// sends: CorrectRoad on X had one free request served, the next 429
// FreeUsageLimitError ("Free models work in OpenCode"), while OpenCode on
// the same computer was served.

// openCodeGzipOff leaves bodies to OpenCode's gateway plain, for tests
// alone: the fakes of most of the gateway's and provider's tests read the
// body as it comes, so those packages' TestMain sets it
// (OpenCodeGzipForTests(false)), and the tests of the compression clear
// it again.
var openCodeGzipOff atomic.Bool

// OpenCodeGzipForTests sets whether bodies to OpenCode's gateway go
// gzipped, for a test, and returns what puts it back.
func OpenCodeGzipForTests(on bool) (restore func()) {
	was := openCodeGzipOff.Swap(!on)
	return func() { openCodeGzipOff.Store(was) }
}

// openCodeGzipFast is the size past which OpenCode gzips at level 1
// (fastGzipThreshold, measured in the body's characters).
const openCodeGzipFast = 2 << 20

// OpenCodeCompressed sends req's body, body, gzipped as OpenCode 2.4.3 and
// later send theirs, when req is a POST over https to OpenCode's gateway
// (OpenCodeURL), and as it is otherwise. It is called once the body is
// final and signed, and returns the bytes that go on the wire. The body
// is still the plain body everywhere magpie keeps or shows it; a request
// asked again from req (GetBody) is the gzipped one, with its header.
func OpenCodeCompressed(req *http.Request, body []byte) int {
	if req.Method != http.MethodPost || openCodeGzipOff.Load() || len(body) == 0 ||
		req.URL == nil || req.URL.Scheme != "https" || !openCodeHost(req.URL.Hostname()) {
		return len(body)
	}
	if enc := req.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		return len(body) // already encoded: never twice
	}
	z, err := openCodeGzip(body)
	if err != nil {
		return len(body) // as OpenCode, a failure sends it plain
	}
	SetBody(req, z)
	req.Header.Del("Content-Length")
	req.Header.Set("Content-Encoding", "gzip")
	return len(z)
}

// openCodeGzip is body gzipped as the zlib in OpenCode's Bun writes it:
// no name or time, the OS byte zlib gives the system it runs on (19 on
// macOS, 10 on Windows, 3 elsewhere: Bun 1.4.2's gzipSync on macOS writes
// 1f8b0800000000000013), and zlib's default level, or 1 past
// openCodeGzipFast.
func openCodeGzip(body []byte) ([]byte, error) {
	level := gzip.DefaultCompression
	if len(body) > openCodeGzipFast {
		level = gzip.BestSpeed
	}
	var b bytes.Buffer
	b.Grow(len(body)/4 + 64)
	w, err := gzip.NewWriterLevel(&b, level)
	if err != nil {
		return nil, err
	}
	switch runtime.GOOS {
	case "darwin", "ios":
		w.OS = 19
	case "windows":
		w.OS = 10
	default:
		w.OS = 3
	}
	if _, err := w.Write(body); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// OpenCodePlain is a body req sends, read back plain: gunzipped when req
// says it went gzipped (OpenCodeCompressed), else as it is.
func OpenCodePlain(h http.Header, sent []byte) []byte {
	if !strings.EqualFold(h.Get("Content-Encoding"), "gzip") {
		return sent
	}
	r, err := gzip.NewReader(bytes.NewReader(sent))
	if err != nil {
		return sent
	}
	defer r.Close()
	var b bytes.Buffer
	if _, err := b.ReadFrom(r); err != nil {
		return sent
	}
	return b.Bytes()
}
