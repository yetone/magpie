package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

type discardResponseWriter struct {
	h    http.Header
	code int
}

func (w *discardResponseWriter) Header() http.Header {
	if w.h == nil {
		w.h = make(http.Header)
	}
	return w.h
}

func (w *discardResponseWriter) WriteHeader(code int) { w.code = code }
func (w *discardResponseWriter) Write(p []byte) (int, error) {
	return io.Discard.Write(p)
}
func (w *discardResponseWriter) Flush() {}

func feedRelayEvents(n int, chunk string) <-chan Event {
	ch := make(chan Event, n+4)
	ch <- Event{Kind: KStart, Model: "claude-sonnet-4-6"}
	ch <- Event{Kind: KThink, Text: "private thought"}
	for range n {
		ch <- Event{Kind: KText, Text: chunk}
	}
	ch <- Event{Kind: KText, Text: "done"}
	ch <- Event{Kind: KStop, Stop: "stop"}
	close(ch)
	return ch
}

// #10850: relayFailing gathers KText deltas for ended() linearly instead of
// copying the whole answer on every delta, while keeping the exact text
// (excluding reasoning), stop reason, and interruption behavior.
func TestRelayTextLinear(t *testing.T) {
	const chunk = "0123456789abcdef0123456789abcdef" // 32 bytes
	const n = 1024
	want := strings.Repeat(chunk, n) + "done"

	for _, stream := range []bool{false, true} {
		name := "whole"
		if stream {
			name = "streamed"
		}
		t.Run(name, func(t *testing.T) {
			req := &Request{Model: "claude-sonnet-4-6", Stream: stream}
			httpReq := httptest.NewRequest("POST", "/v1/messages", nil)
			w := &discardResponseWriter{}
			var gotSaid, gotStop string
			var gotOK bool
			var u Usage
			code, errMsg := relayFailing(w, httpReq, provider.Anthropic, "Claude", req, feedRelayEvents(n, chunk), &u,
				func(int, string) {}, nil, func(said, stop string, ok bool) {
					gotSaid, gotStop, gotOK = said, stop, ok
				})
			if code != 200 || errMsg != "" || !gotOK || gotStop != "stop" || gotSaid != want {
				t.Fatalf("code=%d err=%q ok=%v stop=%q len(said)=%d want=%d", code, errMsg, gotOK, gotStop, len(gotSaid), len(want))
			}

			// Single text block stays exact as well.
			single := make(chan Event, 3)
			single <- Event{Kind: KStart, Model: "claude-sonnet-4-6"}
			single <- Event{Kind: KText, Text: "only one"}
			single <- Event{Kind: KStop, Stop: "stop"}
			close(single)
			w2 := &discardResponseWriter{}
			gotSaid, gotStop, gotOK = "", "", false
			code, errMsg = relayFailing(w2, httpReq, provider.Anthropic, "Claude", req, single, &Usage{},
				func(int, string) {}, nil, func(said, stop string, ok bool) {
					gotSaid, gotStop, gotOK = said, stop, ok
				})
			if code != 200 || errMsg != "" || !gotOK || gotStop != "stop" || gotSaid != "only one" {
				t.Fatalf("single: code=%d err=%q ok=%v stop=%q said=%q", code, errMsg, gotOK, gotStop, gotSaid)
			}

			// Measure allocated bytes for 1024 deltas: quadratic copying allocates ~20 MB;
			// linear gathering stays well under 4 MB including encoder/collector overhead.
			if !raceOn {
				var m1, m2 runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&m1)
				w3 := &discardResponseWriter{}
				relayFailing(w3, httpReq, provider.Anthropic, "Claude", req, feedRelayEvents(n, chunk), &Usage{},
					func(int, string) {}, nil, func(said, stop string, ok bool) {
						if len(said) != len(want) {
							t.Fatalf("len(said)=%d want %d", len(said), len(want))
						}
					})
				runtime.ReadMemStats(&m2)
				alloc := m2.TotalAlloc - m1.TotalAlloc
				if alloc > 4<<20 {
					t.Errorf("%s allocated %d bytes for %d deltas (want < 4 MiB; quadratic copy regression)", name, alloc, n)
				}
			}
		})
	}
}

func BenchmarkRelayText(b *testing.B) {
	const chunk = "0123456789abcdef0123456789abcdef" // 32 bytes
	const n = 1024
	httpReq := httptest.NewRequest("POST", "/v1/messages", nil)
	for _, stream := range []bool{false, true} {
		name := "whole"
		if stream {
			name = "streamed"
		}
		b.Run(name, func(b *testing.B) {
			req := &Request{Model: "claude-sonnet-4-6", Stream: stream}
			b.ReportAllocs()
			for b.Loop() {
				w := &discardResponseWriter{}
				relayFailing(w, httpReq, provider.Anthropic, "Claude", req, feedRelayEvents(n, chunk), &Usage{},
					func(int, string) {}, nil, func(said, stop string, ok bool) {
						if len(said) != n*len(chunk)+4 || stop != "stop" || !ok {
							b.Fatalf("unexpected callback: len=%d stop=%q ok=%v", len(said), stop, ok)
						}
					})
			}
		})
	}
}
