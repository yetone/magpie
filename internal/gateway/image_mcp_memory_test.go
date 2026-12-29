package gateway

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

// heapUnder is how many bytes of the heap are held by what was allocated
// under the function named fn. The process's whole heap says less: a test
// that ran before this one still winds down beside it, and its bytes were
// counted as this one's (#6890). An allocation of MemProfileRate (512 KB)
// or more is always in the profile, and a freed one is out of it once the
// collection after the one that freed it is done.
func heapUnder(fn string) int64 {
	runtime.GC()
	runtime.GC()
	recs := make([]runtime.MemProfileRecord, 1024)
	for {
		n, ok := runtime.MemProfile(recs, false)
		if ok {
			recs = recs[:n]
			break
		}
		recs = make([]runtime.MemProfileRecord, n+256)
	}
	var held int64
	for _, r := range recs {
		frames := runtime.CallersFrames(r.Stack())
		for more := true; more; {
			var f runtime.Frame
			f, more = frames.Next()
			if strings.HasSuffix(f.Function, "."+fn) {
				held += r.InUseBytes()
				break
			}
		}
	}
	return held
}

// drawnForHeap has the image MCP server take a reply of drawings, copied
// here so that the reply itself is counted by heapUnder too.
//
//go:noinline
func drawnForHeap(s *Server, body []byte) map[string]any {
	rec := &replyRecorder{header: http.Header{}}
	rec.body.Write(body)
	return s.imageMCPDrawn(rec, "", "http://127.0.0.1:3425", "")
}

// Images the image MCP server draws are kept for an hour so a link can
// download them. Kept in memory, five 12 MB drawings were 60 MB of the
// process's heap until an hour later or the next drawing (tnt12231 on X:
// magpie's memory at 1 GB+ while drawing). They are kept on disk, and the
// reply they came in is let go.
func TestImageMCPKeepsDrawingsOffTheHeap(t *testing.T) {
	s, _ := easeled(t)
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	body := func() []byte {
		img := make([]byte, 12<<20)
		rand.Read(img)
		copy(img, "\x89PNG\r\n\x1a\n")
		b64 := base64.StdEncoding.EncodeToString(img)
		type item struct {
			B64 string `json:"b64_json"`
		}
		b, _ := json.Marshal(map[string]any{"model": "m", "data": []item{{b64}, {b64}}})
		return b
	}()

	for range 3 {
		if res := drawnForHeap(s, body); res["isError"] == true {
			t.Fatalf("%v", res)
		}
	}
	st := &s.imageStore
	st.mu.Lock()
	n, kept := len(st.files), st.bytes
	st.mu.Unlock()
	if n != 6 || kept < 6*(12<<20) {
		t.Fatalf("kept %d files, %d bytes", n, kept)
	}
	// 72 MB of drawings are kept: the heap holds none of them
	if held := heapUnder("drawnForHeap"); held > 1<<20 {
		t.Fatalf("the heap holds %d MB of the %d MB of drawings kept", held>>20, kept>>20)
	}
}
