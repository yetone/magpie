package usage

import (
	"testing"
	"time"
)

// A rolling window (#2075) is a period of its own: it ends now and began
// that long ago, where the presets begin at a local midnight — what
// `magpie usage --last 24h` asks for when today is 35 minutes old and a
// preset would give a whole calendar day.
func TestRollingWindowIsAPeriod(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local))
	at := func(m time.Month, d, h int) time.Time { return time.Date(2026, m, d, h, 0, 0, 0, time.Local) }
	for _, when := range []time.Time{
		at(10, 9, 11), // 25 hours ago
		at(10, 9, 13), // 23 hours ago
		at(10, 10, 11),
	} {
		Append(Record{Time: when, Agent: "claude", Provider: "openai", Model: "m", Input: 10, Status: 200})
	}
	p, ok := LastOf(24 * time.Hour)
	if !ok || !p.Known() || p.Last() != 24*time.Hour { // the period's text is its duration's own form ("last:24h0m0s"), which reads back as 24h
		t.Fatalf("LastOf(24h): %q %v", p, ok)
	}
	if got := p.Last(); got != 24*time.Hour {
		t.Errorf("Last(): %v, want 24h", got)
	}
	if !p.Since(now).Equal(at(10, 9, 12)) {
		t.Errorf("Since: %v, want Oct 9 12:00", p.Since(now))
	}
	if !p.Until(now).Equal(now.Add(aheadKept)) { // a clock a little ahead is still now (#10031)
		t.Errorf("Until: %v, want %v past now", p.Until(now), aheadKept)
	}
	s := Summarize(p)
	if s.Calls != 2 || s.Period != p {
		t.Errorf("Summarize(%s): %d calls, period %q; want 2", p, s.Calls, s.Period)
	}
	if s.Bucket != "hour" || len(s.Series) != 25 {
		t.Errorf("Summarize(%s): %d %s points; want 25 hours", p, len(s.Series), s.Bucket)
	}
	if !s.Series[0].Time.Equal(at(10, 9, 12)) || !s.Series[24].Time.Equal(at(10, 10, 12)) {
		t.Errorf("Summarize(%s): points %v..%v", p, s.Series[0].Time, s.Series[24].Time)
	}
	if l := LedgerOf(p, Filter{}); len(l.Rows) != 2 {
		t.Errorf("LedgerOf(%s): %d rows, want 2", p, len(l.Rows))
	}
	if d := Direct(p); d.Period != p || !d.Since.Equal(at(10, 9, 12)) {
		t.Errorf("Direct(%s): period %q since %v", p, d.Period, d.Since)
	}
}

// Longer than two days, a rolling window's chart is a day each.
func TestRollingWindowOverTwoDaysIsDays(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local))
	Append(Record{Time: now.Add(-time.Hour), Agent: "claude", Provider: "openai", Model: "m", Input: 10, Status: 200})
	p, _ := LastOf(72 * time.Hour)
	if s := Summarize(p); s.Calls != 1 || s.Bucket != "day" || len(s.Series) != 4 {
		t.Errorf("Summarize(%s): %d calls, %d %s points; want 1 in 4 days", p, s.Calls, len(s.Series), s.Bucket)
	}
}

// Minutes work too, and so does a fractional day the CLI's --days builds.
func TestRollingWindowFractions(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local))
	Append(Record{Time: now.Add(-30 * time.Minute), Agent: "claude", Provider: "openai", Model: "m", Input: 10, Status: 200})
	p, _ := LastOf(90 * time.Minute)
	if s := Summarize(p); s.Calls != 1 || s.Bucket != "hour" || len(s.Series) != 3 || s.Series[1].Calls != 1 {
		t.Errorf("Summarize(%s): %d calls, %d %s points; want 1 in 3 clock hours (10:00..12:00)", p, s.Calls, len(s.Series), s.Bucket)
	}
	if q, _ := LastOf(36 * time.Hour); q.Last() != 36*time.Hour {
		t.Errorf("LastOf(36h): %v", q.Last())
	}
}

func TestRollingWindowRejectsJunk(t *testing.T) {
	for _, bad := range []Period{"last:0s", "last:abc", "last:-5m", "last:", "last", "90d"} {
		if bad.Known() {
			t.Errorf("%q is known", bad)
		}
		if bad.Last() != 0 {
			t.Errorf("%q lasts %v", bad, bad.Last())
		}
	}
	if p, ok := LastOf(0); ok || p != "" {
		t.Errorf("LastOf(0): %q %v", p, ok)
	}
	if p, ok := LastOf(-time.Hour); ok || p != "" {
		t.Errorf("LastOf(-1h): %q %v", p, ok)
	}
}

