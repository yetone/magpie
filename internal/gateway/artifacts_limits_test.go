package gateway

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// bigFile is a file of n bytes in dir, sparse where the file system
// makes it so, with mark written at its end.
func bigFile(t *testing.T, dir, name string, n int64, mark string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(n); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte(mark), n-int64(len(mark))); err != nil {
		t.Fatal(err)
	}
	return p
}

// An agent publishes a file past the old 16 MiB a file and 64 MiB a
// version by its path (eric0x42 on X), and the page's browser reads a
// range of it without magpie reading the file whole; one past the new
// limit is refused with the limit named.
func TestArtifactsPublishBigFileByPath(t *testing.T) {
	h := artifacts(t)
	wd := t.TempDir()
	os.WriteFile(filepath.Join(wd, "film.html"), []byte(`<!doctype html><title>Film</title><video src="v.mp4"></video>`), 0o600)
	const n = 64<<20 + 1
	bigFile(t, wd, "v.mp4", n, "END!")
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"file_path": "film.html", "files": map[string]any{"v.mp4": "v.mp4"},
	}, MemoryCwdHeader, wd, MemoryClientHeader, "codex-mcp-client")
	if isErr {
		t.Fatalf("a 64 MiB + 1 file by path: %s", said)
	}
	id := publishedID(t, said)
	if a, _ := artifact.Get(id); a.Latest().Size <= 64<<20 {
		t.Fatalf("version size %d", a.Latest().Size)
	}

	// the file was read whole before: 64 MiB for every range a video
	// asks. TotalAlloc counts every goroutine, so the least of three
	// requests is the request's own cost.
	var used uint64
	for i := range 3 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		w := pageGet(h, ArtifactPagePath+id+"/v.mp4", "Origin", "null", "Sec-Fetch-Mode", "cors", "Range", "bytes=-4")
		runtime.ReadMemStats(&after)
		if w.Code != http.StatusPartialContent || w.Body.String() != "END!" || w.Header().Get("Content-Range") != "bytes 67108861-67108864/67108865" {
			t.Fatalf("a range of the video: %d %v %q", w.Code, w.Header(), w.Body.String())
		}
		if d := after.TotalAlloc - before.TotalAlloc; i == 0 || d < used {
			used = d
		}
	}
	if used > 16<<20 {
		t.Errorf("a 4-byte range allocated %d MiB", used>>20)
	}

	bigFile(t, wd, "huge.bin", artifact.MaxFile+1, "x")
	said, isErr = artifactsCall(t, h, artifactPublishTool, map[string]any{
		"id": id, "files": map[string]any{"huge.bin": "huge.bin"},
	}, MemoryCwdHeader, wd, MemoryClientHeader, "codex-mcp-client")
	if !isErr || !strings.Contains(said, "a file is at most 512 MiB") {
		t.Fatalf("a file over 512 MiB: %v %s", isErr, said)
	}

	// the tool says the limits
	list := mcpPostTo(h, ArtifactsMCPPath, "127.0.0.1:50000", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if raw := list.Body.String(); !strings.Contains(raw, "A file is at most 512 MiB (an HTML one 16 MiB) and a version 1 GiB; content given inline comes to at most 64 MiB a call") {
		t.Errorf("publish_artifact doesn't say its limits: %.300s", raw)
	}
}

// A page's own publish carries at most 64 MiB, read whole, and says so;
// a version still grows past 64 MiB over several publishes.
func TestArtifactPagePublishPastTheOldVersionLimit(t *testing.T) {
	h := artifacts(t)
	a := selfPage(t, `{"artifact": {}}`, nil)
	tok := ptok(t, a.ID)
	part := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 40<<20))
	for i, name := range []string{"a.bin", "b.bin"} {
		code, out := pageCall(h, a.ID, "publish", map[string]any{"t": tok, "base": i + 1, "files": map[string]any{name: map[string]any{"base64": part}}})
		if code != 200 {
			t.Fatalf("publish %s: %d %v", name, code, out)
		}
	}
	if b, _ := artifact.Get(a.ID); b.Latest().N != 3 || b.Latest().Size <= 80<<20 {
		t.Fatalf("the version: %+v", b.Latest())
	}

	over := strings.Repeat("A", artifactPublishBody+1)
	code, out := pageCall(h, a.ID, "publish", map[string]any{"t": tok, "base": 3, "files": map[string]any{"c.bin": map[string]any{"base64": over}}})
	e, _ := out["error"].(map[string]any)
	if code != 413 || errCode(out) != "too_large" || !strings.Contains(e["message"].(string), "at most 64 MiB") {
		t.Fatalf("a publish over 64 MiB: %d %v", code, e)
	}
}
