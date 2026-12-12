package gateway

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// A streamed reply changes its route with every chunk (liveBytes), so by
// the time the Routing page had drawn an answer and asked again there was
// always a change, and the trace answered at once: 35 to 50 answers a
// second for one tab while replies streamed, each priced and gzipped
// anew. A page that waits is answered at most once a traceGather, and
// after a quiet while it hears of a change as soon as it did before. Read
// in a synctest bubble, so the times are the trace's own, not the
// machine's load.
func TestTraceAnswersAStreamingPageAFewTimesASecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Server
		r := s.trace.begin(Route{Agent: "codex", Model: "m", Tries: []Try{{ID: "relay", Model: "m", Start: time.Now()}}})
		at := s.Trace(t.Context(), 0, 0).Seq

		const chunk, streamed = 5 * time.Millisecond, 3 * time.Second
		done := make(chan struct{})
		go func() {
			defer close(done)
			for i := 1; i <= int(streamed/chunk); i++ {
				time.Sleep(chunk)
				s.trace.liveBytes(r, int64(16*i), time.Now().UnixMilli(), i, 0)
			}
		}()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var answers []time.Time
		for streaming := true; streaming; {
			st := s.Trace(ctx, at, 25*time.Second)
			if len(st.Routes) > 0 {
				answers = append(answers, time.Now())
			}
			at = st.Seq
			select {
			case <-done:
				streaming = false
			default:
				// what the page's handler and the browser take before it
				// asks again: pricing, gzip, the parse and the draw
				time.Sleep(10 * time.Millisecond)
			}
		}
		if most := int(streamed/traceGather) + 1; len(answers) > most || len(answers) < most/2 {
			t.Fatalf("a %v stream was told the page in %d answers, want %d to %d", streamed, len(answers), most/2, most)
		}
		for i := 1; i < len(answers); i++ {
			if gap := answers[i].Sub(answers[i-1]); gap < traceGather {
				t.Fatalf("answers %d and %d came %v apart, want at least %v", i-1, i, gap, traceGather)
			}
		}

		// a quiet while, then one change: heard a gather after it, as
		// before, not later
		heard := make(chan time.Time)
		go func() {
			s.Trace(ctx, at, 25*time.Second)
			heard <- time.Now()
		}()
		time.Sleep(2 * time.Second)
		changed := time.Now()
		s.trace.liveBytes(r, 1<<20, changed.UnixMilli(), 1<<16, 0)
		if late := (<-heard).Sub(changed); late > traceGather {
			t.Fatalf("a change after a quiet while was heard %v after it, want within %v", late, traceGather)
		}

		// a read that doesn't wait (another page's look up of a route)
		// is never held
		at = s.Trace(ctx, 0, 0).Seq
		s.trace.liveBytes(r, 2<<20, time.Now().UnixMilli(), 2<<16, 0)
		asked := time.Now()
		if st := s.Trace(ctx, at, 0); len(st.Routes) != 1 || time.Since(asked) != 0 {
			t.Fatalf("a read without wait took %v and had %d routes", time.Since(asked), len(st.Routes))
		}
		cancel()
	})
}
