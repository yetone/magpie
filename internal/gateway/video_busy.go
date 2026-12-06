package gateway

import (
	"context"
	"math"
	"net/http"
	"sync"
	"time"
)

// A vendor that answers a video's status check with 429 (WorkBuddy's edge
// does, "Too many requests.") hasn't failed the video: it is still being
// made, and is asked after again once the vendor's wait is over. Until
// then the gateway doesn't ask again, however often its caller does.

// videoBusyFirst is the least wait after a busy answer: WorkBuddy's own
// CLI asks after a video every 5 s.
var videoBusyFirst = 5 * time.Second

const (
	// videoBusyMost is the most a growing wait grows to, when the vendor
	// names none of its own.
	videoBusyMost = time.Minute
	// videoHoldKept is how long a hold no one asked about is kept.
	videoHoldKept = 30 * time.Minute
)

// videoBusy is whether a status check's answer means "ask later": 429, or
// 503 and any other answer with a Retry-After.
func videoBusy(code int, wait time.Duration) bool {
	return code == http.StatusTooManyRequests || code == http.StatusServiceUnavailable || (code >= 400 && wait > 0)
}

type waitSinkKey struct{}

// withWaitSink has sendWith note the Retry-After of a vendor's refusal in
// *d, which the error it is wrapped in loses.
func withWaitSink(ctx context.Context, d *time.Duration) context.Context {
	return context.WithValue(ctx, waitSinkKey{}, d)
}

// heardWait puts the wait a refusal's headers ask for in ctx's sink.
func heardWait(ctx context.Context, h http.Header) {
	if d, ok := ctx.Value(waitSinkKey{}).(*time.Duration); ok {
		*d = retryAfter(h, time.Now())
	}
}

type videoHold struct {
	until time.Time
	times int // busy answers in a row
	asked time.Time
}

// videoHolds are the videos whose vendor asked to wait, by the video's id.
type videoHolds struct {
	mu sync.Mutex
	m  map[string]*videoHold
}

// held is how long the video's vendor is still not to be asked.
func (h *videoHolds) held(id string, now time.Time) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	v := h.m[id]
	if v == nil || !now.Before(v.until) {
		return 0
	}
	v.asked = now
	return v.until.Sub(now)
}

// busy notes a busy answer and says how long to wait: what the vendor said,
// but at least 5 s, doubled with each busy answer in a row up to a minute.
func (h *videoHolds) busy(id string, said time.Duration, now time.Time) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[string]*videoHold{}
	}
	for k, v := range h.m {
		if now.Sub(v.asked) > videoHoldKept {
			delete(h.m, k)
		}
	}
	v := h.m[id]
	if v == nil {
		v = &videoHold{}
		h.m[id] = v
	}
	v.times++
	grown := videoBusyFirst << min(v.times-1, 4)
	wait := max(said, min(grown, videoBusyMost))
	v.until, v.asked = now.Add(wait), now
	return wait
}

// answered forgets a video's hold once its vendor answers.
func (h *videoHolds) answered(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.m, id)
}

// waitSeconds is a wait in whole seconds, as Retry-After says it.
func waitSeconds(d time.Duration) int {
	return int(math.Ceil(d.Seconds()))
}
