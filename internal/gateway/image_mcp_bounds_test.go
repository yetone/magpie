package gateway

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// drawnReply is an images API's answer of n images of size bytes each,
// and the images.
func drawnReply(t *testing.T, n, size int) (*replyRecorder, [][]byte) {
	t.Helper()
	type item struct {
		B64 string `json:"b64_json"`
	}
	var items []item
	var imgs [][]byte
	for range n {
		img := make([]byte, size)
		rand.Read(img)
		copy(img, "\x89PNG\r\n\x1a\n")
		imgs = append(imgs, img)
		items = append(items, item{base64.StdEncoding.EncodeToString(img)})
	}
	rec := &replyRecorder{header: http.Header{}}
	if err := json.NewEncoder(&rec.body).Encode(map[string]any{"model": "m", "data": items}); err != nil {
		t.Fatal(err)
	}
	return rec, imgs
}

// finishedDrawing is a job of generate_image's that has drawn n images of
// size bytes each, and the images.
func finishedDrawing(t *testing.T, s *Server, n, size int) (*imageJob, [][]byte) {
	t.Helper()
	rec, imgs := drawnReply(t, n, size)
	j := s.imageMCPStart("", nil, func() map[string]any { return s.imageMCPDrawn(rec, "", "http://127.0.0.1:3425", "") })
	<-j.done
	return j, imgs
}

func heapNow() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// TestImageMCPFinishedJobsHoldNoImages: a finished drawing is kept for an
// hour for generation_result to answer, without the images in it: they are
// on disk. Four drawings of four 4 MB images kept 85 MB of base64 in
// memory, and nothing said how many drawings.
func TestImageMCPFinishedJobsHoldNoImages(t *testing.T) {
	s, _ := easeled(t)
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Cleanup(s.imageStore.running.Wait)
	const each = 4 << 20
	before := heapNow()
	var last *imageJob
	var drew [][]byte
	for range 4 {
		last, drew = finishedDrawing(t, s, 4, each)
	}
	grew := heapNow() - before - 4*each // drew
	if grew > 12<<20 {
		t.Errorf("four finished drawings hold %d MB of memory", grew>>20)
	}
	// and the answer has them all the same
	m := readImageReply(t, imagePost(s.Handler(), "127.0.0.1:5000", imageToolCall(GenerationResultTool, map[string]any{"id": last.id})))
	var got [][]byte
	for _, c := range m.Result.Content {
		if c.Type == "image" {
			b, err := base64.StdEncoding.DecodeString(c.Data)
			if err != nil || c.MimeType != "image/png" {
				t.Fatalf("%q: %v", c.MimeType, err)
			}
			got = append(got, b)
		}
	}
	if m.Result.IsError || len(got) != len(drew) {
		t.Fatalf("%d images in the answer, not %d: %.300s", len(got), len(drew), m.Result.Content[0].Text)
	}
	for i := range got {
		if !bytes.Equal(got[i], drew[i]) {
			t.Errorf("image %d isn't the one drawn", i)
		}
	}
	if n := strings.Count(m.meta(FilesMeta), `"inline":true`); n != 4 {
		t.Errorf("%d files said to be in the answer: %s", n, m.meta(FilesMeta))
	}
}

// TestImageMCPSaysAnImageIsGone: an image that is kept no more isn't
// answered as one that is.
func TestImageMCPSaysAnImageIsGone(t *testing.T) {
	s, _ := easeled(t)
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Cleanup(s.imageStore.running.Wait)
	j, drew := finishedDrawing(t, s, 2, 64<<10)
	gone := func(which int) {
		st := &s.imageStore
		st.mu.Lock()
		defer st.mu.Unlock()
		name := st.order[which]
		st.order = append(st.order[:which:which], st.order[which+1:]...)
		st.drop(name)
	}
	ask := func() imageReply {
		return readImageReply(t, imagePost(s.Handler(), "127.0.0.1:5000", imageToolCall(GenerationResultTool, map[string]any{"id": j.id})))
	}
	gone(0)
	m := ask()
	var in []string
	for _, c := range m.Result.Content {
		if c.Type == "image" {
			in = append(in, c.Data)
		}
	}
	if m.Result.IsError || len(in) != 1 || in[0] != base64.StdEncoding.EncodeToString(drew[1]) {
		t.Errorf("with one of two gone: %d images, error %v", len(in), m.Result.IsError)
	}
	if !strings.Contains(m.Result.Content[0].Text, "no longer kept") {
		t.Errorf("nothing says one is gone: %s", m.Result.Content[0].Text)
	}
	var files []MadeFile
	if err := json.Unmarshal([]byte(m.meta(FilesMeta)), &files); err != nil || len(files) != 1 || !files[0].Inline {
		t.Errorf("the files named: %s", m.meta(FilesMeta))
	}
	gone(0)
	if m := ask(); !m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, "no longer kept") {
		t.Errorf("with both gone: error %v, %s", m.Result.IsError, m.Result.Content[0].Text)
	}
}

