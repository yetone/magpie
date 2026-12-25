package usage

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"testing"
	"time"
)

// The page of the sessions under a label is the page of a filter that
// keeps the same calls: with every session picked it is the whole page,
// under every filter, and with one it is that one's calls alone. A tool
// call magpie ran for a session is listed and counted in no total, and a
// call that names no session is of no label.
func TestPageOfSessions(t *testing.T) {
	now, _, _, _ := pageHistory(t)
	Append(Record{Time: now.Add(-30 * time.Minute), Agent: "claude", Model: "github__create_issue", Requested: "github__create_issue", Session: "e",
		Host: "github", Millis: 40, Endpoint: "/mcp/magpie/hub/claude", Kind: KindMCP, Source: SourceMCP})
	Append(Record{Time: now.Add(-20 * time.Minute), Agent: "codex", Provider: "openai", Model: "m", Input: 7, Output: 1, Status: 429, Session: "e"})
	every := func(string, string) bool { return true }
	// costs are added in another order: the same to a billionth
	cents := regexp.MustCompile(`\d+\.\d{7,}(e-\d+)?`)
	text := func(p RequestPage) string {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return cents.ReplaceAllStringFunc(string(b), func(n string) string {
			v, _ := strconv.ParseFloat(n, 64)
			return strconv.FormatFloat(math.Round(v*1e9)/1e9, 'f', -1, 64)
		})
	}
	for _, f := range []Filter{{}, {Agent: "codex"}, {Model: "none"}, {Purpose: PurposeOf(KindMCP)}, {Day: now.AddDate(0, 0, -5).Format(time.DateOnly)}} {
		for _, p := range []Period{All, "30d", heatmapPeriod} {
			want, got := QueryPage(p, f, 1, 2), pageOfSessions(p, f, 1, 2, every)
			if p == heatmapPeriod {
				want, got = RequestPage{Heat: want.Heat}, RequestPage{Heat: got.Heat}
			}
			if g, w := text(got), text(want); g != w {
				i := 0
				for i < min(len(g), len(w)) && g[i] == w[i] {
					i++
				}
				from := max(i-160, 0)
				t.Errorf("%s %+v: every session picked\n%s\nthe page\n%s", p, f, g[from:min(i+120, len(g))], w[from:min(i+120, len(w))])
			}
		}
	}
	one, err := PageOfSessions(context.Background(), All, Filter{}, 0, 100, func(agent, s string) bool { return s == "e" })
	if err != nil {
		t.Fatal(err)
	}
	if one.Total != 3 || len(one.Rows) != 3 || one.Sum.Calls != 2 || one.Sum.Errors != 1 || one.Sum.Input != 111 {
		t.Errorf("one session picked: %d rows, %+v", one.Total, one.Sum)
	}
	if n := len(RowsOfSessions(LedgerOf(All, Filter{}).Rows, func(_, s string) bool { return s == "a" })); n != 1 {
		t.Errorf("one session's rows for a CSV: %d", n)
	}
	Append(Record{Time: now.Add(-10 * time.Minute), Agent: "codex", Provider: "openai", Model: "m", Input: 9, Output: 1, Status: 200})
	if p := pageOfSessions(All, Filter{}, 0, 100, every); p.Sum.Calls != 6 {
		t.Errorf("a call of no session is under a label: %+v", p.Sum)
	}
}
