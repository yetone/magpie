package usage

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/yetone/magpie/internal/sqlitedb"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// CC Switch's tables as its schema makes them (cc-switch
// src-tauri/src/database/schema.rs, SCHEMA_VERSION 31): the providers,
// the calls and the days the calls older than 30 days are summed into.
const (
	ccsProvidersTable = `CREATE TABLE IF NOT EXISTS providers (
                id TEXT NOT NULL,
                app_type TEXT NOT NULL,
                name TEXT NOT NULL,
                settings_config TEXT NOT NULL,
                website_url TEXT,
                category TEXT,
                created_at INTEGER,
                sort_index INTEGER,
                notes TEXT,
                icon TEXT,
                icon_color TEXT,
                meta TEXT NOT NULL DEFAULT '{}',
                is_current BOOLEAN NOT NULL DEFAULT 0,
                in_failover_queue BOOLEAN NOT NULL DEFAULT 0,
                PRIMARY KEY (id, app_type)
            )`
	ccsLogsTable = `CREATE TABLE IF NOT EXISTS proxy_request_logs (
            request_id TEXT PRIMARY KEY, provider_id TEXT NOT NULL, app_type TEXT NOT NULL, model TEXT NOT NULL,
            request_model TEXT,
            pricing_model TEXT,
            reasoning_effort TEXT,
            pricing_tier TEXT,
            input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
            cache_read_tokens INTEGER NOT NULL DEFAULT 0, cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
            input_token_semantics INTEGER NOT NULL DEFAULT 0,
            input_cost_usd TEXT NOT NULL DEFAULT '0', output_cost_usd TEXT NOT NULL DEFAULT '0',
            cache_read_cost_usd TEXT NOT NULL DEFAULT '0', cache_creation_cost_usd TEXT NOT NULL DEFAULT '0',
            total_cost_usd TEXT NOT NULL DEFAULT '0', latency_ms INTEGER NOT NULL, first_token_ms INTEGER,
            duration_ms INTEGER, status_code INTEGER NOT NULL, error_message TEXT, session_id TEXT,
            provider_type TEXT, is_streaming INTEGER NOT NULL DEFAULT 0,
            cost_multiplier TEXT NOT NULL DEFAULT '1.0', created_at INTEGER NOT NULL,
            data_source TEXT NOT NULL DEFAULT 'proxy'
        )`
	ccsDaysTable = `CREATE TABLE IF NOT EXISTS usage_daily_rollups (
                date TEXT NOT NULL,
                app_type TEXT NOT NULL,
                provider_id TEXT NOT NULL,
                model TEXT NOT NULL,
                request_model TEXT NOT NULL DEFAULT '',
                pricing_model TEXT NOT NULL DEFAULT '',
                request_count INTEGER NOT NULL DEFAULT 0,
                success_count INTEGER NOT NULL DEFAULT 0,
                input_tokens INTEGER NOT NULL DEFAULT 0,
                output_tokens INTEGER NOT NULL DEFAULT 0,
                cache_read_tokens INTEGER NOT NULL DEFAULT 0,
                cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
                input_token_semantics INTEGER NOT NULL DEFAULT 0,
                total_cost_usd TEXT NOT NULL DEFAULT '0',
                avg_latency_ms INTEGER NOT NULL DEFAULT 0,
                PRIMARY KEY (date, app_type, provider_id, model, request_model, pricing_model)
            )`
	// the tables of a database an older CC Switch made, before the
	// columns its later migrations add (schema.rs, migrate_v1_to_v2 and
	// migrate_v5_to_v6)
	ccsLogsTableV2 = `CREATE TABLE IF NOT EXISTS proxy_request_logs (
            request_id TEXT PRIMARY KEY, provider_id TEXT NOT NULL, app_type TEXT NOT NULL, model TEXT NOT NULL,
            input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
            cache_read_tokens INTEGER NOT NULL DEFAULT 0, cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
            input_cost_usd TEXT NOT NULL DEFAULT '0', output_cost_usd TEXT NOT NULL DEFAULT '0',
            cache_read_cost_usd TEXT NOT NULL DEFAULT '0', cache_creation_cost_usd TEXT NOT NULL DEFAULT '0',
            total_cost_usd TEXT NOT NULL DEFAULT '0', latency_ms INTEGER NOT NULL, first_token_ms INTEGER,
            duration_ms INTEGER, status_code INTEGER NOT NULL, error_message TEXT, session_id TEXT,
            provider_type TEXT, is_streaming INTEGER NOT NULL DEFAULT 0,
            cost_multiplier TEXT NOT NULL DEFAULT '1.0', created_at INTEGER NOT NULL
        )`
	ccsDaysTableV6 = `CREATE TABLE IF NOT EXISTS usage_daily_rollups (
                date TEXT NOT NULL,
                app_type TEXT NOT NULL,
                provider_id TEXT NOT NULL,
                model TEXT NOT NULL,
                request_count INTEGER NOT NULL DEFAULT 0,
                success_count INTEGER NOT NULL DEFAULT 0,
                input_tokens INTEGER NOT NULL DEFAULT 0,
                output_tokens INTEGER NOT NULL DEFAULT 0,
                cache_read_tokens INTEGER NOT NULL DEFAULT 0,
                cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
                total_cost_usd TEXT NOT NULL DEFAULT '0',
                avg_latency_ms INTEGER NOT NULL DEFAULT 0,
                PRIMARY KEY (date, app_type, provider_id, model)
            )`
)

