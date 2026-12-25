package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// heldPutter keeps what it is given once hold is closed, and fails the
// names fail says to.
type heldPutter struct {
	hold  chan struct{}
	begun chan string
	fail  func(name string) bool
	mu    sync.Mutex
	kept  map[string]int
}

func (p *heldPutter) Put(_ context.Context, name string, data []byte) error {
	select {
	case p.begun <- name:
	default:
	}
	<-p.hold
	if p.fail != nil && p.fail(name) {
		return errors.New("the bucket is full")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.kept[name] = len(data)
	return nil
}

func holdArchive(t *testing.T) (p *heldPutter, release func()) {
	t.Helper()
	p = &heldPutter{hold: make(chan struct{}), begun: make(chan string, 1), kept: map[string]int{}}
	was := ArchiveBucket
	ArchiveBucket = func() (Putter, bool) { return p, true }
	release = sync.OnceFunc(func() { close(p.hold) })
	t.Cleanup(func() {
		release()
		archivePending.Wait()
		ArchiveBucket = was
	})
	return p, release
}

// A burst of calls over at once — an agent's refusals tried again, its
// canceled requests — is kept whole: calls are saved one after another, and
// past 16 waiting the rest were dropped with only a line in the log, so
// their rows named an archive that wasn't there (cxzlw on Discord). None of
// the bodies waiting holds a file open.
func TestArchiveKeepsABurst(t *testing.T) {
	fresh(t)
	// its own temporary folder: the user's holds what other runs left there
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	refusal := `{"type":"error","error":{"type":"invalid_request_error","message":"` + strings.Repeat("no ", 20) + `"}}`
	serveOn(t, "fake", "k", []string{"m1"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, refusal)
	}))
	p, release := holdArchive(t)
	settings.Save(settings.Settings{RequestArchive: true})
	s := New()
	const calls = 30
	names := map[string]bool{}
	for i := range calls {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(fmt.Sprintf(`{"model":"fake/m1","messages":[{"role":"user","content":"call %d %s"}]}`, i, strings.Repeat("word ", 8<<10))))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 400 {
			t.Fatalf("call %d: %d %.200s", i, rec.Code, rec.Body)
		}
		c := s.Recent()[0]
		if c.Archive == "" {
			t.Fatalf("call %d has no archive", i)
		}
		names[c.Archive] = true
	}
	if len(names) != calls {
		t.Fatalf("%d names for %d calls", len(names), calls)
	}
	<-p.begun
	archiveQ.Lock()
	for _, j := range archiveJobs {
		if j.req.f != nil || j.res.f != nil {
			t.Errorf("%s holds a file open while it waits", j.w.name)
		}
	}
	archiveQ.Unlock()
	for n := range names {
		if waiting, dropped, failed := ArchiveMissing(n); !waiting {
			t.Errorf("%s: dropped %v, failed %v, want waiting", n, dropped, failed)
		}
	}
	release()
	archivePending.Wait()
	lost := 0
	for n := range names {
		if p.kept["archive/"+n+".json"] < 2*(8<<10) {
			lost++
		}
	}
	if lost > 0 {
		t.Fatalf("%d of %d calls aren't in the archive", lost, calls)
	}
	if left := archiveTemps(); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
}

// archiveTemps are the bodies' files in the temporary folder.
func archiveTemps() []string {
	left, _ := filepath.Glob(filepath.Join(os.TempDir(), "magpie-archive-*"))
	return left
}

