package provider

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// DD on Discord: a setup-token account's usage is never read, so the
// windows a warm-up reads stay as from before it, not started, and every
// warm-up of the account was taken as one that left them not started,
// sent again a quarter of an hour later and on. Its run's
// rate_limit_event says when each window renews (ClaudeWarmTold): the
// window started, it runs till then, and nothing more goes until it
// renews.
func TestClaudeWarmToldResetStartsTheWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude-warmup.json")
	start := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC)
	now := start
	fiveEnds, weekEnds := start.Add(fiveHours), start.Add(week)
	stale := SubscriptionQuota{Windows: []QuotaWindow{{Name: "5 hours", Span: fiveHours}, {Name: "7 days", Span: week}}}
	sent := 0
	w := codexWarmer{path: path, now: func() time.Time { return now },
		usage: func(context.Context) map[string]SubscriptionQuota { return map[string]SubscriptionQuota{"a@x": stale} },
		send: func(ctx context.Context, _ string) error {
			sent++
			ClaudeWarmTold(ctx, nil, map[string]int64{"five_hour": fiveEnds.Unix(), "seven_day": weekEnds.Unix(), "nobody_knows": 1})
			return nil
		},
		expect: claudeWindowsExpected}
	rs := w.warmNow(context.Background(), "all", nil)
	if sent != 1 || len(rs) != 1 || !rs[0].Resets["5 hours"].Equal(fiveEnds) || !rs[0].Resets["7 days"].Equal(weekEnds) {
		t.Fatalf("first round: %d sent, %+v", sent, rs)
	}
	st := readWarmState(path)["a@x"]
	for name, end := range map[string]time.Time{"5 hours": fiveEnds, "7 days": weekEnds} {
		if x := st[name]; x.Idle != 0 || !x.Retry.IsZero() || !x.ResetsAt.Equal(end) || !x.Told {
			t.Errorf("%s kept as %+v, want started, renewing %v", name, x, end)
		}
	}
	// the reading stays as before the warm-up: nothing more while the
	// window runs as told
	for now.Add(5 * time.Minute).Before(fiveEnds) {
		now = now.Add(5 * time.Minute)
		w.warmNow(context.Background(), "all", nil)
	}
	if sent != 1 {
		t.Fatalf("a window its run said started was warmed %d more times before it renewed", sent-1)
	}
	// it renews: due again, the five hours alone
	now = fiveEnds.Add(time.Minute)
	fiveEnds = now.Add(fiveHours)
	if rs := w.warmNow(context.Background(), "all", nil); sent != 2 || len(rs) != 1 || strings.Join(rs[0].Windows, ",") != "5 hours" {
		t.Fatalf("after it renewed: %d sent, %+v", sent, rs)
	}

	// a run that tells no reset (the -p one): as before, not started as
	// far as is known, another later
	path2 := filepath.Join(t.TempDir(), "w2.json")
	w.path = path2
	w.send = func(context.Context, string) error { sent++; return nil }
	w.warmNow(context.Background(), "all", nil)
	if x := readWarmState(path2)["a@x"]["5 hours"]; x.Idle != 1 || x.Told {
		t.Errorf("a run that told nothing kept %+v, want not started", x)
	}
}

// ClaudeWarmTold outside a warm-up keeps nothing; within one, it keeps
// the windows told, which the warm-up has as the account's allowance.
func TestWarmNowClaudeKeepsWhatItsRunTold(t *testing.T) {
	ClaudeWarmTold(context.Background(), []ClaudeLimit{{Kind: "five_hour", Used: .5}}, map[string]int64{"five_hour": 1})
	_, side := claudeAuthFixture(t, "")
	old := claudeWarmSend
	t.Cleanup(func() { claudeWarmSend = old })
	resets := time.Now().Add(4 * time.Hour).Truncate(time.Second)
	WarmClaudeVia(func(ctx context.Context, _ string) error {
		ClaudeWarmTold(ctx, []ClaudeLimit{{Kind: "five_hour", Used: .03, ResetsAt: resets.Unix()}}, map[string]int64{"five_hour": resets.Unix()})
		return nil
	})
	if err := WarmNow(context.Background(), "claude", side.User); err != nil {
		t.Fatal(err)
	}
	claudeUsage.Lock()
	ws := claudeUsage.m[strings.ToLower(side.User)].ws
	claudeUsage.Unlock()
	if len(ws) != 1 || ws[0].Name != "5 hours" || ws[0].Used != 3 || ws[0].ResetsAt == nil || !ws[0].ResetsAt.Equal(resets) {
		t.Fatalf("kept %+v, want the five hours 3%% used till %v", ws, resets)
	}
}

// The scheduled warm-up spaces its requests (pause): one before each, told
// how many went before it, and a pause that fails, ctx ended, ends the
// round with the rest still due.
func TestWarmRoundSpacesItsRequests(t *testing.T) {
	f := &fakeWarm{now: time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC), errs: map[string]error{}}
	f.ws = map[string][]QuotaWindow{}
	for _, u := range []string{"a@x", "b@x", "c@x"} {
		f.ws[u] = []QuotaWindow{{Name: "5 hours", Span: fiveHours}}
	}
	path := filepath.Join(t.TempDir(), "w.json")
	w := f.warmer(path)
	var mu sync.Mutex
	var pauses []int
	w.pause = func(_ context.Context, i int) error {
		mu.Lock()
		defer mu.Unlock()
		pauses = append(pauses, i)
		if i == 2 {
			return context.DeadlineExceeded
		}
		return nil
	}
	rs := w.warmNow(context.Background(), "all", nil)
	if len(pauses) != 3 || pauses[0] != 0 || pauses[1] != 1 || pauses[2] != 2 {
		t.Fatalf("pauses %v, want one before each request, counting those sent", pauses)
	}
	if strings.Join(f.sent, ",") != "a@x,b@x" || len(rs) != 2 {
		t.Fatalf("sent %v (%+v), want the round ended before c", f.sent, rs)
	}
	// c is due still, and goes the next round
	w.pause = nil
	if rs := w.warmNow(context.Background(), "all", nil); len(rs) != 1 || rs[0].User != "c@x" {
		t.Fatalf("next round: %+v", rs)
	}
	// warmSpacing waits ctx out, no longer
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := warmSpacing(ctx, 1); err == nil {
		t.Fatal("a pause outlived its ctx")
	}
}

// keepWarm gives the usage read and each request its own time, not the
// round one: a round's pauses don't use up its last request's.
func TestWarmTimedGivesEachRequestItsOwn(t *testing.T) {
	var left []time.Duration
	w := codexWarmer{
		usage: func(ctx context.Context) map[string]SubscriptionQuota {
			d, _ := ctx.Deadline()
			left = append(left, time.Until(d))
			return nil
		},
		send: func(ctx context.Context, _ string) error {
			d, _ := ctx.Deadline()
			left = append(left, time.Until(d))
			return nil
		}}
	tw := w.timed(time.Hour)
	tw.usage(context.Background())
	_ = tw.send(context.Background(), "a")
	_ = tw.send(context.Background(), "b")
	if len(left) != 3 {
		t.Fatalf("%d deadlines", len(left))
	}
	for i, d := range left {
		if d < 59*time.Minute {
			t.Errorf("call %d had %v left, want its own hour", i, d)
		}
	}
}
