package provider

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

func TestCheckinRoundKeepsBuiltinTwoMinuteDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
		runner := checkinRunnerFunc{
			clockFunc: func() time.Time { return now },
			checkinFunc: func(ctx context.Context, _ bool) []WorkBuddyCheckin {
				time.Sleep(3 * time.Minute)
				if err := ctx.Err(); err != nil {
					return []WorkBuddyCheckin{{Outcome: CheckinFailed, Msg: err.Error()}}
				}
				return []WorkBuddyCheckin{{Outcome: CheckinDone}}
			},
		}
		var loop wbCheckinLoop
		got := loop.tick(context.Background(), runner)
		if len(got) != 1 || got[0].Outcome != CheckinFailed || got[0].Msg != context.DeadlineExceeded.Error() {
			t.Fatalf("built-in check-in after a 3m operation: %+v", got)
		}
	})
}

func TestPluginCheckinOwnBudgetLetsBothAccountsFinishPastRound(t *testing.T) {
	pluginCheckinBudgetFixture(t, "budget-a", "budget-b")
	old := pluginAccountCheckin
	var calls []string
	pluginAccountCheckin = func(ctx context.Context, id, account string) (plugin.Checkin, error) {
		calls = append(calls, account)
		if id != "fakeco" || ctx.Value(checkinBudgetTestKey{}) != "round-value" {
			t.Fatalf("plugin call context/provider: id=%q value=%v", id, ctx.Value(checkinBudgetTestKey{}))
		}
		time.Sleep(3 * time.Minute)
		if err := ctx.Err(); err != nil {
			return plugin.Checkin{}, err
		}
		return plugin.Checkin{Outcome: CheckinClaimed}, nil
	}
	t.Cleanup(func() { pluginAccountCheckin = old })
	synctest.Test(t, func(t *testing.T) {
		parent := context.WithValue(context.Background(), checkinBudgetTestKey{}, "round-value")
		var loop wbCheckinLoop
		c := pluginCheckiner{now: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }}
		rs := loop.tick(parent, c)
		if len(rs) != 2 || rs[0].Outcome != CheckinClaimed || rs[1].Outcome != CheckinClaimed {
			t.Fatalf("plugin accounts after round budget: %+v", rs)
		}
	})
	if len(calls) != 2 {
		t.Fatalf("plugin account calls = %d, want 2", len(calls))
	}
}

func TestPluginCheckinParentCancellationAfterRoundStopsNextAccount(t *testing.T) {
	pluginCheckinBudgetFixture(t, "cancel-a", "cancel-b")
	old := pluginAccountCheckin
	var calls int
	pluginAccountCheckin = func(ctx context.Context, _, _ string) (plugin.Checkin, error) {
		calls++
		if calls == 1 {
			time.Sleep(3 * time.Minute)
			return plugin.Checkin{Outcome: CheckinClaimed}, nil
		}
		select {
		case <-ctx.Done():
			return plugin.Checkin{}, ctx.Err()
		case <-time.After(3 * time.Minute):
			return plugin.Checkin{Outcome: CheckinClaimed}, nil
		}
	}
	t.Cleanup(func() { pluginAccountCheckin = old })
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(4*time.Minute, cancel)
		var loop wbCheckinLoop
		c := pluginCheckiner{now: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }}
		rs := loop.tick(parent, c)
		if len(rs) != 2 || rs[0].Outcome != CheckinClaimed || rs[1].Outcome != CheckinFailed {
			t.Fatalf("parent cancellation after round: %+v", rs)
		}
	})
}

// A check-in that runs its own budget out is a slow plugin, not one that
// got no answer: it waits wbCheckinRetry, never the offline 1, 2, 4
// minutes, each of which started the plugin's day over (#7894).
func TestPluginCheckinBudgetSpentIsNotOffline(t *testing.T) {
	pluginCheckinBudgetFixture(t, "slow-a")
	old := pluginAccountCheckin
	pluginAccountCheckin = func(ctx context.Context, _, _ string) (plugin.Checkin, error) {
		<-ctx.Done()
		return plugin.Checkin{}, ctx.Err()
	}
	t.Cleanup(func() { pluginAccountCheckin = old })
	synctest.Test(t, func(t *testing.T) {
		var loop wbCheckinLoop
		c := pluginCheckiner{now: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }}
		rs := loop.tick(context.Background(), c)
		if len(rs) != 1 || rs[0].Outcome != CheckinFailed {
			t.Fatalf("a check-in past its budget: %+v", rs)
		}
		if rs[0].Offline || rs[0].retryAfter() != wbCheckinRetry {
			t.Fatalf("a check-in past its budget was taken for offline: offline=%v, again in %s", rs[0].Offline, rs[0].retryAfter())
		}
	})
	// a caller's own cancellation is not the budget's
	synctest.Test(t, func(t *testing.T) {
		round, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		ctx, stop := withCheckinBudget(round)
		defer stop()
		<-ctx.Done()
		if r := checkinBudgetFailed(round, ctx, ctx.Err()); !r.Offline {
			t.Fatalf("the caller's deadline read as the budget's: %+v", r)
		}
	})
}

func pluginCheckinBudgetFixture(t *testing.T, keys ...string) []pluginCheckinProvider {
	t.Helper()
	pluginCheckinSandbox(t, keys...)
	s := settings.Load()
	s.PluginCheckins = map[string]bool{"fakeco": true}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pluginCheckinPath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	ps := pluginCheckinProviders()
	if len(ps) != 1 || len(ps[0].accounts) != len(keys) {
		t.Fatalf("plugin check-in fixture: %+v", ps)
	}
	return ps
}

