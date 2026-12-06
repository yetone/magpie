package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
	"github.com/yetone/magpie/internal/provider"
)

// NeoPengZhile's Codex session had read many images; Codex sends the
// whole conversation each turn, screenshots inline, zstd-compressed, and
// past 128 MB decoded magpie answered 413 on all five retries (#1422).
// Such a turn is read now: a zstd body of inline images decoding to
// 136 MB, on Codex's backend path, with the gateway's own limit.
func TestImageHeavyCodexTurnIsRead(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates a few hundred MB")
	}
	img := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 1, 2, 3, 4}, 1<<17)) // ~1.3 MB each
	var turn strings.Builder
	turn.WriteString(`{"model":"gpt-5.5","input":[`)
	for i := 0; turn.Len() < 136<<20; i++ {
		if i > 0 {
			turn.WriteByte(',')
		}
		turn.WriteString(`{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`)
		turn.WriteString(img)
		turn.WriteString(`"}]}`)
	}
	turn.WriteString(`]}`)
	plain := turn.String()
	zw, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	sent := zw.EncodeAll([]byte(plain), nil)
	r := httptest.NewRequest("POST", CodexPath+"/responses", bytes.NewReader(sent))
	r.Header.Set("Content-Encoding", "zstd")
	w := httptest.NewRecorder()
	body, status, err := readBoundedRequestBody(w, r, requestLimits{})
	if err != nil {
		t.Fatalf("a %d MB image-heavy turn (%d bytes on the wire): %d %v", len(plain)>>20, len(sent), status, err)
	}
	if len(body) != len(plain) {
		t.Fatalf("read %d bytes of %d", len(body), len(plain))
	}
}

// One past the limit is still refused, and the 413 says it is magpie's
// own limit, that the provider wasn't asked, and to compact (#1422): the
// reporter saw only "request body exceeds gateway limit" and couldn't
// tell whose it was.
func TestOverLimitSaysWhoseAndWhatToDo(t *testing.T) {
	var compressed bytes.Buffer
	zw, err := zstd.NewWriter(&compressed)
	if err != nil {
		t.Fatal(err)
	}
	zw.Write([]byte(`{"model":"gpt-5.5","input":"` + strings.Repeat("x", 4096) + `"}`))
	zw.Close()
	s := New()
	s.requestLimits.body = 1024
	r := httptest.NewRequest("POST", CodexPath+"/responses", &compressed)
	r.Header.Set("Content-Encoding", "zstd")
	w := httptest.NewRecorder()
	s.codexBackend(w, r)
	if w.Code != 413 {
		t.Fatalf("status %d, want 413", w.Code)
	}
	got := w.Body.String()
	for _, want := range []string{"magpie's gateway limit of 1 KB", "the provider was not asked", "/compact", "not the model's context"} {
		if !strings.Contains(got, want) {
			t.Errorf("413 body %s doesn't say %q", got, want)
		}
	}
}

// codexMemory has this test's machine memTotal bytes of memory, as
// codexBodyLimit and bodyRoomSize read it.
func codexMemory(t *testing.T, memTotal int64) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "proc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "proc/meminfo"), []byte(fmt.Sprintf("MemTotal: %d kB\n", memTotal>>10)), 0o644); err != nil {
		t.Fatal(err)
	}
	wasGOOS, wasRoot := memGOOS, memRoot
	memGOOS, memRoot = "linux", root
	t.Cleanup(func() { memGOOS, memRoot = wasGOOS, wasRoot })
}

// A turn's limit on Codex's own path is a sixteenth of the machine's
// memory, never under the gateway's 512 MB nor over 2 GB.
func TestCodexBodyLimitFromMemory(t *testing.T) {
	for _, c := range []struct{ mem, want int64 }{
		{2 << 30, defaultBodyLimit},
		{8 << 30, defaultBodyLimit},
		{16 << 30, 1 << 30},
		{24 << 30, 1536 << 20},
		{64 << 30, codexBodyMost},
	} {
		codexMemory(t, c.mem)
		if got := codexBodyLimit(); got != c.want {
			t.Errorf("%d GiB: %d MiB, want %d MiB", c.mem>>30, got>>20, c.want>>20)
		}
	}
	// memory not known is not a small machine, nor a large one
	memGOOS, memRoot = "linux", t.TempDir()
	if got := codexBodyLimit(); got != defaultBodyLimit {
		t.Errorf("unknown: %d MiB", got>>20)
	}
}

