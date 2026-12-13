package usage

import (
	"testing"
	"time"
)

// A call stamped past the period's end isn't counted in it (#10031): today,
// 7 days and 30 days end at the coming midnight, a rolling window at now
// with aheadKept to spare, and all keeps every call. One stamped 48 hours
// ahead (a clock run ahead, a file brought in) is counted on its own day.
func TestPeriodsLeaveFutureCallsOut(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local))
	for _, c := range []struct {
		model string
		at    time.Time
	}{
		{"old", now.AddDate(0, 0, -10)},
		{"current", now},
		{"ahead", now.Add(aheadKept - time.Second)}, // another computer's clock, a little ahead
		{"edge", now.Add(aheadKept)},                // the rolling window's end, not in it
		{"tonight", now.Add(3 * time.Hour)},
		{"future", now.Add(48 * time.Hour)},
	} {
		Append(Record{Time: c.at, Agent: "claude", Provider: "openai", Model: c.model, Input: 5, Output: 2, Status: 200})
	}
	rolling, _ := LastOf(24 * time.Hour)
	midnight := time.Date(2026, 10, 11, 0, 0, 0, 0, time.Local)
	for _, c := range []struct {
		p     Period
		until time.Time
		calls int
	}{
		{Today, midnight, 4},
		{Week, midnight, 4},
		{Month, midnight, 5},
		{rolling, now.Add(aheadKept), 2},
	} {
		if got := c.p.Until(now); !got.Equal(c.until) {
			t.Errorf("%s: Until %v, want %v", c.p, got, c.until)
		}
		if l := LedgerOfAt(c.p, Filter{}, now); len(l.Rows) != c.calls || l.Sum.Calls != c.calls || l.Sum.Tokens() != 7*c.calls {
			t.Errorf("LedgerOfAt(%s): %d rows, %+v; want %d calls", c.p, len(l.Rows), l.Sum, c.calls)
		}
		if pg := QueryPage(c.p, Filter{}, 0, 10); pg.Total != c.calls || pg.Sum.Calls != c.calls {
			t.Errorf("QueryPage(%s): %d rows, %+v; want %d calls", c.p, pg.Total, pg.Sum, c.calls)
		}
		if s := Summarize(c.p); s.Calls != c.calls || s.Tokens() != 7*c.calls {
			t.Errorf("Summarize(%s): %+v; want %d calls", c.p, s.Totals, c.calls)
		}
		for _, r := range LedgerOfAt(c.p, Filter{}, now).Rows {
			if r.Model == "future" {
				t.Errorf("%s counts the call 48 hours ahead", c.p)
			}
		}
	}
	if got := All.Until(now); !got.IsZero() {
		t.Errorf("All: Until %v, want none", got)
	}
	if l := LedgerOfAt(All, Filter{}, now); len(l.Rows) != 6 {
		t.Errorf("All: %d rows, want every call (6)", len(l.Rows))
	}
	if s := Summarize(All); s.Calls != 6 {
		t.Errorf("Summarize(All): %d calls, want 6", s.Calls)
	}

	// its own day come, the call 48 hours ahead is today's
	later := holdClock(t, now.Add(49*time.Hour))
	if l := LedgerOfAt(Today, Filter{}, later); len(l.Rows) != 1 || l.Rows[0].Model != "future" {
		t.Errorf("two days on, LedgerOfAt(today): %d rows, want the future call", len(l.Rows))
	}
	if s := Summarize(Today); s.Calls != 1 {
		t.Errorf("two days on, Summarize(today): %d calls, want 1", s.Calls)
	}
}
