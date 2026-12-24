package gateway

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// A Kubernetes rolling update runs the new pod beside the old one on one
// volume, each gateway on a port of its own. The new one answers requests
// at once, but the work only the serving magpie does (renewing sign-ins,
// check-ins, WhileServing) waits until the old one's gateway ends: two
// never do it at once. Without the serving lock both did.
func TestServingWorkWaitsForTheOtherMagpie(t *testing.T) {
	fresh(t)
	oldRetry := servingRetry
	servingRetry = 10 * time.Millisecond
	t.Cleanup(func() { servingRetry = oldRetry })
	var working atomic.Int32
	var most atomic.Int32
	var began atomic.Int32
	oldWork := WhileServing
	WhileServing = append([]func(context.Context){func(ctx context.Context) {
		began.Add(1)
		n := working.Add(1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		<-ctx.Done()
		// a renewal under way as its gateway ends: the other one asks for
		// the lock many times before it is over (#11292)
		time.Sleep(20 * servingRetry)
		working.Add(-1)
	}}, oldWork...)
	t.Cleanup(func() { WhileServing = oldWork })

	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	old := New()
	stopOld, oldDone := listening(t, old)
	defer stopOld()
	waitFor(t, "the first gateway's work to begin", func() bool { return began.Load() == 1 })

	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	next := New()
	stopNext, nextDone := listening(t, next)
	defer stopNext()
	next.lnMu.Lock()
	addr := next.ln.Addr().String()
	next.lnMu.Unlock()
	// the new one answers while the old one serves
	resp, err := http.Get("http://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("the second gateway answered %d while the first served", resp.StatusCode)
	}
	// many retries' worth: its work hasn't begun
	time.Sleep(30 * servingRetry)
	if n := began.Load(); n != 1 {
		t.Fatalf("the serving work began %d times with the first gateway still serving", n)
	}

	stopOld()
	if err := <-oldDone; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second gateway's work to begin once the first ended", func() bool { return began.Load() == 2 })
	if m := most.Load(); m != 1 {
		t.Fatalf("the serving work ran in %d gateways at once", m)
	}
	stopNext()
	if err := <-nextDone; err != nil {
		t.Fatal(err)
	}
}

// A gateway that ends while it waits for the lock never does the work,
// and lets go of nothing it doesn't hold.
func TestServingWaitEndsWithItsGateway(t *testing.T) {
	fresh(t)
	oldRetry := servingRetry
	servingRetry = 10 * time.Millisecond
	t.Cleanup(func() { servingRetry = oldRetry })
	unlock, held := filelock.Lock(servingLockPath(), 0)
	if !held {
		t.Skip("no file locks here")
	}
	var began atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	release := holdServing(ctx, servingLockPath(), func() { began.Add(1) })
	time.Sleep(10 * servingRetry)
	cancel()
	release()
	unlock()
	time.Sleep(10 * servingRetry)
	if n := began.Load(); n != 0 {
		t.Fatalf("the work began %d times in a gateway that ended waiting", n)
	}
	// and the lock is free for the next
	again := holdServing(context.Background(), servingLockPath(), func() { began.Add(1) })
	defer again()
	if n := began.Load(); n != 1 {
		t.Fatalf("a free lock: the work began %d times, want at once", n)
	}
}

// heldWork is serving work whose loop, once its ctx has ended, ends only
// when the test lets it (letEnd): a renewal or a check-in under way.
type heldWork struct {
	began, ended atomic.Int32
	letEnd       func()
}

// holdServingWork has the gateways this test runs do that work, ask for
// the serving lock often, and wait endFor for a loop to end.
func holdServingWork(t *testing.T, endFor time.Duration) *heldWork {
	t.Helper()
	oldRetry, oldEnd, oldWork := servingRetry, loopsEndFor, WhileServing
	servingRetry, loopsEndFor = 10*time.Millisecond, endFor
	hold := make(chan struct{})
	w := &heldWork{letEnd: sync.OnceFunc(func() { close(hold) })}
	WhileServing = append([]func(context.Context){func(ctx context.Context) {
		w.began.Add(1)
		<-ctx.Done()
		<-hold
		w.ended.Add(1)
	}}, oldWork...)
	t.Cleanup(func() {
		w.letEnd()
		waitFor(t, "every loop to end", func() bool { return w.ended.Load() == w.began.Load() })
		servingRetry, loopsEndFor, WhileServing = oldRetry, oldEnd, oldWork
	})
	return w
}

// servingLockFree is whether another magpie could take the serving lock.
func servingLockFree() bool {
	unlock, held := filelock.Lock(servingLockPath(), 0)
	if held {
		unlock()
	}
	return held
}

// ends waits for a gateway told to end, or failed, to have.
func ends(t *testing.T, which string, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatalf("%s never ended", which)
		return nil
	}
}

