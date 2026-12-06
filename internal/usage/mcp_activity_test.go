package usage

import (
	"testing"
	"time"
)

// The owner (11-27): the MCP page counts each server's calls, and its
// activity view shows how each server and tool is doing: calls, failures,
// how long they took, when, and what the last failure said. A model
// request and a probe are not MCP calls, a call before the period counts
// for the comparison alone, and the router's server__tool reads as the
// server's own tool name.
func TestMCPActivity(t *testing.T) {
	reportedHome(t)
	for _, zone := range []string{"UTC", "Asia/Shanghai", "America/Los_Angeles"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		// the same calls, read at a fixed now in each zone: fresh files a zone
		reportedHome(t)
		now := time.Date(2026, 11, 3, 15, 30, 0, 0, loc) // the day after LA's clock change
		call := func(ago time.Duration, server, tool, agent string, ms int64, failed string) {
			Append(Record{Time: now.Add(-ago), Agent: agent, Operation: "execute_tool", Requested: tool, Host: server,
				Millis: ms, Error: failed, Endpoint: "/mcp/magpie/hub/claude", Kind: KindMCP, Source: SourceMCP})
		}
		call(time.Minute, "github", "github__create_issue", "claude", 100, "")
		call(2*time.Minute, "github", "github__create_issue", "claude", 300, "")
		call(3*time.Minute, "github", "github__list_issues", "codex", 50, "")
		call(2*time.Hour, "github", "github__create_issue", "codex", 900, "it didn't answer")
		call(3*time.Hour, "github", "github__create_issue", "claude", 700, "it didn't answer")
		call(4*time.Hour, "github", "github__list_issues", "claude", 20, "401 bad token")
		call(26*time.Hour, "magpie-image", "generate_image", "claude", 9000, "")
		call(8*24*time.Hour, "github", "github__create_issue", "claude", 100, "") // last week
		call(9*24*time.Hour, "github", "github__create_issue", "claude", 100, "gone")
		// neither is a tool call
		Append(Record{Time: now.Add(-time.Minute), Agent: "claude", Provider: "openai", Model: "gpt-5", Requested: "gpt-5", Status: 200, Millis: 10})
		Append(Record{Time: now.Add(-time.Minute), Agent: "magpie", Provider: "openai", Model: "gpt-5", Source: SourceProbe, Kind: "test"})
		// after now: not in the period
		call(-time.Hour, "github", "github__create_issue", "claude", 1, "")

		a := MCPActivityOf("7d", now)
		if a.Period != "7d" || a.Bucket != "day" || len(a.Starts) != 7 || a.Calls != 7 || a.Failed != 3 || a.PrevCalls != 2 || a.PrevFailed != 1 {
			t.Fatalf("%s: week %+v", zone, a)
		}
		if a.Starts[6] != time.Date(2026, 11, 3, 0, 0, 0, 0, loc) || a.Starts[0] != time.Date(2026, 10, 28, 0, 0, 0, 0, loc) {
			t.Fatalf("%s: starts %v", zone, a.Starts)
		}
		// 20 50 100 300 700 900 9000
		if a.P50 != 300 || a.P95 != 9000 {
			t.Fatalf("%s: p50 %d p95 %d", zone, a.P50, a.P95)
		}
		if len(a.Servers) != 2 || a.Servers[0].Name != "github" || a.Servers[0].Calls != 6 || a.Servers[0].Failed != 3 || a.Servers[1].Name != "magpie-image" {
			t.Fatalf("%s: servers %+v", zone, a.Servers)
		}
		gh := a.Servers[0]
		if len(gh.Tools) != 2 || gh.Tools[0].Name != "create_issue" || gh.Tools[0].Calls != 4 || gh.Tools[0].Failed != 2 ||
			gh.Tools[0].LastError != "it didn't answer" || !gh.Tools[0].LastErrorAt.Equal(now.Add(-2*time.Hour)) || gh.Tools[1].Name != "list_issues" || gh.Tools[1].LastError != "401 bad token" {
			t.Fatalf("%s: tools %+v", zone, gh.Tools)
		}
		// 100 300 700 900
		if gh.Tools[0].P50 != 300 || gh.Tools[0].P95 != 900 || !gh.Last.Equal(now.Add(-time.Minute)) {
			t.Fatalf("%s: create_issue %+v", zone, gh.Tools[0])
		}
		// today's bucket holds the six in the last four hours (15:30 local)
		if gh.Series[6] != 6 || gh.FailedSeries[6] != 3 || a.Servers[1].Series[5] != 1 || sum(a.Series) != 7 {
			t.Fatalf("%s: series %v %v %v", zone, gh.Series, gh.FailedSeries, a.Servers[1].Series)
		}
		if len(a.Agents) != 2 || a.Agents[0].Agent != "claude" || a.Agents[0].Calls != 5 || a.Agents[0].Failed != 2 || a.Agents[1].Failed != 1 {
			t.Fatalf("%s: agents %+v", zone, a.Agents)
		}
		// one line a tool and message, its calls the newest first; the
		// one failed last first
		f := a.Failures
		if len(f) != 2 || f[0].Tool != "create_issue" || f[0].Server != "github" || f[0].Error != "it didn't answer" || f[0].Count != 2 ||
			!f[0].Last.Equal(now.Add(-2*time.Hour)) || len(f[0].Calls) != 2 || f[0].Calls[0].Agent != "codex" || f[0].Calls[0].Millis != 900 ||
			f[0].Calls[1].Agent != "claude" || !f[0].Calls[1].Time.Equal(now.Add(-3*time.Hour)) ||
			f[1].Tool != "list_issues" || f[1].Error != "401 bad token" || f[1].Count != 1 {
			t.Fatalf("%s: failures %+v", zone, f)
		}

		d := MCPActivityOf("24h", now)
		if d.Bucket != "hour" || len(d.Starts) != 24 || d.Calls != 6 || d.PrevCalls != 1 || !d.Until.Equal(time.Date(2026, 11, 3, 16, 0, 0, 0, loc)) {
			t.Fatalf("%s: day %+v", zone, d)
		}
		if d.Series[23] != 3 || d.Series[21] != 1 || d.FailedSeries[21] != 1 || d.FailedSeries[20] != 1 || d.FailedSeries[19] != 1 {
			t.Fatalf("%s: hours %v", zone, d.Series)
		}
		if m := MCPActivityOf("30d", now); len(m.Starts) != 30 || m.Calls != 9 || m.Failed != 4 {
			t.Fatalf("%s: month %+v", zone, m.MCPStats)
		}
		if x := MCPActivityOf("nonsense", now); x.Period != "7d" {
			t.Fatalf("%s: unknown period read as %q", zone, x.Period)
		}
	}
}

