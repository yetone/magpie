package cli

import (
	"encoding/csv"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	stats "github.com/yetone/magpie/internal/usage"
)

// holdUsageClock stops the usage clock at at for the test and gives at back,
// for the test to stamp its calls by: midnight then never falls between a
// call and the period it is asked for in.
func holdUsageClock(t *testing.T, at time.Time) time.Time {
	t.Helper()
	old := stats.Clock
	stats.Clock = func() time.Time { return at }
	t.Cleanup(func() { stats.Clock = old })
	return at
}

// midnightUsageClock sets the usage clock to read a tenth of a second before
// midnight the first time and a tenth of a second after it from then on, as
// when midnight falls while magpie usage is worked out.
func midnightUsageClock(t *testing.T, midnight time.Time) {
	t.Helper()
	var read atomic.Bool
	old := stats.Clock
	stats.Clock = func() time.Time {
		if read.Swap(true) {
			return midnight.Add(100 * time.Millisecond)
		}
		return midnight.Add(-100 * time.Millisecond)
	}
	t.Cleanup(func() { stats.Clock = old })
}

// A usage log that is there and can't be read is said so, not "no calls"
// (#11204), after what could be read of it, and the command fails.
func TestUsageSaysLogUnread(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's mode keeps neither its owner on Windows nor root out")
	}
	groupsHome(t)
	stats.Append(stats.Record{Time: time.Now(), Agent: "codex", Provider: "a", Model: "m", Input: 10, Status: 200})
	log := stats.Path()
	if err := os.Chmod(log, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(log, 0o600) })
	for _, args := range [][]string{{"usage", "all"}, {"usage", "--csv", "all"}} {
		var out strings.Builder
		err := usageTo(&out, args)
		if err == nil || !strings.Contains(err.Error(), "usage.jsonl can't be read (permission denied); calls may be missing") {
			t.Errorf("%v: %v", args, err)
		}
		if strings.Contains(out.String(), "no calls") {
			t.Errorf("%v said there were none: %q", args, out.String())
		}
		if out.Len() > 0 {
			// the CSV's header alone is a file of no calls
			t.Errorf("%v printed %q with nothing read", args, out.String())
		}
	}

	// the agents' own calls, read from their session files, are shown, and
	// not that there were none through magpie
	old := stats.LogCalls
	stats.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{{Time: time.Now(), Agent: "codex", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 300}}}
	}
	t.Cleanup(func() { stats.LogCalls = old })
	var own strings.Builder
	if err := usageTo(&own, []string{"usage", "all"}); err == nil || !strings.Contains(own.String(), "gpt-6-luna") || strings.Contains(own.String(), "no calls through magpie") {
		t.Errorf("with calls of the agents' own: %v %q", err, own.String())
	}
	own.Reset()
	if err := usageTo(&own, []string{"usage", "--csv", "all"}); err == nil || !strings.Contains(own.String(), "gpt-6-luna") {
		t.Errorf("the CSV with calls of the agents' own: %v %q", err, own.String())
	}
	stats.LogCalls = old

	if err := os.Chmod(log, 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := usageTo(&out, []string{"usage", "all"}); err != nil || !strings.Contains(out.String(), "Codex") {
		t.Errorf("put right: %v %q", err, out.String())
	}
}

// magpie usage --csv writes the period's requests, newest first, one row
// each, with the model asked for, sent and served.
func TestUsageCSV(t *testing.T) {
	groupsHome(t)
	day := stats.Today.Since(holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)))
	stats.Append(stats.Record{Time: day.Add(time.Second), Agent: "codex", Provider: "a", Model: "m", Requested: "fast", Served: "m-mini", Input: 10, Output: 2, Millis: 700, Status: 200})
	stats.Append(stats.Record{Time: day.Add(2 * time.Second), Agent: "claude", Provider: "b", Model: "gpt-5.5", Requested: "b/gpt-5.5", Millis: 30, Status: 502})
	stats.Append(stats.Record{Time: day.AddDate(0, 0, -3), Agent: "pi", Provider: "a", Model: "m", Input: 1, Status: 200})
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "--csv", "today"}); err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || strings.Join(recs[0], ",") != strings.Join(stats.CSVHeader, ",") {
		t.Fatalf("%q", recs)
	}
	col := func(row []string, name string) string {
		for i, h := range recs[0] {
			if h == name {
				return row[i]
			}
		}
		t.Fatalf("no column %s", name)
		return ""
	}
	if r := recs[1]; col(r, "agent") != "claude" || col(r, "status") != "502" || col(r, "error") != "true" || col(r, "requested_model") != "b/gpt-5.5" {
		t.Errorf("newest %q", r)
	}
	if r := recs[2]; col(r, "requested_model") != "fast" || col(r, "model") != "m" || col(r, "served_model") != "m-mini" || col(r, "swapped") != "true" ||
		col(r, "input_tokens") != "10" || col(r, "output_tokens") != "2" || col(r, "duration_ms") != "700" || col(r, "error") != "false" {
		t.Errorf("swapped %q", r)
	}
	b.Reset()
	if err := usageTo(&b, []string{"usage", "all", "--csv"}); err != nil || strings.Count(b.String(), "\n") != 4 {
		t.Fatalf("all: %v %q", err, b.String())
	}
	if err := usageTo(&b, []string{"usage", "--csv", "today", "extra"}); err == nil {
		t.Fatal("took an extra argument")
	}
}