// The lock is held while a loop of the serving work is still ending, and
// the gateway's end waits for that beside its drain, not in it: the drain
// is over (sessionsSaved, closed as it ends) with the loop still held.
func TestServingLockHeldForALoopStillEnding(t *testing.T) {
	fresh(t)
	w := holdServingWork(t, time.Minute)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	s := New()
	stop, done := listening(t, s)
	defer stop()
	waitFor(t, "the work to begin", func() bool { return w.began.Load() == 1 })

	stop()
	select {
	case <-s.sessionsSaved:
	case <-time.After(20 * time.Second):
		t.Fatal("the drain waited for the serving work's loop")
	}
	if servingLockFree() {
		t.Fatal("the lock was let go with a loop of the work still ending")
	}
	select {
	case err := <-done:
		t.Fatalf("the gateway ended (%v) with a loop it started still running", err)
	default:
	}
	w.letEnd()
	if err := ends(t, "the gateway", done); err != nil {
		t.Fatal(err)
	}
	if !servingLockFree() {
		t.Fatal("the gateway ended and holds the lock still")
	}
}

// A loop that doesn't end with its gateway keeps the next magpie from its
// work for loopsEndFor, not for ever.
func TestServingLockLetGoOfALoopThatNeverEnds(t *testing.T) {
	fresh(t)
	w := holdServingWork(t, time.Second)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	stopOld, oldDone := listening(t, New())
	defer stopOld()
	waitFor(t, "the first gateway's work to begin", func() bool { return w.began.Load() == 1 })
	stopNext, nextDone := listening(t, New())
	defer stopNext()

	stopOld()
	waitFor(t, "the second gateway's work to begin beside a loop that never ends", func() bool { return w.began.Load() == 2 })
	if n := w.ended.Load(); n != 0 {
		t.Fatalf("%d loops ended, want none: they are held", n)
	}
	if err := ends(t, "the first gateway", oldDone); err != nil {
		t.Fatal(err)
	}
	w.letEnd()
	stopNext()
	if err := ends(t, "the second gateway", nextDone); err != nil {
		t.Fatal(err)
	}
}