// dallascao on Discord: Codex generating images and revising them again
// and again, until magpie answered 413 "over magpie's gateway limit of
// 512 MB (decoded)" on /backend-api/codex/responses, while Codex signed
// in to OpenAI went on. Codex keeps each generated image in the
// conversation as a function_call_output's input_image, and over HTTP
// sends it whole every turn. On a 16 GB machine such a turn of a little
// over 512 MB, on one of Codex's own models, now reaches the ChatGPT
// backend whole; the same turn for a magpie model is still refused, as a
// magpie model's turn is translated at several times its size, and the
// 413 says Codex's own models take more.
func TestCodexGeneratedImagesPastOldLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates a few GB")
	}
	codexMemory(t, 16<<30)
	// a 516MB turn is scanned and parsed a few times before routing, which
	// takes ~3s without -race and ~15s to 34s under it on a loaded box
	// (#5281): the cut stays for a real build
	largeBodyRoom(t)
	setup(t, provider.Chat, &fake{t: t})
	var got atomic.Int64
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		got.Store(n)
		w.Header()["Content-Type"] = nil
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1"}}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":9,"output_tokens":2}}}`))
	})
	// a generated 1536x1024 PNG of ~3 MB, ~4 MB as base64
	img := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 5, 6, 7, 8}, 3<<17))
	var turn bytes.Buffer
	turn.Grow(defaultBodyLimit + 16<<20)
	turn.WriteString(`{"model":"gpt-5.5","stream":true,"store":false,"input":[`)
	for i := 0; turn.Len() <= defaultBodyLimit+4<<20; i++ {
		if i > 0 {
			turn.WriteByte(',')
		}
		fmt.Fprintf(&turn, `{"type":"message","role":"user","content":[{"type":"input_text","text":"bluer, take %d"}]},`, i)
		fmt.Fprintf(&turn, `{"type":"function_call","name":"imagegen","namespace":"image_gen","arguments":"{\"prompt\":\"a cat, take %d\"}","call_id":"call_%d"},`, i, i)
		fmt.Fprintf(&turn, `{"type":"function_call_output","call_id":"call_%d","output":[{"type":"input_image","image_url":"data:image/png;base64,%s","detail":"high"}]}`, i, img)
	}
	turn.WriteString(`]}`)
	body := turn.Bytes()
	post := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-1")
		New().Handler().ServeHTTP(rec, req)
		return rec
	}
	start := time.Now()
	rec := post()
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"input_tokens":9`) {
		t.Fatalf("a %d MB turn of generated images: %d %.300s", len(body)>>20, rec.Code, rec.Body.String())
	}
	if got.Load() < int64(len(body))-1<<20 {
		t.Fatalf("the backend got %d bytes of %d", got.Load(), len(body))
	}
	t.Logf("a %d MB turn went on in %s", len(body)>>20, time.Since(start))

	got.Store(0)
	copy(body[len(`{"model":"`):], "x/gpt-5") // a magpie model, as long as gpt-5.5
	rec = post()
	if rec.Code != 413 || got.Load() != 0 {
		t.Fatalf("a magpie model's %d MB turn: %d, backend got %d", len(body)>>20, rec.Code, got.Load())
	}
	for _, want := range []string{"magpie's gateway limit of 512 MB", "the provider was not asked", "one of Codex's own models takes up to 1024 MB", "/compact"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("413 %s doesn't say %q", rec.Body.String(), want)
		}
	}
}

