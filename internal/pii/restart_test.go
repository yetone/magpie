package pii

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// A restart keeps what the requests before it sent without the model's
// reading, and the model's speed: MoChou on Discord (12-19, AstrLink
// Guard on a 4-core CPU) saw every request that waited 1.8s or more come
// in the 8 minutes after a restart, and none after.

// restarted is a reader with r's files, as magpie is after a restart:
// nothing in memory, what r wrote on disk.
func restarted(t *testing.T, r *fakeReader) *fakeReader {
	t.Helper()
	r.disk.saves.Wait()
	r2 := newReader(t, r.chunk)
	r2.path = r.path
	return r2
}

// A conversation's history sent unread before a restart is its next
// request's backlog after it, as it was before it: that request goes
// once what it adds is read. Before, the history was taken for text the
// request adds, and waited for wherever the model would read it in time,
// though it goes as it went (redact's sentSpans).
func TestRestartKeepsWhatWasSentUnread(t *testing.T) {
	r := newReader(t, guardChunk)
	hist := history(30, 3000)
	sent(t, r, hist)

	r2 := restarted(t, r)
	if _, err := r2.find(context.Background(), []string{filler("warm again", 3000)}); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	r2.during = func(n int) {
		r2.mu.Lock()
		c := r2.asked[n-1]
		r2.mu.Unlock()
		if strings.Contains(c, "turn ") {
			<-gate
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	texts := append(copyOf(hist), "Alice wrote a new line")
	res := await(t, readAsync(r2, ctx, texts), gate, "the history sent unread before the restart")
	close(gate)
	if !errors.Is(res.err, afterSent) {
		t.Fatalf("the answer: %v", res.err)
	}
	if len(res.got) != len(texts) || len(res.got[len(texts)-1]) == 0 {
		t.Fatal("what the request adds wasn't read before it went")
	}
	r2.readers.Wait()
}

// The first request after a restart judges its time by the speed the
// model read at before it: one the model can't finish goes at once.
// Before, with no speed known, it waited for every text it added, in
// the queue and in the model's read, to its bound.
func TestRestartKeepsTheModelsSpeed(t *testing.T) {
	r := newReader(t, guardChunk)
	// 3 KB in a second
	r.during = func(int) { time.Sleep(time.Second) }
	if _, err := r.find(context.Background(), []string{filler("warm", 3000)}); err != nil {
		t.Fatal(err)
	}

	r2 := restarted(t, r)
	gate := make(chan struct{})
	r2.during = func(int) { <-gate }
	// 200 KB: over a minute at that speed, past the request's 30s
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := await(t, readAsync(r2, ctx, []string{"Alice wrote a line", varied("big", 200<<10)}), gate, "a text it had no time for")
	close(gate)
	if !errors.Is(res.err, errWontFit) {
		t.Fatalf("the answer: %v", res.err)
	}
	r2.readers.Wait()
}

// A sent file cut short, or another's, is read as nothing known.
func TestSentFileCutShortIsEmpty(t *testing.T) {
	r := newReader(t, guardChunk)
	sent(t, r, history(3, 3000))
	if _, err := r.find(context.Background(), []string{filler("warm", 3000)}); err != nil {
		t.Fatal(err)
	}
	r.disk.saves.Wait()
	b, err := os.ReadFile(r.sentPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, cut := range [][]byte{b[:len(b)-1], b[:len(sentMagic)+4], append([]byte("pfound02"), b[len(sentMagic):]...)} {
		if err := os.WriteFile(r.sentPath(), cut, 0o644); err != nil {
			t.Fatal(err)
		}
		r2 := newReader(t, guardChunk)
		r2.path = r.path
		r2.loadSent()
		if v := math.Float64frombits(r2.speed.Load()); v != 0 || len(r2.sent.cur) != 0 {
			t.Fatalf("a file of %d bytes read as speed %v and %d hashes", len(cut), v, len(r2.sent.cur))
		}
	}
}