// magpie usage --csv --provider <id> writes only that provider's calls
// (lzyleo on Discord), as --provider=<id> does, beside --account too; a
// --provider without a value is turned away.
func TestUsageCSVByProvider(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	stats.Append(stats.Record{Time: now.Add(-time.Hour), Agent: "codex", Provider: "a", ProviderAccount: "me@x", Model: "m", Input: 10, Status: 200})
	stats.Append(stats.Record{Time: now.Add(-2 * time.Hour), Agent: "codex", Provider: "b", ProviderAccount: "me@x", Model: "m", Input: 10, Status: 200})
	stats.Append(stats.Record{Time: now.Add(-3 * time.Hour), Agent: "claude", Provider: "a", ProviderAccount: "other@x", Model: "m", Input: 10, Status: 200})
	rows := func(args ...string) [][]string {
		t.Helper()
		var b strings.Builder
		if err := usageTo(&b, append([]string{"usage"}, args...)); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		recs, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return recs[1:]
	}
	// magpie itself lets it through to usage (strayFlag)
	for _, args := range [][]string{{"usage", "--csv", "--provider", "a"}, {"usage", "--csv", "--provider=a"}} {
		if f := strayFlag(args); f != "" {
			t.Fatalf("%q: magpie turns %s away before usage reads it", args, f)
		}
	}
	prov := slices.Index(stats.CSVHeader, "provider")
	for _, args := range [][]string{{"--csv", "--provider", "a", "--days", "1"}, {"--provider=a", "--csv", "today"}} {
		got := rows(args...)
		if len(got) != 2 || got[0][prov] != "a" || got[1][prov] != "a" {
			t.Fatalf("%q gave %q, want provider a's two calls", args, got)
		}
	}
	if got := rows("--csv", "--provider", "a", "--account", "me@x", "today"); len(got) != 1 {
		t.Fatalf("provider a and me@x gave %q, want one call", got)
	}
	if got := rows("--csv", "--provider", "nobody", "today"); len(got) != 0 {
		t.Fatalf("a provider with no calls gave %q", got)
	}
	for _, args := range [][]string{{"--csv", "--provider"}, {"--csv", "--provider="}, {"--csv", "--provider", "--days", "1"}} {
		var b strings.Builder
		if err := usageTo(&b, append([]string{"usage"}, args...)); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
}

func TestUsageProviderKeys(t *testing.T) {
	groupsHome(t)
	id := provider.KeyID("fixture-provider-secret")
	stats.Append(stats.Record{Provider: "relay", Model: "m", ProviderKeyID: id, ProviderKeyName: "Team", Input: 30, Status: 200})
	out, err := said(t, func() error { return usageCmd([]string{"usage", "all"}) })
	if err != nil || !strings.Contains(out, "upstream provider keys") || !strings.Contains(out, "relay / Team") || strings.Contains(out, "fixture-provider-secret") {
		t.Fatal(out, err)
	}
	var csv strings.Builder
	if err := usageTo(&csv, []string{"usage", "--csv", "all"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(csv.String(), "provider_key_id,provider_key_name") || !strings.Contains(csv.String(), id+",Team") || strings.Contains(csv.String(), "fixture-provider-secret") {
		t.Fatal(csv.String())
	}
}

// magpie usage shows, beside the gateway's calls, those the agents made on
// their own, read from their session files, as the window's Usage page
// does (Kumo31 on Discord: Codex used outside magpie wasn't in it).
func TestUsageShowsCallsNotThroughMagpie(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	stats.Append(stats.Record{Time: now.Add(-time.Minute), Agent: "claude", Provider: "relay", Model: "m", Input: 5, Status: 200})
	old := stats.LogCalls
	stats.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{{Time: now.Add(-2 * time.Minute), Agent: "codex", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 300}}}
	}
	t.Cleanup(func() { stats.LogCalls = old })
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "today"}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	gw, own, ok := strings.Cut(out, "not through magpie")
	if !ok || !strings.Contains(gw, "relay/m") || strings.Contains(gw, "gpt-6-luna") || !strings.Contains(own, "gpt-6-luna") || !strings.Contains(own, "1.5K") {
		t.Fatal(out)
	}

	// a call of the agents' own from before this month shows under all
	stats.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{{Time: now.AddDate(0, 0, -40), Agent: "codex", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 7}}}
	}
	b.Reset()
	if err := usageTo(&b, []string{"usage", "all"}); err != nil || !strings.Contains(b.String(), "not through magpie") || !strings.Contains(b.String(), "gpt-6-luna") {
		t.Fatal(b.String(), err)
	}
}