// A thread of inline images over the limit of a magpie model is told to
// compact, and its compaction goes, with the images as a note, rather than
// being refused at the same limit (#7938): the summary is made and the
// next turn goes on from it. Any magpie model, not only one vendor's.
func TestOversizedImageThreadCompactsAndGoesOn(t *testing.T) {
	if testing.Short() {
		t.Skip("512 MiB request")
	}
	codexMemory(t, 32<<30)
	largeBodyRoom(t)
	f := &fake{t: t, reply: wholeSummary(provider.Responses)}
	setup(t, provider.Responses, f)
	up := httptest.NewServer(f)
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"m1"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.Grow(defaultBodyLimit + 2<<20)
	b.WriteString(`{"model":"relay/m1","stream":true,"input":[`)
	img := strings.Repeat("AAAA", 1<<18)
	for b.Len() <= defaultBodyLimit {
		b.WriteString(`{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`)
		b.WriteString(img)
		b.WriteString(`"}]},`)
	}
	b.WriteString(`{"role":"user","content":"keep-this-detail"},{"type":"compaction_trigger"}]}`)
	code, response := codexPost(t, b.String())
	if code != 200 || compactedText(t, response) != "SUMMARY" || !bytes.Contains(f.got, []byte("keep-this-detail")) || !bytes.Contains(f.got, []byte("Historical image omitted")) {
		t.Fatalf("compaction status %d, provider bytes %d", code, len(f.got))
	}
	var sealed string
	for _, ev := range events(response) {
		if item, ok := ev["item"].(map[string]any); ok && item["type"] == "compaction" {
			sealed, _ = item["encrypted_content"].(string)
		}
	}
	if sealed == "" {
		t.Fatal("missing compaction item")
	}
	code, _ = codexPost(t, `{"model":"relay/m1","stream":true,"input":[{"type":"compaction","encrypted_content":"`+sealed+`"},{"role":"user","content":"continue"}]}`)
	if code != 200 || !bytes.Contains(f.got, []byte("SUMMARY")) {
		t.Fatalf("continuation status %d", code)
	}
}

// A long tool output clipped for a summary keeps whole characters at both
// ends, in the request made to fit the limit and in the summary's text.
func TestSummaryClipKeepsWholeCharacters(t *testing.T) {
	output := strings.Repeat("界", 150_000)
	body := []byte(`{"input":[{"type":"function_call_output","output":"` + output + `"},{"type":"compaction_trigger"}]}`)
	got := summaryUnder(body, int64(len(body)-1))
	if len(got) >= len(body) || !json.Valid(got) {
		t.Fatalf("output was not compacted as valid JSON: %d bytes", len(got))
	}
	text := getIn(got, "input.0.output").String()
	if !utf8.ValidString(text) || strings.ContainsRune(text, utf8.RuneError) ||
		!strings.HasPrefix(text, "界界") || !strings.HasSuffix(text, "界界") || !strings.Contains(text, "\n…\n") {
		t.Fatalf("truncated tool output lost UTF-8 content: prefix %q, suffix %q", text[:min(len(text), 16)], text[max(0, len(text)-16):])
	}
	_, said := itemText(map[string]any{"type": "function_call_output", "output": strings.Repeat("界", 2000)})
	if !utf8.ValidString(said) || !strings.HasPrefix(said, "界") || !strings.HasSuffix(said, "界") {
		t.Fatalf("a summary's tool output cut a character: prefix %q, suffix %q", said[:min(len(said), 16)], said[max(0, len(said)-16):])
	}
}

// A turn that asks no summary, a malformed input and a summary request
// still over the limit once trimmed go as they came.
func TestSummaryUnderKeepsWhatItCannotUse(t *testing.T) {
	image := `{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + strings.Repeat("A", 600) + `"}]}`
	for _, tail := range []string{
		`{"role":"user","content":"normal turn"}`,
		`"invalid item",{"type":"compaction_trigger"}`,
		`{"role":"user","content":"` + strings.Repeat("x", 512) + `"},{"type":"compaction_trigger"}`,
	} {
		body := []byte(`{"input":[` + image + "," + tail + "]}")
		if got := summaryUnder(body, 256); !bytes.Equal(got, body) {
			t.Fatal("an ordinary, malformed or still oversized request was changed")
		}
	}
}
