package usage

import (
	"fmt"
	"maps"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func TestProviderLastUsed(t *testing.T) {
	t.Setenv("MAGPIE_HOME", t.TempDir())
	t1 := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	Append(Record{Time: t1, Provider: "cursor", Model: "m1", Input: 10, Output: 5})
	Append(Record{Time: t2, Provider: "cursor", Model: "m1", Input: 10, Output: 5})
	Append(Record{Time: t3, Provider: "cursor", Model: "m1", Rejected: true})
	Append(Record{Time: t1, Provider: "kiro", Model: "m2", Input: 10, Output: 5})
	Append(Record{Time: t3, Provider: "grok", Model: "m3", HandedOn: true})

	got, ok := ProviderLastUsed()
	if !ok {
		t.Fatal("the log read as unknown")
	}
	if !got["cursor"].Equal(t2) {
		t.Fatalf("cursor last = %v, want %v (rejected call must not count)", got["cursor"], t2)
	}
	if !got["kiro"].Equal(t1) {
		t.Fatalf("kiro last = %v, want %v", got["kiro"], t1)
	}
	if !got["grok"].IsZero() {
		t.Fatalf("grok last = %v, want zero (TriedOnly must not count)", got["grok"])
	}
}

// A usage log that is there but can't be read is unknown, never "no
// calls": the Plugins page would offer every old plugin as unused
// (gandli on X). A log not written yet has no calls, and is known.
func TestProviderLastUsedUnreadLogIsUnknown(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's read can't be refused here by its mode")
	}
	pageHome(t)
	if m, ok := ProviderLastUsed(); !ok || len(m) != 0 {
		t.Fatalf("no log yet: %v, %v; want none, known", m, ok)
	}
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	writeFoldLog(t, now, 50)
	if err := os.Chmod(Path(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(Path(), 0o600) })
	if m, ok := ProviderLastUsed(); ok {
		t.Fatalf("an unreadable log answered %v as known", m)
	}
	// the Library's servers read the same log (ServerLastUsed)
	if m, ok := ServerLastUsed(); ok {
		t.Fatalf("an unreadable log answered servers %v as known", m)
	}
}

// The newest call of each provider, walked on from the log's full blocks
// walked before, is the one walked afresh: as calls come in over a
// block's edge, and when the log is written over. The Plugins page asks
// on its 15 s poll, and walking a whole log again for one new call was
// the cost.
func TestProviderLastUsedCountedOnIsAfresh(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	writeFoldLog(t, now, 3*logBlockRows+100)
	check := func(step string) {
		t.Helper()
		got, ok := ProviderLastUsed()
		want := map[string]time.Time{}
		foldLast(readLogSnapshot().blocks, provider.UsageRenames(), want)
		if !ok || len(got) == 0 || !maps.EqualFunc(got, want, time.Time.Equal) {
			t.Fatalf("%s: walked on %v (%v), afresh %v", step, got, ok, want)
		}
	}
	check("first")
	before := lastFolds
	for i := 0; i < logBlockRows+50; i++ {
		r := foldRecord(now, i)
		r.Time = now.Add(time.Duration(i) * time.Second)
		if i%2 == 0 {
			r.Provider = "late"
		}
		Append(r)
		if i == 0 || i == 600 {
			check(fmt.Sprint("appended ", i+1))
		}
	}
	check("appended a block")
	if lastFolds-before < 2 {
		t.Fatalf("only %d answers walked on from the blocks walked before", lastFolds-before)
	}
	writeFoldLog(t, now, 2*logBlockRows+7)
	check("written over")
}

// Each MCP server's newest call through magpie, a failed one too, by the
// server's name; a gateway call or a server's row with no name is none.
// An unread log is unknown, as ProviderLastUsed's (the Library's 30-day
// offer, gandli on X), and an answer walked on from the probes' full
// blocks is the one walked afresh.
func TestServerLastUsed(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's read can't be refused here by its mode")
	}
	pageHome(t)
	if m, ok := ServerLastUsed(); !ok || len(m) != 0 {
		t.Fatalf("no log yet: %v, %v; want none, known", m, ok)
	}
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	tool := func(at time.Time, host, fail string) {
		Append(Record{Time: at, Agent: "claude", Operation: "execute_tool", Requested: host + "__x", Host: host,
			Error: fail, Endpoint: "/mcp/magpie/hub/claude", Kind: KindMCP, Source: SourceMCP})
	}
	t1, t2 := now.Add(-40*24*time.Hour), now.Add(-2*time.Hour)
	tool(t1, "github", "")
	tool(t2, "github", "it didn't answer")
	tool(t1, "linear", "")
	tool(t2, "", "")
	Append(Record{Time: t2, Provider: "linear", Model: "m", Input: 1, Output: 1})
	got, ok := ServerLastUsed()
	if !ok || len(got) != 2 || !got["github"].Equal(t2) || !got["linear"].Equal(t1) {
		t.Fatalf("got %v (%v), want github at %v and linear at %v", got, ok, t2, t1)
	}

	check := func(step string) {
		t.Helper()
		got, ok := ServerLastUsed()
		want := map[string]time.Time{}
		foldServerLast(readLogSnapshot().probes, provider.UsageRenames(), want)
		if !ok || len(got) == 0 || !maps.EqualFunc(got, want, time.Time.Equal) {
			t.Fatalf("%s: walked on %v (%v), afresh %v", step, got, ok, want)
		}
	}
	before := lastFolds
	for i := 0; i < 3*logBlockRows; i++ {
		tool(now.Add(time.Duration(i)*time.Second), fmt.Sprint("s", i%7), "")
		if i == logBlockRows+10 || i == 2*logBlockRows+10 {
			check(fmt.Sprint("appended ", i+1))
		}
	}
	check("appended three blocks")
	if lastFolds-before < 2 {
		t.Fatalf("only %d answers walked on from the blocks walked before", lastFolds-before)
	}
}
