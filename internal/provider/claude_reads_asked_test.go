package provider

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

func setClaudeReads(t *testing.T, v string) {
	t.Helper()
	s := settings.Load()
	s.ClaudeReads = v
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// countClaudeRuns counts Claude Code's /usage runs from here on, each
// answered as before.
func countClaudeRuns(t *testing.T) *atomic.Int32 {
	t.Helper()
	claudeCLIUsage.RLock()
	run := claudeCLIUsage.f
	claudeCLIUsage.RUnlock()
	var runs atomic.Int32
	UsageClaudeVia(func(ctx context.Context, dir string) (string, error) {
		runs.Add(1)
		return run(ctx, dir)
	})
	return &runs
}

// WhiCCX on X: with Settings → Usage → Claude allowance at "When I
// ask", nothing magpie does by itself runs Claude Code's /usage: not its
// first reading at start-up, the wait after the last one, a first reading
// that failed, a refusal, a window just started, the switch looking for an
// account with room, the pages' and the menu bar's cards, or routing. What
// was read last stays. The user's ask runs it at once, once. Each case runs
// it at "Automatic", so none passes for a run that never comes.
func TestClaudeReadOnlyWhenAsked(t *testing.T) {
	bg := context.Background()
	for _, c := range []struct {
		name string
		do   func(t *testing.T, user, spare string, age func(time.Duration))
	}{
		{"first reading", func(t *testing.T, user, _ string, _ func(time.Duration)) {
			claudeUsage.Lock()
			claudeUsage.m = nil
			claudeUsage.Unlock()
			claudeWindows(bg, user, true)
		}},
		{"its wait up", func(t *testing.T, user, _ string, age func(time.Duration)) {
			age(5 * time.Hour)
			claudeWindows(bg, user, true)
		}},
		{"first reading failed", func(t *testing.T, user, _ string, _ func(time.Duration)) {
			claudeUsage.Lock()
			claudeUsage.m = map[string]claudeUsageEntry{strings.ToLower(user): {tried: time.Now().Add(-5 * time.Hour), err: errClaudeNotAsked}}
			claudeUsage.Unlock()
			claudeWindows(bg, user, true)
		}},
		{"refused for its limit", func(t *testing.T, user, _ string, age func(time.Duration)) {
			age(time.Minute)
			claudeLimitHit.Store(time.Now().UnixNano())
			StaleAllowance("claude", user)
			LoginUsage(bg, "claude")
		}},
		{"a window just started", func(t *testing.T, user, _ string, age func(time.Duration)) {
			age(time.Minute)
			claudeWarmedNow(user)
			LoginUsage(bg, "claude")
		}},
		{"the switch reads a saved account", func(t *testing.T, _, spare string, _ func(time.Duration)) {
			for _, l := range Logins("claude") {
				if l.User == spare {
					readSpare(bg, l)
				}
			}
		}},
		{"the pages and the menu bar", func(t *testing.T, _, _ string, age func(time.Duration)) {
			age(5 * time.Hour)
			Quotas(bg)
		}},
		{"routing", func(t *testing.T, user, _ string, age func(time.Duration)) {
			age(5 * time.Hour)
			AwaitAllowance(bg, "claude", user)
		}},
	} {
		for _, reads := range []string{"", "asked"} {
			t.Run(c.name+"/"+reads, func(t *testing.T) {
				spare, _, age := claudeOutSoon(t, "40")
				runs := countClaudeRuns(t)
				user := claudeActive(t)
				claudeAsked.Store(0)
				setClaudeReads(t, reads)
				t.Cleanup(func() { setClaudeReads(t, "") })
				resetUsed(t)
				forgetUsageReadings()
				runs.Store(0)
				c.do(t, user, spare, age)
				n := runs.Load()
				if reads == "" {
					if n == 0 {
						t.Fatal("read by itself, it ran nothing: the case shows nothing")
					}
					return
				}
				if n != 0 {
					t.Fatalf("nobody asked, and Claude Code's /usage ran %d times", n)
				}
				// the user asks: read at once, and once
				age(time.Hour)
				AskClaudeUsage()
				claudeWindows(bg, user, true)
				claudeWindows(bg, user, true)
				if n := runs.Load(); n != 1 {
					t.Fatalf("asked, /usage ran %d times, want once", n)
				}
			})
		}
	}
}

// An ask answers for itself alone: the account Claude Code is moved to
// hours after the Usage page was opened isn't read for it.
func TestClaudeAskGoesStale(t *testing.T) {
	var out atomic.Value
	out.Store("Current session: 40% used · resets " + sessionReset() + "\n")
	runs := fakeClaudeUsage(t, &out, nil)
	setClaudeReads(t, "asked")
	t.Cleanup(func() { setClaudeReads(t, "") })
	AskClaudeUsage()
	claudeAsked.Store(time.Now().Add(-claudeEveryFor - time.Second).UnixNano())
	if _, err := claudeWindows(context.Background(), "a@x", true); err != errClaudeNotAsked || runs.Load() != 0 {
		t.Fatalf("an old ask: %v, %d runs", err, runs.Load())
	}
	AskClaudeUsage()
	if ws, err := claudeWindows(context.Background(), "a@x", true); err != nil || len(ws) == 0 || runs.Load() != 1 {
		t.Fatalf("asked: %v %+v, %d runs", err, ws, runs.Load())
	}
}

// Claude Code refused for its limit is moved off the account all the same:
// the refusal keeps it out till the reset Anthropic named, with no /usage
// run, and has the switch look once, not at every look after.
func TestClaudeRefusalMovesOffUnread(t *testing.T) {
	spare, _, _ := claudeOutSoon(t, "50")
	runs := countClaudeRuns(t)
	user := claudeActive(t)
	// max was read when the user last asked
	at := time.Now().Add(3 * time.Hour)
	claudeUsage.Lock()
	claudeUsage.m[strings.ToLower(spare)] = claudeUsageEntry{tried: time.Now(), at: time.Now(), ws: []QuotaWindow{{Name: "5 hours", Used: 10, ResetsAt: &at}}}
	claudeUsage.Unlock()
	setClaudeReads(t, "asked")
	t.Cleanup(func() { setClaudeReads(t, "") })
	claudeAsked.Store(0)
	claudeHitLooked.Store(0)
	runs.Store(0)
	session := filepath.Join(filepath.Dir(claudeCredentialsPath()), "projects", "-work", "s1.jsonl")
	writeSession(t, session, `{"type":"user","message":{"role":"user","content":"go"},"timestamp":"`+time.Now().UTC().Format(time.RFC3339Nano)+`"}`)
	claudeLookDue() // finds Claude Code on user
	claudeOn.Lock()
	claudeOn.since = claudeOn.since.Add(-2 * time.Minute)
	claudeOn.Unlock()
	writeSession(t, session, claudeWeeklyRefusal(time.Now(), time.Now().Add(49*time.Hour).Truncate(time.Second)))
	if !claudeLookDue() {
		t.Fatal("refused for its limit, and the switch isn't to look")
	}
	if claudeLookDue() {
		t.Fatal("one refusal has the switch look again and again")
	}
	from, to, _, ok := NextLogin(context.Background(), "claude")
	if !ok || from != user || to != spare {
		t.Fatalf("moved %v from %q to %q, want %q to %q", ok, from, to, user, spare)
	}
	if n := runs.Load(); n != 0 {
		t.Fatalf("nobody asked, and /usage ran %d times", n)
	}
}

// The others keep to their own choice.
func TestClaudeReadsAskedLeavesTheOthers(t *testing.T) {
	setClaudeReads(t, "asked")
	t.Cleanup(func() { setClaudeReads(t, "") })
	if readsAsked() || heldRead(context.Background()) {
		t.Fatal("Claude's choice holds every provider's reads")
	}
	if !ClaudeReadsAsked() {
		t.Fatal("Claude's choice isn't kept")
	}
}

// With no reading to tell it, a scheduled warm-up takes what it started as
// running its whole span, and sends nothing more until then: the week the
// run said nothing of was started again after fifteen minutes, half an
// hour, an hour, until the user asked.
func TestClaudeWarmUpUnreadIsNotSentAgain(t *testing.T) {
	for _, unread := range []bool{false, true} {
		start := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC)
		now, sent := start, 0
		last := SubscriptionQuota{Windows: []QuotaWindow{{Name: "5 hours", Span: fiveHours}, {Name: "7 days", Span: week}}}
		w := codexWarmer{path: filepath.Join(t.TempDir(), "claude-warmup.json"), now: func() time.Time { return now },
			usage: func(context.Context) map[string]SubscriptionQuota { return map[string]SubscriptionQuota{"a@x": last} },
			send: func(ctx context.Context, _ string) error {
				sent++
				ClaudeWarmTold(ctx, nil, map[string]int64{"five_hour": now.Add(fiveHours).Unix()})
				return nil
			},
			expect: claudeWindowsExpected, unread: func() bool { return unread }}
		for now.Before(start.Add(fiveHours - time.Minute)) {
			w.warmNow(context.Background(), "all", nil)
			now = now.Add(5 * time.Minute)
		}
		if !unread {
			if sent < 2 {
				t.Fatalf("%d sent with readings on: the case shows nothing", sent)
			}
			continue
		}
		if sent != 1 {
			t.Fatalf("%d requests in five hours, want the one that started both windows", sent)
		}
		// the five hours renew alone; the week waits for its own end
		now = start.Add(fiveHours + time.Minute)
		if rs := w.warmNow(context.Background(), "all", nil); len(rs) != 1 || strings.Join(rs[0].Windows, ",") != "5 hours" || rs[0].Resets["7 days"] != (time.Time{}) {
			t.Fatalf("after the five hours: %+v", rs)
		}
		now = start.Add(week + time.Minute)
		if rs := w.warmNow(context.Background(), "all", nil); len(rs) != 1 || strings.Join(rs[0].Windows, ",") != "5 hours,7 days" {
			t.Fatalf("after the week: %+v", rs)
		}
	}
}
