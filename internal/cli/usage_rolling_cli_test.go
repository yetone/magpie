package cli

import (
	"encoding/csv"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	stats "github.com/yetone/magpie/internal/usage"
)

// magpie usage --last and --days read a rolling window ending now (#2075):
// what --csv rows and the summary both cover, where the presets begin at a
// local midnight.
func TestUsageRollingWindow(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	stats.Append(stats.Record{Time: now.Add(-time.Hour), Agent: "codex", Provider: "a", Model: "m", Input: 10, Status: 200})
	stats.Append(stats.Record{Time: now.Add(-25 * time.Hour), Agent: "claude", Provider: "b", Model: "m", Input: 10, Status: 200})
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "--csv", "--last", "24h"}); err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 { // the header and the call an hour old, not the one 25 hours old
		t.Fatalf("%d rows, want 2:\n%s", len(recs), b.String())
	}
	b.Reset()
	if err := usageTo(&b, []string{"usage", "--csv", "--days", "1.5"}); err != nil {
		t.Fatal(err)
	}
	recs, _ = csv.NewReader(strings.NewReader(b.String())).ReadAll()
	if len(recs) != 3 { // 36 hours: both calls
		t.Fatalf("--days 1.5: %d rows, want 3", len(recs))
	}
	b.Reset()
	if err := usageTo(&b, []string{"usage", "--last", "24h"}); err != nil {
		t.Fatal(err)
	}
	if s := b.String(); !strings.Contains(s, "last 1 day") || !strings.Contains(s, "1 call") {
		t.Errorf("summary says neither its window nor its count:\n%s", s)
	}
}

// A call stamped ahead of now isn't counted in today, --last 24h or
// --days 1 (#10031, the reporter's three calls), and all keeps it.
func TestUsagePeriodsLeaveFutureCallsOut(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	for _, c := range []struct {
		model string
		at    time.Time
	}{
		{"ten-days-ago", now.AddDate(0, 0, -10)},
		{"current", now},
		{"future", now.Add(48 * time.Hour)},
	} {
		stats.Append(stats.Record{Time: c.at, Agent: "codex", Provider: "a", Model: c.model, Input: 5, Output: 2, Status: 200})
	}
	for _, args := range [][]string{
		{"usage", "--csv", "today"},
		{"usage", "--csv", "--last", "24h"},
		{"usage", "--csv", "--days", "1"},
	} {
		var b strings.Builder
		if err := usageTo(&b, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		recs, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if len(recs) != 2 || !slices.Contains(recs[1], "current") {
			t.Errorf("%v: want the header and current:\n%s", args, b.String())
		}
	}
	for _, args := range [][]string{
		{"usage", "today"},
		{"usage", "--last", "24h"},
		{"usage", "--days", "1"},
	} {
		var b strings.Builder
		if err := usageTo(&b, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if s := b.String(); !strings.Contains(s, "7 tokens") || !strings.Contains(s, "1 call ") {
			t.Errorf("%v: want 7 tokens in 1 call:\n%s", args, s)
		}
	}
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "--csv", "all"}); err != nil {
		t.Fatal(err)
	}
	if recs, _ := csv.NewReader(strings.NewReader(b.String())).ReadAll(); len(recs) != 4 {
		t.Errorf("all: %d rows, want the header and all 3 calls:\n%s", len(recs), b.String())
	}
}

// An absent window keeps the default, while an explicitly empty --last or
// --days is a missing value rather than a request to widen the window.
func TestUsageRollingWindowAbsentAndEmpty(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	stats.Append(stats.Record{Time: now, Agent: "codex", Provider: "a", Model: "current", Status: 200})
	stats.Append(stats.Record{Time: now.AddDate(0, 0, -10), Agent: "codex", Provider: "a", Model: "ten-days-ago", Status: 200})
	stats.Append(stats.Record{Time: now.AddDate(0, 0, -40), Agent: "codex", Provider: "a", Model: "forty-days-ago", Status: 200})

	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "--csv"}); err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 { // the header and the two calls inside the default window
		t.Fatalf("absent window: %d rows, want 3:\n%s", len(recs), b.String())
	}

	for _, args := range [][]string{
		{"usage", "--last="},
		{"usage", "--days="},
		{"usage", "--last", ""},
		{"usage", "--days", ""},
	} {
		err := usageTo(&strings.Builder{}, args)
		if err == nil {
			t.Errorf("%v: no error", args)
			continue
		}
		if !strings.Contains(err.Error(), "takes a value") {
			t.Errorf("%v: %v, want a missing-value error", args, err)
		}
	}
}

