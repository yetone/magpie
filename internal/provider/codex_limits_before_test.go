package provider

import (
	"testing"
	"time"
)

// zyh6036 on X: a week reset showed 100% left, then a while later
// yesterday's 29% again, its old reset with it. A turn begun before the
// reset ends after it, telling the window it began in: what is known of
// the new window stays, on the card and for routing.
func TestNoteCodexLimitsKeepsTheWindowStartedAgain(t *testing.T) {
	const week, five = 7 * 24 * time.Hour, 5 * time.Hour
	now := time.Now().Truncate(time.Second)
	for _, c := range []struct {
		name  string
		known CodexLimit
		heard CodexLimit
		taken bool
	}{
		{"the week before the reset", CodexLimit{0, week, now.Add(week - 2*time.Minute)}, CodexLimit{71, week, now.Add(6 * 24 * time.Hour)}, false},
		{"the five hours before the reset", CodexLimit{1, five, now.Add(five - 9*time.Minute)}, CodexLimit{88, five, now.Add(40 * time.Minute)}, false},
		{"more used of the same week", CodexLimit{0, week, now.Add(week - 2*time.Minute)}, CodexLimit{3, week, now.Add(week - 3*time.Minute)}, true},
		{"a later week", CodexLimit{71, week, now.Add(6 * 24 * time.Hour)}, CodexLimit{0, week, now.Add(week)}, true},
		{"less used, a sooner reset", CodexLimit{40, week, now.Add(week - 2*time.Minute)}, CodexLimit{2, week, now.Add(6 * 24 * time.Hour)}, true},
		{"no reset told", CodexLimit{0, week, now.Add(week - 2*time.Minute)}, CodexLimit{9, week, time.Time{}}, true},
		{"a sooner reset long after the window started", CodexLimit{10, week, now.Add(5 * 24 * time.Hour)}, CodexLimit{12, week, now.Add(4 * 24 * time.Hour)}, true},
		{"the known window over", CodexLimit{10, 30 * time.Minute, now.Add(-time.Minute)}, CodexLimit{12, 30 * time.Minute, now.Add(-20 * time.Minute)}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			resetUsed(t)
			reset := c.known.Resets
			usedCache.Lock()
			usedCache.m["codex"] = map[string]Allowance{"me@example.com": {{Used: c.known.Used, Resets: reset, Span: c.known.Span}}}
			usedCache.at["codex"] = now
			usedCache.Unlock()
			ws := []QuotaWindow{{Name: "w", Used: c.known.Used, ResetsAt: &reset, Span: c.known.Span}}
			loginUsageCache.Lock()
			loginUsageCache.m = map[string]loginUsageEntry{"codex/me@example.com": {at: now,
				q: SubscriptionQuota{Provider: "codex", Windows: ws}, read: SubscriptionQuota{Provider: "codex", Windows: ws}}}
			loginUsageCache.Unlock()

			NoteCodexLimits("codex", "me@example.com", []CodexLimit{c.heard})

			want, back := c.known.Used, c.known.Resets
			if c.taken {
				want = c.heard.Used
				if !c.heard.Resets.IsZero() {
					back = c.heard.Resets
				}
			}
			if l := Allowances("codex")["me@example.com"][0]; l.Used != want || !l.Resets.Equal(back) {
				t.Errorf("routing holds %v%% till %v, want %v%% till %v", l.Used, l.Resets, want, back)
			}
			loginUsageCache.Lock()
			e := loginUsageCache.m["codex/me@example.com"]
			loginUsageCache.Unlock()
			for of, w := range map[string]QuotaWindow{"card": e.q.Windows[0], "reading": e.read.Windows[0]} {
				if w.Used != want || !w.ResetsAt.Equal(back) {
					t.Errorf("the %s has %v%% till %v, want %v%% till %v", of, w.Used, *w.ResetsAt, want, back)
				}
			}
		})
	}
}