// A rolling window's start moves with the clock while the log stays as it
// is: a summary asked again later doesn't count a call that has fallen out
// of it, as a kept summary would (#2075).
func TestRollingWindowIsNotKeptStale(t *testing.T) {
	pageHome(t)
	at := time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local)
	holdClock(t, at)
	Append(Record{Time: at.Add(-30 * time.Minute), Agent: "claude", Provider: "openai", Model: "m", Input: 10, Status: 200})
	p, _ := LastOf(time.Hour)
	if s := SummarizeTop(p, 10); s.Calls != 1 {
		t.Fatalf("at noon: %d calls, want 1", s.Calls)
	}
	holdClock(t, at.Add(time.Hour))
	if s := SummarizeTop(p, 10); s.Calls != 0 {
		t.Errorf("an hour later: %d calls, want 0 (the call is 90 minutes old)", s.Calls)
	}
}

// Rolling windows up to 48 hours bucket on local clock hours (:00) ending at
// now's clock hour rather than shifting every bar by now's minute offset or
// appending an empty future bucket after now. Calls older than now-d are still
// excluded, and every clock hour of today matches Today's chart identically.
func TestRollingWindowClockHoursMatchToday(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 10, 10, 8, 51, 0, 0, time.Local))
	at := func(d, h, m int) time.Time { return time.Date(2026, 10, d, h, m, 0, 0, time.Local) }
	for _, when := range []time.Time{
		at(9, 8, 30),  // 24h21m ago: excluded from last:24h
		at(9, 8, 55),  // 23h56m ago: in Oct 9 08:00 bucket
		at(10, 1, 15), // today 01:00
		at(10, 1, 55), // today 01:00
		at(10, 8, 20), // today 08:00 (current hour)
	} {
		Append(Record{Time: when, Agent: "codex", Provider: "openai", Model: "m", Input: 100, Output: 10, Status: 200})
	}
	p, _ := LastOf(24 * time.Hour)
	s24 := Summarize(p)
	sToday := Summarize(Today)
	pg24 := QueryPage(p, Filter{}, 0, 50)
	pgToday := QueryPage(Today, Filter{}, 0, 50)
	_, led24 := LedgerSeries(p, LedgerOf(p, Filter{}).Rows)

	if s24.Calls != 4 || pg24.Total != 4 {
		t.Fatalf("last:24h totals: summary=%d page=%d, want 4 (now=%v)", s24.Calls, pg24.Total, now)
	}
	if s24.Bucket != "hour" || len(s24.Series) != 25 || len(pg24.Series) != 25 || len(led24) != 25 {
		t.Fatalf("last:24h buckets: summary=%d(%s) page=%d ledger=%d, want 25 hour buckets",
			len(s24.Series), s24.Bucket, len(pg24.Series), len(led24))
	}
	wantStart, wantEnd := at(9, 8, 0), at(10, 8, 0)
	if !s24.Series[0].Time.Equal(wantStart) || !s24.Series[24].Time.Equal(wantEnd) {
		t.Fatalf("last:24h span %v..%v, want %v..%v", s24.Series[0].Time, s24.Series[24].Time, wantStart, wantEnd)
	}
	if s24.Series[0].Calls != 1 || pg24.Series[0].Calls != 1 || led24[0].Calls != 1 {
		t.Fatalf("Oct 9 08:00 partial edge hour: summary=%d page=%d ledger=%d, want 1",
			s24.Series[0].Calls, pg24.Series[0].Calls, led24[0].Calls)
	}
	if s24.Series[24].Calls != 1 || pg24.Series[24].Calls != 1 || led24[24].Calls != 1 {
		t.Fatalf("current hour Oct 10 08:00: summary=%d page=%d ledger=%d, want 1",
			s24.Series[24].Calls, pg24.Series[24].Calls, led24[24].Calls)
	}
	// Hours 00:00..08:00 of Oct 10 sit at indices 16..24 in last:24h and 0..8 in Today.
	for h := 0; h <= 8; h++ {
		if !pg24.Series[16+h].Time.Equal(pgToday.Series[h].Time) ||
			pg24.Series[16+h].Calls != pgToday.Series[h].Calls ||
			pg24.Series[16+h].Cost != pgToday.Series[h].Cost {
			t.Errorf("QueryPage hour %02d:00 mismatch: last:24h=(%v calls=%d cost=%v) today=(%v calls=%d cost=%v)",
				h, pg24.Series[16+h].Time, pg24.Series[16+h].Calls, pg24.Series[16+h].Cost,
				pgToday.Series[h].Time, pgToday.Series[h].Calls, pgToday.Series[h].Cost)
		}
		if !s24.Series[16+h].Time.Equal(sToday.Series[h].Time) ||
			s24.Series[16+h].Calls != sToday.Series[h].Calls ||
			s24.Series[16+h].Cost != sToday.Series[h].Cost {
			t.Errorf("Summarize hour %02d:00 mismatch: last:24h=(%v calls=%d cost=%v) today=(%v calls=%d cost=%v)",
				h, s24.Series[16+h].Time, s24.Series[16+h].Calls, s24.Series[16+h].Cost,
				sToday.Series[h].Time, sToday.Series[h].Calls, sToday.Series[h].Cost)
		}
		if led24[16+h].Calls != pgToday.Series[h].Calls {
			t.Errorf("LedgerSeries hour %02d:00 mismatch: last:24h=%d today=%d",
				h, led24[16+h].Calls, pgToday.Series[h].Calls)
		}
	}
}