// Past what the queue holds, a call is dropped, and that, or an upload that
// failed, is what ArchiveMissing says of it.
func TestArchiveSaysWhyACallIsMissing(t *testing.T) {
	p, release := holdArchive(t)
	p.fail = func(name string) bool { return strings.HasSuffix(name, "/failed.json") }
	job := func(name string, size int) archiveJob {
		req, res := &spool{limit: -1}, &spool{limit: -1}
		req.add([]byte(strings.Repeat("x", size)))
		return archiveJob{w: &wire{name: "2026-10-02/" + name, res: &captureResponseWriter{}, to: p}, req: req, res: res}
	}
	queueArchive(job("saving", 10))
	<-p.begun
	queueArchive(job("failed", 10))
	big := job("big", 10)
	big.res.kept = archiveQueueBytes // as a body that large would be
	queueArchive(big)
	for i := range archiveQueue - 1 {
		queueArchive(job(fmt.Sprint("n", i), 10))
	}
	over := job("over", 40<<10)
	queueArchive(over)
	if over.req.parked != "" || over.req.f != nil || over.req.buf != nil {
		t.Error("the dropped call's body is still held")
	}
	why := func(name string) string {
		waiting, dropped, failed := ArchiveMissing("2026-10-02/" + name)
		return fmt.Sprint(waiting, dropped, failed)
	}
	for name, want := range map[string]string{
		"saving": "true false false", "failed": "true false false", "n3": "true false false",
		"big": "false true false", "over": "false true false", "never": "false false false",
	} {
		if got := why(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	release()
	archivePending.Wait()
	for name, want := range map[string]string{
		"saving": "false false false", "failed": "false false true", "n3": "false false false", "over": "false true false",
	} {
		if got := why(name); got != want {
			t.Errorf("once saved, %s: %s, want %s", name, got, want)
		}
	}
	if archiveQ.Lock(); archiveBytes != 0 || len(archiveJobs) != 0 {
		t.Errorf("%d bytes, %d calls still counted", archiveBytes, len(archiveJobs))
	}
	archiveQ.Unlock()
	// and the next call starts the queue again
	queueArchive(job("after", 10))
	archivePending.Wait()
	if p.kept["archive/2026-10-02/after.json"] == 0 {
		t.Error("a call after the queue ran empty isn't kept")
	}
}

// A call that fails, or that the agent gives up on, before or while it is
// answered, is archived as any other, under the name its row carries.
func TestArchiveKeepsFailedAndCanceledCalls(t *testing.T) {
	head := sse(`event: message_start
data: {"type":"message_start","message":{"id":"gen-1","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`,
		`event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello there"}}`)
	for _, how := range []struct {
		name   string
		status int
		gone   bool
		has    string // of the reply, kept
	}{
		{"refused", 400, false, "Invalid Anthropic Messages API request"},
		{"cut off", 200, false, "hello there"},
		{"gone before the head", 499, true, ""},
		{"gone before a byte", 499, true, ""},
		{"gone mid-reply", 499, true, "hello there"},
	} {
		t.Run(how.name, func(t *testing.T) {
			fresh(t)
			was := ArchiveBucket
			ArchiveBucket = func() (Putter, bool) { return nil, false }
			t.Cleanup(func() { ArchiveBucket = was })
			reached := make(chan struct{}, 1)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				wait := func() {
					select {
					case reached <- struct{}{}:
					default:
					}
					<-r.Context().Done()
				}
				switch how.name {
				case "refused":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(400)
					io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid Anthropic Messages API request"}}`)
					return
				case "gone before the head":
					wait()
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(200)
				if how.name != "gone before a byte" {
					io.WriteString(w, head)
				}
				w.(http.Flusher).Flush()
				if how.gone {
					wait()
				}
			}))
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "one", Name: "One", Key: "k", Models: []string{"m1"}, Anthropic: up.URL}); err != nil {
				t.Fatal(err)
			}
			settings.Save(settings.Settings{RequestArchiveLocal: true})
			s := New()
			gw := httptest.NewServer(s.Handler())
			t.Cleanup(gw.Close)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"one/m1","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"review this code"}]}`))
			req.Header.Set("Content-Type", "application/json")
			if how.gone && how.name != "gone mid-reply" {
				go func() { <-reached; cancel() }()
			}
			if res, err := http.DefaultClient.Do(req); err == nil {
				if how.name == "gone mid-reply" {
					// it has read what came before it goes
					for got, b := "", make([]byte, 512); !strings.Contains(got, "hello there"); {
						n, err := res.Body.Read(b)
						if got += string(b[:n]); err != nil {
							t.Fatalf("%v after %q", err, got)
						}
					}
					cancel()
				}
				io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
			waitFor(t, "the call recorded", func() bool { return len(s.Recent()) > 0 })
			archivePending.Wait()
			c := s.Recent()[0]
			data, err := os.ReadFile(filepath.Join(settings.Dir(), "request-archive", filepath.FromSlash(c.Archive)+".json"))
			if err != nil || c.Status != how.status {
				t.Fatalf("status %d, want %d; archive %q: %v", c.Status, how.status, c.Archive, err)
			}
			if !strings.Contains(string(data), "review this code") || !strings.Contains(string(data), how.has) {
				t.Errorf("kept without its request or reply:\n%.1500s", data)
			}
		})
	}
}