// With no call, every list is empty, not null, for the page to read.
func TestMCPActivityEmpty(t *testing.T) {
	reportedHome(t)
	a := MCPActivityOf("24h", time.Now())
	if a.Calls != 0 || a.Servers == nil || a.Agents == nil || a.Failures == nil || len(a.Series) != 24 {
		t.Fatalf("%+v", a)
	}
}

// A failure is a line a tool and message: the same tool failing two ways
// is two lines, one message met ten times is one line counting ten and
// keeping its last eight calls, and the list keeps the twenty failed last.
func TestMCPFailuresByMessage(t *testing.T) {
	reportedHome(t)
	now := time.Date(2026, 11, 3, 15, 30, 0, 0, time.UTC)
	fail := func(ago time.Duration, tool, msg string) {
		Append(Record{Time: now.Add(-ago), Agent: "claude", Operation: "execute_tool", Requested: "github__" + tool, Host: "github",
			Millis: int64(ago / time.Minute), Error: msg, Kind: KindMCP, Source: SourceMCP})
	}
	for i := range 10 {
		fail(time.Duration(i+1)*time.Minute, "create_issue", "422 title is too long")
	}
	fail(30*time.Minute, "create_issue", "401 bad token")
	for i := range 25 {
		fail(time.Duration(i+2)*time.Hour, "tool"+string(rune('a'+i)), "busy")
	}
	f := MCPActivityOf("7d", now).Failures
	if len(f) != mcpFailuresKept {
		t.Fatalf("%d failures kept, want %d", len(f), mcpFailuresKept)
	}
	if f[0].Error != "422 title is too long" || f[0].Count != 10 || len(f[0].Calls) != mcpFailedCallsKept || f[0].Calls[0].Millis != 1 || f[0].Calls[7].Millis != 8 {
		t.Fatalf("first %+v", f[0])
	}
	if f[1].Tool != "create_issue" || f[1].Error != "401 bad token" || f[1].Count != 1 {
		t.Fatalf("second %+v", f[1])
	}
	if last := f[len(f)-1]; last.Tool != "toolr" {
		t.Fatalf("last kept %+v, want the 18th failed last", last)
	}
}

func TestMCPToolName(t *testing.T) {
	for _, c := range [][3]string{
		{"github", "github__create_issue", "create_issue"},
		{"my server", "my-server__run", "run"},
		{"magpie-image", "generate_image", "generate_image"},
		{"github", "github__", "github__"},
		{"", "x__y", "x__y"},
	} {
		if got := mcpToolName(c[0], c[1]); got != c[2] {
			t.Errorf("mcpToolName(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func sum(xs []int) (n int) {
	for _, x := range xs {
		n += x
	}
	return n
}
