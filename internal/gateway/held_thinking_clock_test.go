package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// geminiThought is a Gemini stream's chunk with nothing but reasoning,
// which a group holds for a refusal after it (holdThinking).
const geminiThought = `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hm","thought":true}]}}]}` + "\n\n"

// heldGemini is a held Gemini stream, watched every 5ms, with what is
// written to it: its 200 and the chunks given.
func heldGemini(t *testing.T, chunks ...string) (*holdWriter, *httptest.ResponseRecorder) {
	t.Helper()
	w := watchEvery
	watchEvery = 5 * time.Millisecond
	t.Cleanup(func() { watchEvery = w })
	rec := httptest.NewRecorder()
	h := newHoldWriter(rec, true)
	h.streams = true
	h.Header().Set("Content-Type", "text/event-stream")
	h.WriteHeader(http.StatusOK)
	for _, c := range chunks {
		h.Write([]byte(c))
	}
	return h, rec
}

// watched runs watch, the hold begun ago, until the stream is let
// through or 5s pass (a thousand ticks), and says whether it was.
func watched(h *holdWriter, ago time.Duration) bool {
	h.mu.Lock()
	h.since = time.Now().Add(-ago)
	h.mu.Unlock()
	end := h.watch()
	defer end()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		h.mu.Lock()
		let := h.passing
		h.mu.Unlock()
		if let {
			return true
		}
	}
	return false
}

// ticked runs one of watch's ticks' clock reads, the hold begun ago, and
// says whether the stream was let through.
func ticked(h *holdWriter, ago time.Duration) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.since = time.Now().Add(-ago)
	h.onClock()
	return h.passing
}

// A Gemini stream held for its reasoning (holdThinking) is let through
// once the hold runs out, though the vendor writes nothing after its
// thought: the limit was read only on the next write, and a model that
// thought and then went quiet was held until the agent hung up, as a
// Gemini stream gets no keepalive comment meanwhile (#8358: MiniMax Code
// on a group of gemini-4-carbon, 499 after 4m59s with nothing sent).
// From hahhforest's held-thinking-on-the-clock.
func TestHeldThinkingLetGoOnTheClock(t *testing.T) {
	h, rec := heldGemini(t, geminiThought)
	h.mu.Lock()
	if h.passing || !h.thinking {
		h.mu.Unlock()
		t.Fatalf("a fresh thought: passing %v thinking %v", h.passing, h.thinking)
	}
	h.mu.Unlock()
	if !watched(h, holdThinking+time.Second) || !strings.Contains(rec.Body.String(), `"hm"`) || rec.Code != http.StatusOK {
		t.Fatalf("held past holdThinking with the vendor quiet: %d %q", rec.Code, rec.Body.String())
	}

	// within the hold it stays held: a refusal after it still goes to
	// the next member
	h, rec = heldGemini(t, geminiThought)
	if ticked(h, holdThinking-time.Minute) || rec.Body.Len() > 0 {
		t.Fatalf("let go inside holdThinking: %q", rec.Body.String())
	}
}

// The clock lets through only what is held already, as the vendor's next
// write would have: a stream with nothing held yet waits for its first
// event, whose error would still go to the next candidate, and one that
// ended or failed is left for the gateway to settle.
func TestHeldOnTheClockOnlyWhatIsHeld(t *testing.T) {
	for _, c := range []struct {
		name   string
		chunks []string
		set    func(*holdWriter)
	}{
		{"nothing held", nil, nil},
		{"ended", []string{geminiThought}, func(h *holdWriter) { h.ended = true }},
		{"stuck", []string{geminiThought}, func(h *holdWriter) { h.stuck = "quiet" }},
		{"handed over", []string{geminiThought}, func(h *holdWriter) { h.handedOver = true }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, rec := heldGemini(t, c.chunks...)
			if c.set != nil {
				h.mu.Lock()
				c.set(h)
				h.mu.Unlock()
			}
			if ticked(h, holdThinking+time.Second) || rec.Body.Len() > 0 {
				t.Fatalf("let through on the clock: %q", rec.Body.String())
			}
		})
	}
}