// ccsHome is a sandbox HOME with a CC Switch database of tables, its
// clock at now and the agents' session files' calls those of *logs.
func ccsHome(t *testing.T, now *time.Time, logs *[]sessions.Call, tables ...string) string {
	t.Helper()
	settleHome(t)
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, ".cc-switch", "cc-switch.db")
	was := ccsIO
	t.Cleanup(func() { ccsIO = was })
	ccsIO.db = func() string { return path }
	ccsIO.now = func() time.Time { return *now }
	wasLogs := LogCalls
	t.Cleanup(func() { LogCalls = wasLogs })
	LogCalls = func(since time.Time) []sessions.Call {
		var out []sessions.Call
		for _, c := range *logs {
			if !c.Time.Before(since) {
				out = append(out, c)
			}
		}
		return out
	}
	if len(tables) > 0 {
		os.MkdirAll(filepath.Dir(path), 0o755)
		ccsExec(t, path, tables...)
	}
	return path
}

// ccsExec runs stmts on the database at path, as CC Switch writes it,
// and closes it again.
func ccsExec(t *testing.T, path string, stmts ...string) {
	t.Helper()
	p := filepath.ToSlash(path)
	if len(p) >= 2 && p[1] == ':' { // C:/… is a path of file:///C:/…, not a host
		p = "/" + p
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: p}).String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%v\n%s", err, s)
		}
	}
}

// ccsRow is a proxy_request_logs insert of the columns every schema has,
// and of more when given: data_source and input_token_semantics.
func ccsRow(id, provider, app, model string, in, out, cr, cw int, cost string, status int, at time.Time, more ...string) string {
	cols, vals := "", ""
	for i := 0; i+1 < len(more); i += 2 {
		cols += ", " + more[i]
		vals += ", " + more[i+1]
	}
	return fmt.Sprintf(`INSERT INTO proxy_request_logs (request_id, provider_id, app_type, model, input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, total_cost_usd, latency_ms, first_token_ms, status_code, session_id, created_at%s)
		VALUES ('%s', '%s', '%s', '%s', %d, %d, %d, %d, '%s', 1500, 400, %d, 'sess-%s', %d%s)`,
		cols, id, provider, app, model, in, out, cr, cw, cost, status, id, at.Unix(), vals)
}

// ccsWritten are the calls written from CC Switch, by rid.
func ccsWritten(t *testing.T) map[string]Record {
	t.Helper()
	out := map[string]Record{}
	for _, r := range Load(time.Time{}) {
		if r.Provider != CCSwitchProvider {
			continue
		}
		if r.Source != SourceReported {
			t.Fatalf("%s written as %q, not reported", r.RequestID, r.Source)
		}
		if _, ok := out[r.RequestID]; ok {
			t.Fatalf("%s written twice", r.RequestID)
		}
		out[r.RequestID] = r
	}
	return out
}

func ccsRIDs(m map[string]Record) []string {
	var out []string
	for rid := range m {
		out = append(out, rid)
	}
	slices.Sort(out)
	return out
}