// heldPainter is an images API that answers no one until let is called;
// asked counts who has asked it. Its model is slow/gpt-image-1.
func heldPainter(t *testing.T, s *Server) (asked *atomic.Int32, let func()) {
	t.Helper()
	asked = &atomic.Int32{}
	open := make(chan struct{})
	let = sync.OnceFunc(func() { close(open) })
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		asked.Add(1)
		<-open
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`)
	}))
	t.Cleanup(func() {
		let()
		s.imageStore.running.Wait()
		up.Close()
	})
	if err := provider.Save(provider.Provider{ID: "slow", Name: "Slow", Chat: up.URL + "/v1", Key: "key", Models: []string{"gpt-image-1"}}); err != nil {
		t.Fatal(err)
	}
	return asked, let
}

// TestImageMCPDrawsABoundedNumberAtOnce: a drawing goes on without the call
// that began it, holding what it was asked with, so no more are begun than
// some while they go on.
func TestImageMCPDrawsABoundedNumberAtOnce(t *testing.T) {
	s, _ := easeled(t)
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	was := imageMCPWithin
	imageMCPWithin = time.Millisecond
	t.Cleanup(func() { imageMCPWithin = was })
	asked, let := heldPainter(t, s)
	h := s.Handler()
	draw := func() imageReply {
		return readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateImageTool, map[string]any{"prompt": "a magpie", "model": "slow/gpt-image-1"})))
	}
	begun, said := 0, ""
	for range 150 {
		if m := draw(); m.Result.IsError {
			said = m.Result.Content[0].Text
		} else {
			begun++
		}
	}
	if begun > 100 || begun < 16 {
		t.Errorf("%d drawings at once", begun)
	}
	if !strings.Contains(said, "being made") {
		t.Errorf("the refusal: %q", said)
	}
	let()
	s.imageStore.running.Wait()
	if n := int(asked.Load()); n != begun {
		t.Errorf("%d begun, %d asked for", begun, n)
	}
	// and once they are done there is room again
	if m := draw(); m.Result.IsError {
		t.Errorf("after them: %s", m.Result.Content[0].Text)
	}
}

// TestImageMCPReferencesAreBounded: a file on this computer is named in a
// few bytes and read whole, once per name, so the names are counted before
// any is read. 200 names of a 1 MB file had about 5 GB allocated in all,
// and 270 MB of data URLs held at once.
func TestImageMCPReferencesAreBounded(t *testing.T) {
	s, e := easeled(t)
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Cleanup(s.imageStore.running.Wait)
	path := filepath.Join(t.TempDir(), "one.png")
	img := make([]byte, 1<<20)
	copy(img, "\x89PNG\r\n\x1a\n")
	if err := os.WriteFile(path, img, 0o600); err != nil {
		t.Fatal(err)
	}
	refs := make([]string, 200)
	for i := range refs {
		refs[i] = path
	}
	h := s.Handler()
	for _, tool := range []string{GenerateImageTool, GenerateVideoTool} {
		var m imageReply
		took := takenBy(func() {
			m = readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(tool, map[string]any{"prompt": "a magpie", "reference_images": refs})))
		})
		if !m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, "reference_images") {
			t.Errorf("%s: %.300s", tool, m.Result.Content[0].Text)
		}
		if took > 32<<20 {
			t.Errorf("%s took %d MB for them", tool, took>>20)
		}
	}
	if n := len(e.got("/v1/images/edits")); n != 0 {
		t.Errorf("%d edits were asked for", n)
	}
	if m := readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateImageTool, map[string]any{"prompt": "a magpie", "model": "art/gpt-image-1", "reference_images": refs[:3]}))); m.Result.IsError {
		t.Errorf("three of them: %s", m.Result.Content[0].Text)
	}
}

// TestImageMCPReferencesUnderWayAreBounded: a drawing goes on after the
// call that began it, its reference images with it, so all of theirs
// together are bounded too, one that is larger alone let past.
func TestImageMCPReferencesUnderWayAreBounded(t *testing.T) {
	var st imageMCPStore
	hold, over, _ := st.begin()
	if !hold(imageMCPGoingRefs + 1) {
		t.Error("one drawing alone wasn't let past")
	}
	second, end, _ := st.begin()
	if second(1) {
		t.Error("another's were held beside it")
	}
	over()
	if !second(imageMCPGoingRefs) {
		t.Error("no room after the first ended")
	}
	end()
	if st.going != 0 || st.refs != 0 {
		t.Errorf("%d under way holding %d once all ended", st.going, st.refs)
	}
}
