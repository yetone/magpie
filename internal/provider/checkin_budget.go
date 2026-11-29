package provider

import (
	"context"
	"errors"
	"time"
)

const checkinBudget = 10 * time.Minute

// withCheckinBudget gives one plugin account its own budget while retaining
// the caller's values, cancellation and any caller deadline
func withCheckinBudget(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, checkinBudget)
}

// checkinBudgetFailed is a plugin check-in's err, made under ctx, the
// account's own budget of round. One that ran that budget out while the
// round still waited is a plugin too slow, not one that got no answer: a
// DeadlineExceeded is a net.Error, so wbCheckinFailed took it for
// offline, asked again at 1, 2, 4 minutes, and each try started the
// plugin's day over (#7894). It waits wbCheckinRetry instead.
func checkinBudgetFailed(round, ctx context.Context, err error) WorkBuddyCheckin {
	r := wbCheckinFailed(err)
	if round.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		r.Offline = false
	}
	return r
}
