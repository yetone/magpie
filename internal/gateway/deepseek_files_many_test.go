package gateway

import (
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
)

// A request's images are uploaded some at a time over its turns: one of
// very many tiny pictures began an upload, and a goroutine, for each,
// which went on after the request had ended.
func TestDeepSeekUploadsBegunAtOnce(t *testing.T) {
	s, u := dsSetup(t)
	u.slowUpload = make(chan struct{})
	wait := dsWaitMax
	dsWaitMax = 50 * time.Millisecond
	t.Cleanup(func() { dsWaitMax = wait })
	const many = 3_000
	var parts strings.Builder
	for i := range many {
		b64 := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "\x89PNG\r\n\x1a\nimage %06d", i))
		fmt.Fprintf(&parts, `,{"type":"image_url","image_url":{"url":"data:image/png;base64,%s"}}`, b64)
	}
	body := `{"model":"deepseek/deepseek-flash","stream":false,"messages":[{"role":"user","content":[{"type":"text","text":"what are they"}` + parts.String() + `]}]}`
	ask := func() {
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("answered %d: %.200s", w.Code, w.Body)
		}
	}
	ask()
	begun := len(dsWaitingFlights())
	if begun == 0 || begun > 300 {
		t.Errorf("%d uploads begun for one request", begun)
	}
	// another request's are no more beside them
	ask()
	if n := len(dsWaitingFlights()); n > 300 {
		t.Errorf("%d uploads begun for two requests", n)
	}
	close(u.slowUpload)
	waitFor(t, "the uploads to end", func() bool { return len(dsWaitingFlights()) == 0 })
	// what is up goes by file next turn, and more of the rest is begun
	ask()
	waitFor(t, "the next uploads to end", func() bool { return len(dsWaitingFlights()) == 0 })
	if n := len(u.uploaded()); n < 2*begun && begun < many {
		t.Errorf("%d uploaded over three turns, %d of them in the first", n, begun)
	}
	if got := strings.Count(u.last("/v1/chat/completions"), `"file_id"`); got == 0 {
		t.Error("no image went by file once uploaded")
	}
}

// An upload that outlives its request holds the picture, not the body
// the picture was cut from.
func TestDeepSeekUploadLetsTheBodyGo(t *testing.T) {
	s, u := dsSetup(t)
	u.slowUpload = make(chan struct{})
	wait := dsWaitMax
	dsWaitMax = 50 * time.Millisecond
	t.Cleanup(func() { dsWaitMax = wait })
	p, err := provider.Find("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	var gone atomic.Bool
	func() {
		body := make([]byte, 32<<20)
		runtime.SetFinalizer(&body[0], func(*byte) { gone.Store(true) })
		at := body[1000:1000]
		at = base64.StdEncoding.AppendEncode(at, []byte("\x89PNG\r\n\x1a\nin a long request"))
		s.dsResolve(t.Context(), *p, provider.Chat, dsKeyHash(p.Key),
			[]dsImage{{key: "one", mime: "image/png", b64: unsafe.String(&at[0], len(at))}})
	}()
	if n := len(dsWaitingFlights()); n != 1 {
		t.Fatalf("%d uploads under way, want the one", n)
	}
	for range 100 {
		if runtime.GC(); gone.Load() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !gone.Load() {
		t.Error("the request's 32 MB body is kept while its picture is uploaded")
	}
	close(u.slowUpload)
	waitFor(t, "the upload to end", func() bool { return len(dsWaitingFlights()) == 0 })
	if n := len(u.uploaded()); n != 1 {
		t.Errorf("%d pictures uploaded, want 1", n)
	}
}

// The pictures under way are bounded by their size too, and one alone is
// uploaded however large.
func TestDeepSeekUploadsHeldAtOnce(t *testing.T) {
	s, u := dsSetup(t)
	u.slowUpload = make(chan struct{})
	wait, held := dsWaitMax, dsFilesHeld
	dsWaitMax, dsFilesHeld = 50*time.Millisecond, 10_000
	t.Cleanup(func() { dsWaitMax, dsFilesHeld = wait, held })
	p, err := provider.Find("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	pictures := func(name string, n, size int) (out []dsImage) {
		b64 := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n" + strings.Repeat("p", size)))
		for i := range n {
			out = append(out, dsImage{key: fmt.Sprint(name, i), mime: "image/png", b64: b64})
		}
		return out
	}
	resolve := func(images []dsImage) {
		s.dsResolve(t.Context(), *p, provider.Chat, dsKeyHash(p.Key), images)
	}
	resolve(pictures("small", 20, 1_490)) // 2,000 of base64 each
	if n := len(dsWaitingFlights()); n != 5 {
		t.Errorf("%d uploads of 2,000 bytes under way, want the 5 that 10,000 holds", n)
	}
	close(u.slowUpload)
	waitFor(t, "the uploads to end", func() bool { return len(dsWaitingFlights()) == 0 })
	was := len(u.uploaded())
	resolve(pictures("large", 1, 50_000))
	waitFor(t, "the large picture to be up", func() bool { return len(u.uploaded()) == was+1 })
	waitFor(t, "its upload to end", func() bool { return len(dsWaitingFlights()) == 0 })
	st := dsStore()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.held != 0 {
		t.Errorf("%d bytes counted as held with no upload under way", st.held)
	}
}
