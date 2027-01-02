package gateway

import (
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Dynamic routing reliability telemetry: per (provider, model) decayed
// health, 429 pressure, reasoning-loop rate and quick-abort rate.
// Latency (TTFT & TPS) reuses speed.go's speedOf so no metric is tracked twice.

const (
	dynTelemAlpha    = 0.25
	dynTelemHalfLife = 30 * time.Minute
	dynTelemPriorK   = 3.0
	dynTelemMax      = 4096

	dynPriorSuccess = 0.95
	dynPriorRate429 = 0.0
	dynPriorLoop    = 0.0
	dynPriorAbort   = 0.0
)

type dynTelemRec struct {
	success float64
	rate429 float64
	loop    float64
	abort   float64
	samples float64
	at      time.Time
}

var dynTelem = struct {
	sync.Mutex
	m map[string]dynTelemRec // "provider/model" → reliability stats
}{m: map[string]dynTelemRec{}}

// dynamicVersion increments on telemetry updates and allowance renewals so
// cached pool snapshots refresh lazily without background tickers.
var dynamicVersion atomic.Uint64

func init() { provider.OnRenewed(func(_, _ string) { bumpDynamicVersion() }) }

func bumpDynamicVersion() { dynamicVersion.Add(1) }

func dynTelemKey(providerID, model string) string { return providerID + "/" + model }

func dynDecay(rec dynTelemRec, now time.Time) dynTelemRec {
	if rec.at.IsZero() {
		return rec
	}
	since := now.Sub(rec.at)
	if since <= 0 {
		return rec
	}
	f := math.Exp2(-since.Seconds() / dynTelemHalfLife.Seconds())
	rec.success = dynPriorSuccess + (rec.success-dynPriorSuccess)*f
	rec.rate429 *= f
	rec.loop *= f
	rec.abort *= f
	rec.samples *= f
	return rec
}

// isClientFault reports whether a try's failure was caused by the request
// itself rather than provider/model health, so it must not penalize health.
func isClientFault(status int, fail string) bool {
	switch fail {
	case failShape, failPrompt, failOverflow, failRefused, failRoom, failFloor, failUpdate, failForeign, failHeld:
		return true
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusRequestEntityTooLarge {
		return fail == "" || fail == failOther
	}
	return false
}

// noteDynamicOutcome records one try's outcome in O(1) without scanning any
// response body. Called on try completion/failure in serve.
func noteDynamicOutcome(c *candidate, status int, fail string, millis int64, now time.Time) {
	if c == nil || c.p.ID == "" || c.model == "" {
		return
	}
	if isClientFault(status, fail) {
		return
	}
	key := dynTelemKey(c.p.ID, c.model)
	dynTelem.Lock()
	r, ok := dynTelem.m[key]
	if !ok {
		r = dynTelemRec{
			success: dynPriorSuccess,
			rate429: dynPriorRate429,
			loop:    dynPriorLoop,
			abort:   dynPriorAbort,
		}
	} else {
		r = dynDecay(r, now)
	}
	switch {
	case fail == failLoop:
		r.loop = (1-dynTelemAlpha)*r.loop + dynTelemAlpha*1.0
		r.samples++
	case fail == failCanceled:
		// Only treat a cancellation after >3s as a weak negative quality/stall signal.
		if millis > 3000 {
			r.abort = (1-dynTelemAlpha)*r.abort + dynTelemAlpha*1.0
			r.samples += 0.5
		}
	case fail == failRate || status == http.StatusTooManyRequests:
		r.rate429 = (1-dynTelemAlpha)*r.rate429 + dynTelemAlpha*1.0
		r.samples++
	case status >= 500 || fail == failSlow || fail == failOther || fail == failOffline || fail == failProxy:
		r.success = (1-dynTelemAlpha)*r.success + dynTelemAlpha*0.0
		r.samples++
	case status > 0 && status < 400 && fail == "":
		r.success = (1-dynTelemAlpha)*r.success + dynTelemAlpha*1.0
		r.rate429 = (1 - dynTelemAlpha) * r.rate429
		r.loop = (1 - dynTelemAlpha) * r.loop
		r.abort = (1 - dynTelemAlpha) * r.abort
		r.samples++
	default:
		dynTelem.Unlock()
		return
	}
	r.at = now
	if !ok && len(dynTelem.m) >= dynTelemMax {
		for k, v := range dynTelem.m {
			if now.Sub(v.at) > 2*dynTelemHalfLife {
				delete(dynTelem.m, k)
			}
		}
	}
	dynTelem.m[key] = r
	dynTelem.Unlock()
	bumpDynamicVersion()
}

// dynamicHealth returns the shrunk reliability score in [0, 1] and smoothed
// component rates for (providerID, model) at now.
func dynamicHealth(providerID, model string, now time.Time) (health, okRate, r429, loopRate, abortRate float64) {
	key := dynTelemKey(providerID, model)
	dynTelem.Lock()
	r, ok := dynTelem.m[key]
	dynTelem.Unlock()
	if !ok {
		return dynPriorSuccess, dynPriorSuccess, dynPriorRate429, dynPriorLoop, dynPriorAbort
	}
	r = dynDecay(r, now)
	shrink := func(obs, prior float64) float64 {
		return (r.samples*obs + dynTelemPriorK*prior) / (r.samples + dynTelemPriorK)
	}
	okRate = shrink(r.success, dynPriorSuccess)
	r429 = shrink(r.rate429, dynPriorRate429)
	loopRate = shrink(r.loop, dynPriorLoop)
	abortRate = shrink(r.abort, dynPriorAbort)
	health = okRate * (1 - 0.5*r429) * (1 - 0.7*loopRate) * (1 - 0.25*abortRate)
	if health < 0 {
		health = 0
	}
	if health > 1 {
		health = 1
	}
	return health, okRate, r429, loopRate, abortRate
}

// forgetDynamicTelemetry resets all in-memory reliability stats (for tests).
func forgetDynamicTelemetry() {
	dynTelem.Lock()
	dynTelem.m = map[string]dynTelemRec{}
	dynTelem.Unlock()
	bumpDynamicVersion()
}

// recordDynamicTries feeds every try of a completed route into dynamic
// reliability telemetry and updates the Dynamic session outcome when the
// request belonged to a Dynamic group.
func recordDynamicTries(tries []Try, order, left []Weighed, fallbackProvider, sessionKey, pickedUnit string, now time.Time) {
	if len(tries) == 0 {
		return
	}
	providerOf := func(id string) string {
		for _, ws := range [][]Weighed{order, left} {
			for i := range ws {
				if ws[i].ID == id && ws[i].Provider != "" {
					return ws[i].Provider
				}
			}
		}
		return fallbackProvider
	}
	for i := range tries {
		t := tries[i]
		pid := providerOf(t.ID)
		if pid == "" || t.Model == "" {
			continue
		}
		noteDynamicOutcome(&candidate{p: provider.Provider{ID: pid}, model: t.Model}, t.Status, t.Fail, t.Millis, now)
		if t.Fail == failLoop && sessionKey != "" {
			// The model's own doing whatever the user says next, and another
			// may have answered in its place.
			if s, ok := dynamicSessionOf(sessionKey); ok {
				judgeTurn(pid, t.Model, s.task, s.difficulty, 1, true, now)
			}
		}
	}
	if sessionKey != "" {
		last := tries[len(tries)-1]
		noteDynamicSessionOutcome(sessionKey, pickedUnit, providerOf(last.ID), last.Model, last.Fail, last.Status, last.Millis)
	}
}