// magpie usage asked as midnight falls shows the calls through magpie and
// those not through it of one day, the day it was asked on. Asked apart,
// the calls not through magpie were the next day's, none yet, and left out.
func TestUsageAskedAtMidnight(t *testing.T) {
	groupsHome(t)
	midnight := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)
	stats.Append(stats.Record{Time: midnight.Add(-time.Minute), Agent: "claude", Provider: "relay", Model: "m", Input: 5, Status: 200})
	old := stats.LogCalls
	stats.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{{Time: midnight.Add(-2 * time.Minute), Agent: "codex", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 300}}}
	}
	t.Cleanup(func() { stats.LogCalls = old })
	midnightUsageClock(t, midnight)
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "today"}); err != nil {
		t.Fatal(err)
	}
	gw, own, ok := strings.Cut(b.String(), "not through magpie")
	if !ok || !strings.Contains(gw, "relay/m") || !strings.Contains(own, "gpt-6-luna") {
		t.Fatal(b.String())
	}
}

// magpie usage's headline says how many calls its cost leaves out for
// having no known price, beside the sum, not only a "+" after it (#1856):
// a Kimi K3 Auto that nobody prices is never read as costing nothing.
func TestUsageSaysCallsUnpriced(t *testing.T) {
	groupsHome(t)
	day := stats.Today.Since(holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)))
	if err := provider.SetModelPrice("a/m", &catalog.Price{Input: 1, Output: 2}); err != nil {
		t.Fatal(err)
	}
	stats.Append(stats.Record{Time: day.Add(time.Second), Agent: "codex", Provider: "a", Model: "m", Input: 1000, Output: 100, Status: 200})
	for i := range 2 {
		stats.Append(stats.Record{Time: day.Add(time.Duration(2+i) * time.Second), Agent: "codex", Provider: "a", Model: "only-a", Input: 1000, Output: 100, Status: 200})
	}
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "today"}); err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(b.String(), "\n")
	if !strings.Contains(head, "≈$0.001+") || !strings.Contains(head, "(2 calls unpriced)") {
		t.Fatalf("headline %q", head)
	}
}

// magpie usage says what the requests cost in their plans' credits where
// the replies said (WorkBuddy's usage.credit, #2512): in the summary, and
// on each agent's, model's and session's row of them; nothing where none did.
func TestUsageSaysCredits(t *testing.T) {
	groupsHome(t)
	day := stats.Today.Since(holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)))
	c := 0.35
	for i := 0; i < 2; i++ {
		stats.Append(stats.Record{Time: day.Add(time.Duration(i+1) * time.Second), Agent: "codex", Session: "s1", Provider: "workbuddy-ai", Model: "gemini-3.5-flash", Input: 10, Output: 2, Status: 200, Credits: &c})
	}
	stats.Append(stats.Record{Time: day.Add(5 * time.Second), Agent: "pi", Session: "s2", Provider: "a", Model: "m", Input: 1, Output: 1, Status: 200})
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "today"}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if n := strings.Count(out, "0.7 credits"); n < 4 { // the summary, the agent, the model and the session
		t.Fatalf("0.7 credits said %d times:\n%s", n, out)
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "pi") && strings.Contains(l, "credits") {
			t.Fatalf("a row with no credits said says some: %q", l)
		}
	}
}

// magpie usage says how fast the replies wrote as the app's Usage page
// and the TUI do (ledGroupSpeed): a measured speed with how many timed
// replies it is of, a floor of those read from session files with "≥" and
// how many they are, the one of more replies first; on the totals and on
// the agent's and the model's rows.
func TestUsageSaysTokensASecond(t *testing.T) {
	groupsHome(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	// 500 tokens 1 s to the first and 5 s in all: 125 a second after it
	stats.Append(stats.Record{Time: now.Add(-time.Minute), Agent: "claude", Provider: "relay", Model: "m", Input: 50, Output: 500, TTFT: 1000, Millis: 5000, Status: 200})
	old := stats.LogCalls
	stats.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{
			{Time: now.Add(-5 * time.Minute), Agent: "claude", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 600}, TTFT: 1000, Millis: 4000},
			{Time: now.Add(-4 * time.Minute), Agent: "claude", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1300, Output: 2000}, Millis: 20000},
			{Time: now.Add(-3 * time.Minute), Agent: "claude", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1400, Output: 2000}, Millis: 20000},
		}
	}
	t.Cleanup(func() { stats.LogCalls = old })
	var b strings.Builder
	if err := usageTo(&b, []string{"usage", "today"}); err != nil {
		t.Fatal(err)
	}
	gw, own, ok := strings.Cut(b.String(), "not through magpie")
	if !ok {
		t.Fatal(b.String())
	}
	if n := strings.Count(gw, "ttft 1.0 s · 125 tok/s · 1 timed reply"); n < 3 { // the totals, the agent, the model (and the session)
		t.Errorf("the gateway's calls say 125 tok/s %d times:\n%s", n, gw)
	}
	floorFirst := regexp.MustCompile(`ttft 1.0 s · ≥\d+ tok/s · 2 replies; 200 tok/s · 1 timed reply`)
	if n := len(floorFirst.FindAllString(own, -1)); n < 3 {
		t.Errorf("the agents' own calls say floor then speed %d times:\n%s", n, own)
	}
}