func ccsRead(t *testing.T) {
	t.Helper()
	if err := ReadCCSwitch(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The calls CC Switch recorded (huige545 on X, moving from CC Switch) are
// counted on the Usage page as reported calls of CC Switch, by the agent,
// at CC Switch's cost, each once: not the ones magpie counts already
// (which a Claude Code session file it reads records, which its gateway
// served, which another computer's gateway did), not CC Switch's session
// row of a call its proxy logged too, not a failed one, and not again on
// a reading again, after a restart, or with what was read lost.
func TestCCSwitchCallsCountedOnce(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	var logs []sessions.Call
	path := ccsHome(t, &now, &logs, ccsProvidersTable, ccsLogsTable, ccsDaysTable,
		`INSERT INTO providers (id, app_type, name, settings_config) VALUES ('p-glm', 'claude', 'Zhipu GLM', '{"env":{"ANTHROPIC_AUTH_TOKEN":"sk-secret"}}')`,
		`INSERT INTO providers (id, app_type, name, settings_config) VALUES ('p-relay', 'codex', 'My Relay', '{}')`)
	at := now.Add(-3 * time.Hour)
	ccsExec(t, path,
		// in Claude Code's session file too, 40s later
		ccsRow("in-session", "p-glm", "claude", "glm-5.1", 120, 800, 30000, 2000, "0.031", 200, at),
		// its proxy's row, and the same call read from the session file
		ccsRow("proxied", "p-glm", "claude", "glm-5.1", 50, 60, 70, 0, "0.002", 200, at.Add(10*time.Minute)),
		ccsRow("proxied-session", "p-glm", "claude", "glm-5.1", 50, 60, 70, 0, "0.002", 200, at.Add(12*time.Minute), "data_source", "'session_log'"),
		// Codex's input counts its cache (input_token_semantics 1): served
		// through magpie's gateway as 1000 fresh and 4000 cached
		ccsRow("via-magpie", "p-relay", "codex", "gpt-5.5", 5000, 300, 4000, 0, "0.01", 200, at.Add(20*time.Minute), "input_token_semantics", "1"),
		// sent through another computer's magpie
		ccsRow("via-other", "p-relay", "codex", "gpt-5.5", 900, 90, 0, 0, "0.004", 200, at.Add(25*time.Minute), "input_token_semantics", "2"),
		ccsRow("failed", "p-glm", "claude", "glm-5.1", 0, 0, 0, 0, "0", 500, at.Add(30*time.Minute)),
		// counted from CC Switch alone
		ccsRow("only-ccs", "p-relay", "codex", "gpt-5.5", 7000, 500, 6000, 0, "0.0125", 200, at.Add(40*time.Minute), "input_token_semantics", "1", "reasoning_effort", "'high'"),
		ccsRow("no-price", "p-gone", "grokbuild", "grok-5", 10, 20, 0, 0, "0", 200, at.Add(41*time.Minute)),
		// too new to judge yet
		ccsRow("fresh", "p-glm", "claude", "glm-5.1", 11, 22, 0, 0, "0.0001", 200, now.Add(-30*time.Minute)),
	)
	logs = []sessions.Call{{Time: at.Add(40 * time.Second), Agent: "claude", Model: "glm-5.1", Tokens: sessions.Tokens{Input: 120, Output: 800, CacheRead: 30000, CacheWrite: 2000}}}
	Append(Record{Time: at.Add(20*time.Minute + 3*time.Second), Agent: "codex", Provider: "relay", Model: "gpt-5.5", Input: 1000, CacheRead: 4000, Output: 300, Status: 200, RequestID: "gw-1"})
	other := SharedDay{Computer: "bbbb0000bbbb0000", Name: "B", Day: at.Local().Format(time.DateOnly), Calls: []SharedCall{
		{Record: Record{Time: at.Add(25*time.Minute - 2*time.Second), Agent: "codex", Provider: "relay", Model: "gpt-5.5", Input: 900, Output: 90, Status: 200, RequestID: "gw-b"}},
	}}
	if err := KeepShared(other); err != nil {
		t.Fatal(err)
	}

	ccsRead(t)
	want := []string{"cc-switch:no-price", "cc-switch:only-ccs", "cc-switch:proxied"}
	got := ccsWritten(t)
	if !slices.Equal(ccsRIDs(got), want) {
		t.Fatalf("written %v, want %v", ccsRIDs(got), want)
	}
	r := got["cc-switch:only-ccs"]
	if r.Agent != "codex" || r.ProviderAccount != "My Relay" || r.Model != "gpt-5.5" || r.Input != 1000 || r.CacheRead != 6000 || r.Output != 500 ||
		r.Effort != "high" || r.Session != "sess-only-ccs" || r.Millis != 1500 || r.TTFT != 400 || !r.Time.Equal(at.Add(40*time.Minute)) ||
		r.OwnCost == nil || math.Abs(*r.OwnCost-0.0125) > 1e-12 {
		t.Fatalf("only-ccs written as %+v", r)
	}
	if r := got["cc-switch:proxied"]; r.Agent != "claude" || r.ProviderAccount != "Zhipu GLM" || r.Input != 50 || r.CacheRead != 70 {
		t.Fatalf("proxied written as %+v", r)
	}
	// Grok Build is magpie's grok; a provider CC Switch no longer has keeps
	// its id, and a call it had no price for is priced as magpie prices it
	if r := got["cc-switch:no-price"]; r.Agent != "grok" || r.ProviderAccount != "p-gone" || r.OwnCost != nil {
		t.Fatalf("no-price written as %+v", r)
	}

	// read again, after a restart, and with what was read lost: the same
	ccsRead(t)
	forgetReported()
	ccsRead(t)
	os.Remove(ccsPath())
	forgetReported()
	ccsRead(t)
	if got := ccsWritten(t); !slices.Equal(ccsRIDs(got), want) {
		t.Fatalf("read again: written %v, want %v", ccsRIDs(got), want)
	}

	// an hour on: the new calls only
	now = now.Add(time.Hour)
	ccsExec(t, path, ccsRow("later", "p-glm", "claude", "glm-5.1", 33, 44, 0, 0, "0.0002", 200, now.Add(-90*time.Minute)))
	ccsRead(t)
	want = append(want, "cc-switch:fresh", "cc-switch:later")
	slices.Sort(want)
	if got := ccsWritten(t); !slices.Equal(ccsRIDs(got), want) {
		t.Fatalf("an hour on: written %v, want %v", ccsRIDs(got), want)
	}

	// on the page: under CC Switch, reported, at CC Switch's costs
	p := QueryPage(All, Filter{Provider: CCSwitchProvider}, 0, 500)
	if p.Total != len(want) || p.Reported.Calls != len(want) {
		t.Fatalf("page: %d calls, %d reported; want %d", p.Total, p.Reported.Calls, len(want))
	}
	if name, _ := provider.KnownFace(CCSwitchProvider); name != "CC Switch" {
		t.Fatalf("the page names the provider %q", name)
	}
}

// A call CC Switch recorded and counted from it before magpie read the
// agent's session files (a fresh install reads none until the Sessions
// page is allowed to) is counted once when they are read later: the
// page matches the session file's call to the one written from CC Switch,
// as it matches one to a gateway call.
func TestCCSwitchSessionsReadLater(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	var logs []sessions.Call
	path := ccsHome(t, &now, &logs, ccsProvidersTable, ccsLogsTable, ccsDaysTable)
	at := now.Add(-3 * time.Hour)
	date := now.AddDate(0, 0, -40).Format(time.DateOnly)
	day, _ := time.ParseInLocation(time.DateOnly, date, time.Local)
	ccsExec(t, path,
		ccsRow("dup", "p-glm", "claude", "claude-sonnet-4-5", 1200, 300, 5000, 100, "0.02", 200, at),
		fmt.Sprintf(`INSERT INTO usage_daily_rollups (date, app_type, provider_id, model, request_model, pricing_model, request_count, success_count, input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, input_token_semantics, total_cost_usd, avg_latency_ms)
			VALUES ('%s', 'claude', 'p-glm', 'glm-5.1', '', 'glm-5.1', 2, 2, 20, 20, 0, 0, 2, '0.02', 900)`, date))
	ccsRead(t)
	if got := ccsRIDs(ccsWritten(t)); len(got) != 3 || !slices.Contains(got, "cc-switch:dup") {
		t.Fatalf("written %v", got)
	}
	// Claude Code's Sessions turned on after: its files have the call
	// written from CC Switch, a call of the day written from its rollup
	// (Claude Desktop's, counted with Claude Code's), and a call of their
	// own
	logs = []sessions.Call{
		{Time: at.Add(20 * time.Second), Agent: "claude", Model: "claude-sonnet-4-5", Session: "s1", Msg: "m1", RequestID: "req_1", Tokens: sessions.Tokens{Input: 1200, Output: 300, CacheRead: 5000, CacheWrite: 100}},
		{Time: day.Add(15 * time.Hour), Agent: "claude-desktop", Model: "glm-5.1", Session: "s0", Tokens: sessions.Tokens{Input: 10, Output: 10}},
		{Time: at.Add(time.Minute), Agent: "claude", Model: "claude-sonnet-4-5", Session: "s1", Msg: "m2", RequestID: "req_2", Tokens: sessions.Tokens{Input: 7, Output: 3, CacheRead: 6300}},
	}
	if err := HoldCCSwitchTwins(); err != nil {
		t.Fatal(err)
	}
	// the Requests page as the app reads it: a session file's calls packed
	// into chunks, which keep no message id (rowChunk)
	file := filepath.Join(sessions.ClaudeDir(), "projects", "p", "s1.jsonl")
	os.MkdirAll(filepath.Dir(file), 0o700)
	reads := 0
	indexed := func() RequestPage {
		reads++
		// the file changes with the calls, so its chunk is made again
		os.WriteFile(file, []byte(strings.Repeat("{}\n", reads)), 0o600)
		reader := LogCalls
		LogCalls = nil
		defer func() { LogCalls = reader }()
		return queryPage(All, Filter{}, 0, 50, func(sessions.CallSource) []sessions.Call { return logs })
	}
	counts := func(want int, how string) {
		t.Helper()
		if p := QueryPage(All, Filter{}, 0, 50); p.Total != want {
			t.Fatalf("%s: page has %d calls, want %d", how, p.Total, want)
		}
		if p := indexed(); p.Total != want {
			t.Fatalf("%s: the indexed page has %d calls, want %d", how, p.Total, want)
		}
		l := LedgerOf(All, Filter{})
		if len(l.Rows) != want {
			t.Fatalf("%s: ledger has %d rows, want %d", how, len(l.Rows), want)
		}
		for _, r := range l.Rows {
			if r.Agent == "claude" && r.Model == "claude-sonnet-4-5" && r.Input == 1200 && r.Provider != CCSwitchProvider {
				t.Fatalf("%s: the call is listed as the session file's: %+v", how, r)
			}
		}
		if s := SummarizeAllTopIn(All, 0, nil); s.Calls != want {
			t.Fatalf("%s: the Overview with the agents' calls has %d calls, want %d", how, s.Calls, want)
		}
		// as a sync right after a start, before any page read the clears
		clearedAs.Store(nil)
		n := 0
		days, _ := OwnDays(day.AddDate(0, 0, -1))
		for _, d := range days {
			n += len(d)
		}
		if n != want {
			t.Fatalf("%s: the days shared with the other computers have %d calls, want %d", how, n, want)
		}
		if h := HeatmapOf(Filter{}); heatCalls(h) != want {
			t.Fatalf("%s: the heatmap has %d calls, want %d", how, heatCalls(h), want)
		}
	}
	counts(4, "read later")
	// reading CC Switch again writes nothing more, and holds the same
	ccsRead(t)
	if got := ccsRIDs(ccsWritten(t)); len(got) != 3 {
		t.Fatalf("read again: written %v", got)
	}
	counts(4, "read again")
	// a start: what was held comes from cc-switch-usage.json
	ccsHeldAs.Store(nil)
	setCCSHeld(readCCSState().Held)
	counts(4, "started again")
	// Sessions turned off again: CC Switch's calls alone, none held
	logs = nil
	if err := HoldCCSwitchTwins(); err != nil {
		t.Fatal(err)
	}
	counts(3, "turned off")
}

// A call from a session file CC Switch read is left out when its proxy
// logged it too, as CC Switch's own filter leaves it out: Claude Code's
// with Claude Desktop's proxy row, and Codex's session row with no cache
// write beside a proxy row with one. A row on the edge of the window, or
// of another app, is a call of its own.
func TestCCSwitchOwnTwinsOnce(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	call := func(id, app, source string, in, out, cr, cw int64, off time.Duration) ccsCall {
		return ccsCall{id: id, app: app, source: source, in: in, out: out, cacheRead: cr, cacheWrite: cw, status: 200, at: at.Add(off)}
	}
	calls := []ccsCall{
		call("desk", "claude-desktop", "proxy", 10, 20, 30, 40, 0),
		call("cc", "claude", "session_log", 10, 20, 30, 40, 5*time.Minute),
		call("codex-p", "codex", "proxy", 100, 20, 30, 40, 0),
		call("codex-s", "codex", "codex_session", 100, 20, 30, 0, -9*time.Minute),
		call("late", "codex", "codex_session", 100, 20, 30, 40, 11*time.Minute),
		call("gem", "gemini", "gemini_session", 100, 20, 30, 40, 0),
	}
	got := ccsTwice(calls)
	if !got["cc"] || !got["codex-s"] || got["late"] || got["gem"] || got["desk"] || got["codex-p"] || len(got) != 2 {
		t.Fatalf("left out %v, want cc and codex-s", got)
	}
}

// CC Switch's days (its calls older than 30 days, summed per day) are
// counted as their calls, at the day's local noon, adding up to the
// day's tokens and cost: a day magpie counts the agent's calls of is left
// to magpie, a call of a summed day isn't counted on its own, a day that
// grows adds what it grew by, and none is written twice.
func TestCCSwitchDaysCounted(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	var logs []sessions.Call
	path := ccsHome(t, &now, &logs, ccsProvidersTable, ccsLogsTable, ccsDaysTable,
		`INSERT INTO providers (id, app_type, name, settings_config) VALUES ('p-glm', 'claude', 'Zhipu GLM', '{}')`)
	day := func(ago int) string { return now.AddDate(0, 0, -ago).Format(time.DateOnly) }
	d1, d2, d3 := day(40), day(35), day(33)
	rollup := func(date, app, model string, req, ok, in, out, cr, cw int, cost string) string {
		return fmt.Sprintf(`INSERT OR REPLACE INTO usage_daily_rollups (date, app_type, provider_id, model, request_model, pricing_model, request_count, success_count, input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, input_token_semantics, total_cost_usd, avg_latency_ms)
			VALUES ('%s', '%s', 'p-glm', '%s', '', '%s', %d, %d, %d, %d, %d, %d, 2, '%s', 2100)`, date, app, model, model, req, ok, in, out, cr, cw, cost)
	}
	noon := func(date string) time.Time {
		d, _ := time.ParseInLocation(time.DateOnly, date, time.Local)
		return d.Add(12 * time.Hour)
	}
	ccsExec(t, path,
		rollup(d1, "claude", "glm-5.1", 4, 3, 1001, 302, 9000, 10, "0.30"),
		// magpie read Codex's session files that day
		rollup(d2, "codex", "gpt-5.5", 5, 5, 500, 50, 0, 0, "0.05"),
		// Claude Desktop's, on a day magpie read Claude Code's calls of
		rollup(d3, "claude-desktop", "glm-5.1", 2, 2, 20, 20, 0, 0, "0.02"),
		// a call of a summed day, written after it was summed
		ccsRow("old", "p-glm", "claude", "glm-5.1", 1, 1, 0, 0, "0.001", 200, noon(d1).Add(time.Hour)),
	)
	logs = []sessions.Call{
		{Time: noon(d2).Add(3 * time.Hour), Agent: "codex", Model: "gpt-5.5", Tokens: sessions.Tokens{Input: 1, Output: 1}},
		{Time: noon(d3).Add(-11 * time.Hour), Agent: "claude", Model: "glm-5.1", Tokens: sessions.Tokens{Input: 1, Output: 1}},
	}

	sums := func(rs map[string]Record) (n, in, out, cr, cw int, cost float64) {
		for _, r := range rs {
			if r.Time.Local().Format(time.DateOnly) != d1 || !r.Time.Equal(noon(d1)) {
				t.Fatalf("%s at %v, want %s's noon", r.RequestID, r.Time.Local(), d1)
			}
			if r.Agent != "claude" || r.ProviderAccount != "Zhipu GLM" || r.Model != "glm-5.1" || r.Millis != 2100 {
				t.Fatalf("written as %+v", r)
			}
			n++
			in, out, cr, cw = in+r.Input, out+r.Output, cr+r.CacheRead, cw+r.CacheWrite
			if r.OwnCost != nil {
				cost += *r.OwnCost
			}
		}
		return
	}
	ccsRead(t)
	got := ccsWritten(t)
	if n, in, out, cr, cw, cost := sums(got); n != 3 || in != 1001 || out != 302 || cr != 9000 || cw != 10 || math.Abs(cost-0.30) > 1e-9 {
		t.Fatalf("d1 written as %d calls %d/%d/%d/%d $%v, want 3 calls 1001/302/9000/10 $0.30", n, in, out, cr, cw, cost)
	}

	// CC Switch sums more of the day in: what it grew by
	ccsExec(t, path, rollup(d1, "claude", "glm-5.1", 6, 5, 1501, 402, 9000, 10, "0.40"))
	ccsRead(t)
	forgetReported()
	ccsRead(t)
	got = ccsWritten(t)
	if n, in, out, cr, cw, cost := sums(got); n != 5 || in != 1501 || out != 402 || cr != 9000 || cw != 10 || math.Abs(cost-0.40) > 1e-9 {
		t.Fatalf("d1 grown written as %d calls %d/%d/%d/%d $%v, want 5 calls 1501/402/9000/10 $0.40", n, in, out, cr, cw, cost)
	}

	// what was read lost: the days written stay as they are
	os.Remove(ccsPath())
	forgetReported()
	ccsRead(t)
	if again := ccsWritten(t); len(again) != len(got) {
		t.Fatalf("read again with its state lost: %d calls, want %d", len(again), len(got))
	}

	// the heatmap's day: CC Switch's local date
	p := QueryPage(All, Filter{Provider: CCSwitchProvider}, 0, 500)
	if p.Total != 5 {
		t.Fatalf("page: %d calls, want 5", p.Total)
	}
}

// A database of an older CC Switch, before the calls had their source,
// reasoning effort and input semantics and the days their request and
// pricing model, and before its providers table had names: read as the
// migrations that added them read its rows.
func TestCCSwitchOlderDatabase(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	var logs []sessions.Call
	path := ccsHome(t, &now, &logs, ccsLogsTableV2, ccsDaysTableV6)
	old := now.AddDate(0, 0, -45).Format(time.DateOnly)
	ccsExec(t, path,
		ccsRow("v2", "p1", "codex", "gpt-5", 3000, 100, 2500, 0, "0.003", 200, now.Add(-2*time.Hour)),
		`UPDATE proxy_request_logs SET first_token_ms = NULL, session_id = NULL`,
		fmt.Sprintf(`INSERT INTO usage_daily_rollups (date, app_type, provider_id, model, request_count, success_count, input_tokens, output_tokens, total_cost_usd)
			VALUES ('%s', 'claude', 'p1', 'claude-opus-5-5', 1, 1, 10, 20, '0.001')`, old),
	)
	ccsRead(t)
	got := ccsWritten(t)
	if len(got) != 2 {
		t.Fatalf("written %v, want the call and the day", ccsRIDs(got))
	}
	// semantics 0, Codex: its input counted the cache read
	if r := got["cc-switch:v2"]; r.Agent != "codex" || r.ProviderAccount != "p1" || r.Input != 500 || r.CacheRead != 2500 || r.TTFT != 0 || r.Session != "" {
		t.Fatalf("v2 written as %+v", r)
	}
}

// Without CC Switch nothing is read or written.
func TestCCSwitchAbsent(t *testing.T) {
	now := time.Now()
	var logs []sessions.Call
	ccsHome(t, &now, &logs)
	ccsRead(t)
	if _, err := os.Stat(ccsPath()); !os.IsNotExist(err) {
		t.Fatalf("state written without CC Switch: %v", err)
	}
}

// A CC Switch daily rollup sits at local noon, so holding back session-file
// calls on the earliest rolled-up day must query from local midnight, not
// noon minus ccsNear (#10806), on both the first read and HoldCCSwitchTwins.
func TestCCSwitchHoldBackMorningOfEarliestRollupDay(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	var logs []sessions.Call
	path := ccsHome(t, &now, &logs, ccsProvidersTable, ccsLogsTable, ccsDaysTable,
		`INSERT INTO providers (id, app_type, name, settings_config) VALUES ('p-glm', 'claude', 'Zhipu GLM', '{}')`)
	d1 := now.AddDate(0, 0, -40).Format(time.DateOnly)
	dayStart, err := time.ParseInLocation(time.DateOnly, d1, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	ccsExec(t, path, fmt.Sprintf(`INSERT INTO usage_daily_rollups (date, app_type, provider_id, model, request_model, pricing_model, request_count, success_count, input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, input_token_semantics, total_cost_usd, avg_latency_ms)
		VALUES ('%s', 'claude', 'p-glm', 'glm-5.1', '', 'glm-5.1', 2, 2, 1000, 200, 0, 0, 2, '0.10', 1000)`, d1))
	// Initial import before Sessions reading is turned on: writes 2 rollup
	// records at d1 12:00:00 and persists state.From = d1 12:00:00.
	ccsRead(t)
	if got := ccsWritten(t); len(got) != 2 {
		t.Fatalf("rollup wrote %d calls, want 2", len(got))
	}
	// Enable Sessions reading with both a morning (08:30) and afternoon (15:00)
	// session-file call on d1; both must be held back so d1 isn't double-counted.
	logs = []sessions.Call{
		{Time: dayStart.Add(8*time.Hour + 30*time.Minute), Agent: "claude", Model: "glm-5.1", Session: "s1", RequestID: "morning", Tokens: sessions.Tokens{Input: 400, Output: 80}},
		{Time: dayStart.Add(15 * time.Hour), Agent: "claude", Model: "glm-5.1", Session: "s1", RequestID: "afternoon", Tokens: sessions.Tokens{Input: 600, Output: 120}},
	}
	if err := HoldCCSwitchTwins(); err != nil {
		t.Fatal(err)
	}
	if held := readCCSState().Held; len(held) != 2 {
		t.Fatalf("HoldCCSwitchTwins held %d calls (%v), want 2 (morning + afternoon)", len(held), held)
	}
	if s := SummarizeAllTopIn(All, 0, nil); s.Calls != 2 {
		t.Fatalf("total calls = %d, want 2 (no double-count of morning session call)", s.Calls)
	}
	// Re-reading CC Switch must keep holding both calls too.
	ccsRead(t)
	if held := readCCSState().Held; len(held) != 2 {
		t.Fatalf("ReadCCSwitch held %d calls (%v), want 2", len(held), held)
	}
}

// An errored session-file call carries no answered usage and must not
// suppress importing that day's CC Switch daily rollup (#10807), while a
// normal answered session-file call still suppresses it.
func TestCCSwitchRollupNotSuppressedByErroredSessionCall(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	var logs []sessions.Call
	path := ccsHome(t, &now, &logs, ccsProvidersTable, ccsLogsTable, ccsDaysTable,
		`INSERT INTO providers (id, app_type, name, settings_config) VALUES ('p-glm', 'claude', 'Zhipu GLM', '{}')`)
	dErr := now.AddDate(0, 0, -40).Format(time.DateOnly)
	dOK := now.AddDate(0, 0, -39).Format(time.DateOnly)
	noon := func(date string) time.Time {
		d, _ := time.ParseInLocation(time.DateOnly, date, time.Local)
		return d.Add(12 * time.Hour)
	}
	rollup := func(date string, n int) string {
		return fmt.Sprintf(`INSERT INTO usage_daily_rollups (date, app_type, provider_id, model, request_model, pricing_model, request_count, success_count, input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, input_token_semantics, total_cost_usd, avg_latency_ms)
			VALUES ('%s', 'claude', 'p-glm', 'glm-5.1', '', 'glm-5.1', %d, %d, 10000, 2000, 0, 0, 2, '0.20', 1000)`, date, n, n)
	}
	ccsExec(t, path, rollup(dErr, 3), rollup(dOK, 2))
	logs = []sessions.Call{
		{Time: noon(dErr), Agent: "claude", Model: "glm-5.1", Error: "rate_limit"},
		{Time: noon(dOK), Agent: "claude", Model: "glm-5.1", Tokens: sessions.Tokens{Input: 100, Output: 50}},
	}
	ccsRead(t)
	got := ccsWritten(t)
	if len(got) != 3 {
		t.Fatalf("written %d calls (%v), want 3 from %s (errored call must not suppress rollup, normal call on %s still does)", len(got), ccsRIDs(got), dErr, dOK)
	}
	for _, r := range got {
		if r.Time.Local().Format(time.DateOnly) != dErr {
			t.Fatalf("unexpected rollup day %s, want only %s", r.Time.Local().Format(time.DateOnly), dErr)
		}
	}
}

func heatCalls(h Heatmap) int {
	n := 0
	for _, d := range h.Days {
		n += d.Calls
	}
	return n
}