func TestUsageRollingWindowRejectsJunk(t *testing.T) {
	groupsHome(t)
	for _, args := range [][]string{
		{"usage", "--last", "abc"},
		{"usage", "--last", "0s"},
		{"usage", "--days", "0"},
		{"usage", "--days", "-1"},
		{"usage", "--days"},
		{"usage", "--last"},
		{"usage", "--last", "24h", "--days", "1"},
		{"usage", "--last", "24h", "7d"}, // which window was meant can't be told
		{"usage", "--days", "NaN"},
		{"usage", "--days", "Inf"},
		{"usage", "--days", "1e30"},
	} {
		if err := usageTo(&strings.Builder{}, args); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

// --last composes with --account as a preset does: the window's calls that
// account answered, and no other's (#2075, #557).
func TestUsageRollingWindowWithAccount(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	stats.Append(stats.Record{Time: now.Add(-time.Hour), Agent: "codex", Provider: "a", ProviderAccount: "me@x", Model: "m", Input: 10, Status: 200})
	stats.Append(stats.Record{Time: now.Add(-2 * time.Hour), Agent: "codex", Provider: "a", ProviderAccount: "other@x", Model: "m", Input: 10, Status: 200})
	stats.Append(stats.Record{Time: now.Add(-30 * time.Hour), Agent: "codex", Provider: "a", ProviderAccount: "me@x", Model: "m", Input: 10, Status: 200})
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "--csv", "--account", "me@x", "--last", "24h"}); err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 { // the header and me@x's call an hour old
		t.Fatalf("%d rows, want 2:\n%s", len(recs), b.String())
	}
}

// --last takes days too, the unit time.ParseDuration has no name for: "1d",
// "1.5d" and "1.5 days" are 24, 36 and 36 hours, and a value it can't read
// is said to be that rather than a zero (#8195).
func TestUsageLastDays(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	stats.Append(stats.Record{Time: now.Add(-23 * time.Hour), Agent: "codex", Provider: "a", Model: "m", Input: 10, Status: 200})
	stats.Append(stats.Record{Time: now.Add(-30 * time.Hour), Agent: "claude", Provider: "b", Model: "m", Input: 10, Status: 200})
	for _, tc := range []struct {
		window string
		rows   int // the header and the calls the window holds
	}{
		{"24h", 2}, {"1d", 2},
		{"36h", 3}, {"1.5d", 3}, {"1.5 days", 3},
	} {
		var b strings.Builder
		if err := usageTo(&b, []string{"usage", "--csv", "--last", tc.window}); err != nil {
			t.Fatalf("--last %s: %v", tc.window, err)
		}
		recs, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
		if err != nil {
			t.Fatalf("--last %s: %v", tc.window, err)
		}
		if len(recs) != tc.rows {
			t.Errorf("--last %s: %d rows, want %d", tc.window, len(recs), tc.rows)
		}
	}
}

// What --last can't read is named as that, not as a zero: "greater than
// zero" sent a reader looking for a zero value that wasn't there (#8195).
func TestUsageLastJunkSaidPlainly(t *testing.T) {
	groupsHome(t)
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "--last", "1 fortnight"}); err == nil || !strings.Contains(err.Error(), "not a duration") {
		t.Errorf("--last 1 fortnight: %v, want it called not a duration", err)
	}
	b.Reset()
	if err := usageTo(&b, []string{"usage", "--last", "0d"}); err == nil || !strings.Contains(err.Error(), "greater than zero") {
		t.Errorf("--last 0d: %v, want it called not above zero", err)
	}
}

