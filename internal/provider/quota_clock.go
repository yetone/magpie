package provider

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// One clock for the allowances read on a timer (Axel Burks on Discord):
// the background refresh (KeepQuotasRead, Settings › Usage › Advanced),
// the menu bar's number and the alerts each read on an interval of their
// own, and a read any of them, or anything else, made recently enough
// serves the others. Turning several on reads the vendors at the
// shortest of their intervals, not at each one.

type keptOnlyKey struct{}

// KeptOnly is ctx for a read that asks no vendor while there is a reading
// kept: the tray panel's Allowances opened with the background refresh
// on, and a timed read whose interval another read already covered.
// With nothing read yet since magpie started, the read goes out as ever.
func KeptOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, keptOnlyKey{}, true)
}

func keptOnly(ctx context.Context) bool {
	b, _ := ctx.Value(keptOnlyKey{}).(bool)
	return b
}

// servedKept is whether a cache with a reading serves it as it is to a
// read made with ctx: allowances read only when asked and ctx not one
// asked for (#1518), or ctx kept only.
func servedKept(ctx context.Context) bool { return heldRead(ctx) || keptOnly(ctx) }

type readEveryKey struct{}

// ReadEvery is ctx for a read on a timer of every: Quotas serves what is
// kept when the vendors were read less than every ago.
func ReadEvery(ctx context.Context, every time.Duration) context.Context {
	return context.WithValue(ctx, readEveryKey{}, every)
}

// quotasReadAt is when Quotas last went to the vendors' caches for real
// (UnixNano; 0 for never): what it answered then was at most the caches'
// minute old, and a stale one was being read again.
var quotasReadAt atomic.Int64

// timedRead is ctx as Quotas reads with it: kept only when its timer's
// interval (ReadEvery) is covered by the last read, and that read's time
// set when this one goes out. One atomic load and store a call.
func timedRead(ctx context.Context, now time.Time) context.Context {
	if keptOnly(ctx) || heldRead(ctx) {
		return ctx
	}
	if every, _ := ctx.Value(readEveryKey{}).(time.Duration); every > 0 {
		if at := quotasReadAt.Load(); at != 0 && now.Sub(time.Unix(0, at)) < every {
			return KeptOnly(ctx)
		}
	}
	quotasReadAt.Store(now.UnixNano())
	return ctx
}

// QuotaEvery is how often the background refresh reads the allowances, 0
// while it is off, or while allowances are read only when asked: then
// nothing it read would go out.
func QuotaEvery() time.Duration {
	s := settings.Shared()
	if s.QuotaReads == "asked" {
		return 0
	}
	return time.Duration(s.QuotaEvery) * quotaEveryUnit
}

// quotaEveryFirst is how long KeepQuotasRead waits before its first read,
// and quotaEveryUnit what the setting counts in (tests shorten both).
var quotaEveryFirst, quotaEveryUnit = time.Minute, time.Minute

// KeepQuotasRead reads the allowances every QuotaEvery until ctx ends,
// sharing the clock with the menu bar and the alerts (ReadEvery), and
// tells the menu bar when a read is done (toldUsage). wake, when it gets
// a value, has it take the interval again from now (the setting changed).
func KeepQuotasRead(ctx context.Context, wake <-chan struct{}) {
	t := time.NewTimer(quotaEveryFirst) // not in magpie's first minute
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-t.C:
			if every := QuotaEvery(); every > 0 {
				cx, cancel := context.WithTimeout(ctx, time.Minute)
				Quotas(ReadEvery(cx, every))
				cancel()
				toldUsage()
			}
		}
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		// off, it waits for wake alone
		every := QuotaEvery()
		if every == 0 {
			every = 24 * time.Hour
		}
		t.Reset(every)
	}
}