// The next magpie takes the work as soon as the last one's has ended,
// while that one is still draining: a handover waits up to 15 minutes for
// a stream, and no sign-in may go unrenewed for that long.
func TestServingWorkPassesOnDuringTheDrain(t *testing.T) {
	fresh(t)
	w := holdServingWork(t, time.Minute)
	release := make(chan struct{})
	letStream := sync.OnceFunc(func() { close(release) })
	up := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(rw, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"first \"}}]}\n\n")
		rw.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		io.WriteString(rw, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"last\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()
	defer letStream()
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	old := New()
	stopOld, oldDone := listening(t, old)
	defer stopOld()
	waitFor(t, "the first gateway's work to begin", func() bool { return w.began.Load() == 1 })
	old.lnMu.Lock()
	addr := old.ln.Addr().String()
	old.lnMu.Unlock()
	resp, err := http.Post("http://"+addr+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"plan/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	stream := bufio.NewReader(resp.Body)
	for {
		line, err := stream.ReadString('\n')
		if err != nil {
			t.Fatalf("the stream ended before its first chunk: %v", err)
		}
		if strings.Contains(line, "first") {
			break
		}
	}
	stopNext, nextDone := listening(t, New())
	defer stopNext()

	old.HandOff()
	stopOld()
	w.letEnd()
	waitFor(t, "the second gateway's work to begin while the first drains", func() bool { return w.began.Load() == 2 })
	select {
	case err := <-oldDone:
		t.Fatalf("the first gateway ended (%v) with a stream in flight", err)
	default:
	}
	letStream()
	rest, err := io.ReadAll(stream)
	if err != nil || !strings.Contains(string(rest), "last") {
		t.Fatalf("the stream was cut: %q, %v", rest, err)
	}
	if err := ends(t, "the first gateway", oldDone); err != nil {
		t.Fatal(err)
	}
	stopNext()
	if err := ends(t, "the second gateway", nextDone); err != nil {
		t.Fatal(err)
	}
}

// A gateway that only waited for the lock began no work, and its end waits
// for none, nor does it let go of what the other one holds.
func TestServingWaiterEndsAtOnce(t *testing.T) {
	fresh(t)
	w := holdServingWork(t, time.Minute)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	stopOld, oldDone := listening(t, New())
	defer stopOld()
	waitFor(t, "the first gateway's work to begin", func() bool { return w.began.Load() == 1 })
	stopNext, nextDone := listening(t, New())
	defer stopNext()

	stopNext()
	if err := ends(t, "the gateway that waited", nextDone); err != nil {
		t.Fatal(err)
	}
	if n := w.began.Load(); n != 1 {
		t.Fatalf("the work began %d times, want in the first gateway alone", n)
	}
	if servingLockFree() {
		t.Fatal("the gateway that waited let go of the first one's lock")
	}
	w.letEnd()
	stopOld()
	if err := ends(t, "the first gateway", oldDone); err != nil {
		t.Fatal(err)
	}
}

// A server that fails while its ctx goes on (the terminal's gateway, which
// is tried again on the same ctx) ends its work before it lets the lock go
// too: the next try's would run beside it.
func TestServingWorkEndsWithAServerThatFails(t *testing.T) {
	fresh(t)
	w := holdServingWork(t, time.Minute)
	w.letEnd() // each loop ends with its ctx
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	s := New()
	stop, done := listening(t, s)
	defer stop()
	waitFor(t, "the work to begin", func() bool { return w.began.Load() == 1 })

	s.lnMu.Lock()
	s.ln.Close() // not Relisten's: Serve fails
	s.lnMu.Unlock()
	if err := ends(t, "the gateway", done); err == nil {
		t.Fatal("a closed listener ended the gateway without an error")
	}
	if n := w.ended.Load(); n != 1 {
		t.Fatalf("the server failed and %d of its 1 loop ended", n)
	}
	if !servingLockFree() {
		t.Fatal("the gateway that failed holds the lock still")
	}
}

// A server that fails has saved what waits to be written by the time it
// returns, as one whose ctx ended has. Its drain, and the saves in it,
// waited for the caller's ctx instead: `magpie serve` exited without them,
// so the next start masked the last turns afresh and missed their prompt
// cache, and in a test they landed in the folder it was removing (#11315:
// magpie/redact-sent, 1.5ms before).
func TestServerThatFailsSavesBeforeItReturns(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	s := New()
	stop, done := listening(t, s)
	defer stop()
	// a text of this run's own: one already remembered is no change to keep
	redact.MaskJSON(fmt.Appendf(nil, `{"messages":[{"role":"user","content":"run %d: DB_PASSWORD=Wm6failedCc29qy"}]}`, time.Now().UnixNano()), redact.Options{Secrets: true, Route: "r"})

	s.lnMu.Lock()
	s.ln.Close() // not Relisten's: Serve fails
	s.lnMu.Unlock()
	if err := ends(t, "the gateway", done); err == nil {
		t.Fatal("a closed listener ended the gateway without an error")
	}
	select {
	case <-s.sessionsSaved:
	default:
		t.Error("the gateway that failed returned before its drain was over")
	}
	if b, err := os.ReadFile(filepath.Join(settings.Dir(), "redact-sent")); err != nil || len(b) == 0 {
		t.Errorf("what was sent isn't kept once the gateway that failed has returned: %d bytes, %v", len(b), err)
	}
}