// A period or a flag magpie usage doesn't take is named in the error, and a
// rolling window written as a period says --last (#10921, jinpwng on X).
func TestUsageNamesWhatItCantTake(t *testing.T) {
	groupsHome(t)
	for _, tc := range []struct {
		args []string
		says string
	}{
		{[]string{"usage", "1d"}, `"1d" is not a period: a rolling window ending now is --last 1d`},
		{[]string{"usage", "24h"}, `--last 24h`},
		{[]string{"usage", "yesterday"}, `"yesterday" is not a period`},
		{[]string{"usage", "--since", "2026-12-01"}, `unknown flag "--since"`},
		{[]string{"usage", "--csv", "today", "extra"}, `one period, not "today" and "extra"`},
	} {
		err := usageTo(&strings.Builder{}, tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%v: %v, want %q", tc.args, err, tc.says)
		}
	}
}

// magpie usage --agent, --key and --model narrow the summary and the CSV
// together (#10921, jinpwng on X: every host reported as one agent and was
// told apart by its gateway key). --key takes a key's id or its name, and
// none for the calls that carried no key; --agent given twice keeps either.
func TestUsageFiltersTogether(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	if _, err := access.Update("add-key", access.Change{Name: "Host A"}); err != nil {
		t.Fatal(err)
	}
	keys, err := access.List()
	if err != nil || len(keys) == 0 {
		t.Fatal(keys, err)
	}
	a := keys[len(keys)-1].ID
	for i, r := range []stats.Record{
		{Agent: "Infinitary", CallerKeyID: a, Provider: "a", Model: "m", Input: 1100},
		{Agent: "Infinitary", CallerKeyID: a, Provider: "a", Model: "only-a", Input: 2200},
		{Agent: "Infinitary", CallerKeyID: "host-b", Provider: "a", Model: "m", Input: 4400},
		{Agent: "codex", CallerKeyID: a, Provider: "a", Model: "m", Input: 8800},
		{Agent: "codex", Provider: "a", Model: "m", Input: 1700},
	} {
		r.Time, r.Status = now.Add(-time.Duration(i+1)*time.Minute), 200
		stats.Append(r)
	}
	run := func(args ...string) string {
		t.Helper()
		var b strings.Builder
		if err := usageTo(&b, append([]string{"usage"}, args...)); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		return b.String()
	}
	for _, tc := range []struct {
		args []string
		head string
		rows int
	}{
		{[]string{"--agent", "Infinitary", "--key", a}, "3.3K tokens", 2},
		{[]string{"--agent", "Infinitary", "--key", "Host A"}, "3.3K tokens", 2},
		{[]string{"--key=host a", "--agent=Infinitary", "--model", "m"}, "1.1K tokens", 1},
		{[]string{"--agent", "Infinitary", "--agent", "codex", "--key", a}, "12.1K tokens", 3},
		{[]string{"--key", "none"}, "1.7K tokens", 1},
		{[]string{"--agent", "Infinitary", "--key", "host-b", "--model", "m"}, "4.4K tokens", 1},
	} {
		if out := run(append(tc.args, "today")...); !strings.Contains(out, tc.head) || !strings.Contains(out, plural(tc.rows, "call")) {
			t.Errorf("%q: want %s, %s:\n%s", tc.args, tc.head, plural(tc.rows, "call"), out)
		}
		recs, err := csv.NewReader(strings.NewReader(run(append(tc.args, "--csv", "today")...))).ReadAll()
		if err != nil || len(recs)-1 != tc.rows {
			t.Errorf("%q --csv: %d rows, want %d (%v)", tc.args, len(recs)-1, tc.rows, err)
		}
	}
	// the prompt's share read from the cache, of the calls kept (#10921):
	// pi's 300 of 400, then 300 of 10,900 with codex's two calls beside it
	stats.Append(stats.Record{Time: now.Add(-30 * time.Second), Agent: "pi", Provider: "a", Model: "m", Input: 100, CacheRead: 300, Status: 200})
	if out := run("--agent", "pi", "today"); !strings.Contains(out, "cache hit 75%") {
		t.Errorf("pi's cache hit:\n%s", out)
	}
	if out := run("--agent", "pi", "--agent", "codex", "today"); !strings.Contains(out, "cache hit 3%") {
		t.Errorf("pi's and codex's cache hit:\n%s", out)
	}
	if out := run("--agent", "nobody", "today"); !strings.Contains(out, "match the filters") {
		t.Errorf("no match: %s", out)
	}
	for _, args := range [][]string{{"--key"}, {"--key", "a", "--key", "b"}, {"--agent="}} {
		var b strings.Builder
		if err := usageTo(&b, append([]string{"usage"}, args...)); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
}