func TestCheckinBudgetKeepsParentValuesAndOwnDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent := context.WithValue(context.Background(), checkinBudgetTestKey{}, "round-value")
		ctx, cancel := withCheckinBudget(parent)
		defer cancel()
		if got := ctx.Value(checkinBudgetTestKey{}); got != "round-value" {
			t.Fatalf("budget context value = %v, want round-value", got)
		}
		if deadline, ok := ctx.Deadline(); !ok || !deadline.Equal(time.Now().Add(checkinBudget)) {
			t.Fatalf("budget deadline = %v, %v; want ten minutes", deadline, ok)
		}
		synctest.Wait()
		time.Sleep(checkinBudget)
		synctest.Wait()
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("budget error = %v, want deadline exceeded", ctx.Err())
		}
	})
}

func TestCheckinBudgetHonorsParentCancellationAndDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		ctx, stop := withCheckinBudget(parent)
		cancel()
		synctest.Wait()
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("canceled parent error = %v, want canceled", ctx.Err())
		}
		stop()

		parent, cancel = context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		ctx, stop = withCheckinBudget(parent)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("parent deadline error = %v, want deadline exceeded", ctx.Err())
		}
	})
}

type checkinBudgetTestKey struct{}

type checkinRunnerFunc struct {
	clockFunc   func() time.Time
	checkinFunc func(context.Context, bool) []WorkBuddyCheckin
}

func (f checkinRunnerFunc) clock() time.Time {
	return f.clockFunc()
}

func (f checkinRunnerFunc) checkinNow(ctx context.Context, soon bool) []WorkBuddyCheckin {
	return f.checkinFunc(ctx, soon)
}

// A plugin that answers a fetch with no reply as a failed check-in, not a
// throw, is offline all the same: WorkBuddy's plugin handed Bun's
// "getaddrinfo ENOTFOUND copilot.tencent.com" back on a wake-up, and the
// claim waited the full wbCheckinRetry where a thrown one waits a minute
// (plugins#2134). A failure the vendor answered still waits the half hour.
func TestPluginCheckinFailedAnswerWithNoReplyIsOffline(t *testing.T) {
	pluginCheckinBudgetFixture(t, "wake-a", "vendor-b")
	old := pluginAccountCheckin
	// account is the sign-in's own key, not its name: the first asked
	// gets no reply, the other the vendor's refusal
	asked, role := map[string]int{}, map[string]string{}
	pluginAccountCheckin = func(_ context.Context, _, account string) (plugin.Checkin, error) {
		if role[account] == "" {
			role[account] = map[bool]string{true: "wake-a", false: "vendor-b"}[len(role) == 0]
		}
		asked[role[account]]++
		if role[account] == "wake-a" {
			return plugin.Checkin{Outcome: CheckinFailed, Message: "getaddrinfo ENOTFOUND copilot.tencent.com"}, nil
		}
		return plugin.Checkin{Outcome: CheckinFailed, Message: "活动太火爆，请稍后再试"}, nil
	}
	t.Cleanup(func() { pluginAccountCheckin = old })
	now := time.Date(2026, 12, 6, 10, 15, 31, 0, beijing)
	c := pluginCheckiner{now: func() time.Time { return now }}
	rs := c.checkinNow(context.Background(), false)
	if len(rs) != 2 {
		t.Fatalf("answers: %+v", rs)
	}
	for _, r := range rs {
		wantOffline := strings.Contains(r.Msg, "ENOTFOUND")
		if r.Outcome != CheckinFailed || r.Offline != wantOffline {
			t.Fatalf("%q: outcome %s, offline %v, want offline %v", r.Msg, r.Outcome, r.Offline, wantOffline)
		}
	}
	// a minute on, the one that got no reply is asked again; the vendor's
	// refusal is not
	now = now.Add(wbCheckinSoon)
	c.checkinNow(context.Background(), false)
	if asked["wake-a"] != 2 || asked["vendor-b"] != 1 {
		t.Fatalf("a minute on, asked %v; want wake-a twice, vendor-b once", asked)
	}
	// and again two minutes after that, its second offline try
	now = now.Add(2 * wbCheckinSoon)
	c.checkinNow(context.Background(), false)
	if asked["wake-a"] != 3 || asked["vendor-b"] != 1 {
		t.Fatalf("three minutes on, asked %v; want wake-a three times, vendor-b once", asked)
	}
}

// A fetch that waited past its own AbortSignal.timeout got no reply either,
// in Bun's words and Node's, so a plugin's failed answer carrying them is
// offline (#9366); a vendor's refusal that says it is busy is not.
func TestUnansweredTakesFetchTimeouts(t *testing.T) {
	for msg, want := range map[string]bool{
		"The operation timed out.":                               true,
		"TimeoutError: The operation was aborted due to timeout": true,
		"fetch failed: UND_ERR_CONNECT_TIMEOUT":                  true,
		"getaddrinfo ENOTFOUND copilot.tencent.com":              true,
		"活动太火爆，请稍后再试":                                            false,
		"request timed out, please try again later":              false,
	} {
		if got := unanswered.MatchString(msg); got != want {
			t.Errorf("%q: unanswered %v, want %v", msg, got, want)
		}
	}
}
