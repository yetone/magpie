package usage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/sqlitedb"
)

// CC Switch's usage history (huige545 on X: moving from CC Switch, keep
// its recorded requests, tokens and cost on the Usage page and its
// heatmap). CC Switch keeps it in its own database, ~/.cc-switch/
// cc-switch.db on every system, in two tables (src-tauri/src/database/
// schema.rs):
//
//   - proxy_request_logs: one row per call its proxy made (from 3.9), and
//     one per call it read from an agent's session files (data_source
//     session_log, codex_session …, from 3.14), each by request_id, at
//     created_at (unix seconds), with tokens and its own cost;
//   - usage_daily_rollups: from 3.12, a row per local day, app, provider
//     and model, which the calls older than 30 days are summed into and
//     then deleted (database/dao/usage_rollup.rs, backup.rs's
//     rollup_and_prune(30)).
//
// magpie reads both, read-only, and writes what it counts nowhere else to
// the log as reported calls of the provider CCSwitchProvider, by the agent
// the row's app is (claude is Claude Code), at CC Switch's own cost. A
// call is never counted twice:
//
//   - a call already in the log (its rid, cc-switch:<request_id>) is not
//     written again, so a reading again, or after a restart, adds only the
//     calls new since;
//   - CC Switch's session-file row of a call its proxy logged too is left
//     out, as CC Switch's own totals leave it out (services/usage_stats.rs,
//     effective_usage_log_filter);
//   - a call magpie counts already, which its gateway served or an agent's
//     session file magpie reads records (Claude Code's, Codex's …), or
//     another computer shares, is left out: one of those within ccsNear of
//     it with the same prompt, cache included, and the same output, else
//     the same prompt alone, each of magpie's matched once;
//   - a day's rollup is written only while magpie counts no call of that
//     day by its agent (CC Switch's summed calls can't be matched one by
//     one), and a rollup that grows later adds only what it grew by;
//   - a session file's call magpie reads only after its twin was written
//     from CC Switch (the agent's Sessions turned on later) is held back
//     (ccsHoldBack).
//
// A call is read once it is ccsSettle old, so the agent's session file
// and the gateway's row are there to match it by. CC Switch's table
// grows on another computer independently (its sync leaves the usage
// tables out, database/backup.rs SYNC_SKIP_TABLES), so each computer
// writes its own, and the other computers count them through usage sync.

// CCSwitchProvider is the provider the calls read from CC Switch are
// counted under: magpie never sent them, so no provider of its own did.
const CCSwitchProvider = provider.CCSwitchUsage

const (
	ccsEvery = 30 * time.Minute
	// ccsHoldEvery is how often the calls to hold back are worked out
	// again between readings
	ccsHoldEvery = 5 * time.Minute
	ccsSettle    = time.Hour
	// ccsOverlap is how far back each reading looks again before the last
	// one's end, for a row CC Switch wrote late (a session file it read
	// after the call)
	ccsOverlap = 6 * time.Hour
	// ccsNear is how far apart CC Switch's time of a call and magpie's may
	// be: CC Switch's own window for a call its proxy and a session file
	// both recorded (services/usage_stats.rs,
	// SESSION_PROXY_DEDUP_WINDOW_SECONDS)
	ccsNear = 10 * time.Minute
	// ccsCallRID and ccsDayRID start the rids of the calls written from CC
	// Switch's rows and from its days
	ccsCallRID = "cc-switch:"
	ccsDayRID  = "cc-switch-day:"
)

// ccsIO is what a reading reaches outside the package, for the tests.
var ccsIO = struct {
	db  func() string
	now func() time.Time
}{provider.CCSwitchDB, time.Now}

// ccsMu holds one reading at a time.
var ccsMu sync.Mutex

// ccsState is what was read of CC Switch so far, kept in
// cc-switch-usage.json beside the log.
type ccsState struct {
	// Through is when the calls were read up to
	Through time.Time `json:"through,omitzero"`
	// Days are what was written of each rollup, by its key (ccsDay.key)
	Days map[string]ccsSum `json:"days,omitempty"`
	// From is where the log is looked through for the calls written from
	// CC Switch (ccsHoldBack): the first one's time, or, none found, the
	// time it was looked through up to; zero, the whole log
	From time.Time `json:"from,omitzero"`
	// Held are the session files' calls held back (ccsHoldBack), by
	// ccsHeldKey
	Held []string `json:"held,omitempty"`
}

type ccsSum struct {
	N          int     `json:"n"`
	In         int64   `json:"in,omitempty"`
	Out        int64   `json:"out,omitempty"`
	CacheRead  int64   `json:"cache_read,omitempty"`
	CacheWrite int64   `json:"cache_write,omitempty"`
	Cost       float64 `json:"cost,omitempty"`
}

func ccsPath() string { return filepath.Join(filepath.Dir(Path()), "cc-switch-usage.json") }

func readCCSState() ccsState {
	var s ccsState
	if b, err := os.ReadFile(ccsPath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.Days == nil {
		s.Days = map[string]ccsSum{}
	}
	return s
}

func writeCCSState(s ccsState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(ccsPath()), 0o755); err != nil {
		return err
	}
	return edit.WriteAtomic(ccsPath(), b)
}

// ccsAgents are the magpie agents CC Switch's apps are (app_config.rs,
// AppType's ids); an app not here keeps its id.
var ccsAgents = map[string]string{
	"grokbuild": "grok",
	"mcode":     "minimax-code",
}

func ccsAgent(app string) string {
	if a, ok := ccsAgents[app]; ok {
		return a
	}
	return app
}

// ccsFamily are the agents whose calls count as the app's: CC Switch
// counts Claude Desktop's with Claude Code's (usage_stats.rs,
// dedup_app_type_match_sql), and so does this.
func ccsFamily(app string) []string {
	a := ccsAgent(app)
	if a == "claude" || a == "claude-desktop" {
		return []string{"claude", "claude-desktop"}
	}
	return []string{a}
}

// ccsCacheInclusive are the apps whose input_tokens count the cache too
// (services/sql_helpers.rs, CACHE_INCLUSIVE_APP_TYPES).
var ccsCacheInclusive = map[string]bool{"codex": true, "gemini": true, "grokbuild": true, "agy": true}

// ccsFresh is the input of a row less its cache, as CC Switch reads it
// (sql_helpers.rs, fresh_input_sql): semantics 2 is fresh already, 1 counts
// both reads and writes, 0 (the rows before it said) reads only.
func ccsFresh(app string, sem int, in, cr, cw int64) int64 {
	switch {
	case sem == 2:
	case ccsCacheInclusive[app] && sem == 1 && in >= cr+cw:
		return in - cr - cw
	case ccsCacheInclusive[app] && sem == 0 && in >= cr:
		return in - cr
	}
	return in
}

// ccsCall is a row of proxy_request_logs.
type ccsCall struct {
	id, app, providerID, model, source, session, effort string
	in, out, cacheRead, cacheWrite                      int64 // as CC Switch keeps them
	sem                                                 int
	cost                                                float64
	status                                              int
	at                                                  time.Time
	ms, ttft                                            int64
}

func (c ccsCall) fresh() int64 { return ccsFresh(c.app, c.sem, c.in, c.cacheRead, c.cacheWrite) }

// prompt is everything the call was sent, its cache included, which
// each agent counts the same however it splits it.
func (c ccsCall) prompt() int64 { return c.fresh() + c.cacheRead + c.cacheWrite }

func (c ccsCall) answered() bool {
	return c.status >= 200 && c.status < 300 && c.in+c.out+c.cacheRead+c.cacheWrite > 0
}

// ccsColumns are the columns table has, none when it isn't there: a
// database of an older CC Switch has fewer (schema.rs's migrations).
func ccsColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out[n] = true
	}
	return out, rows.Err()
}

// ccsCol is column as the query reads it, or, when the table hasn't it,
// what CC Switch's migration that added it gives the rows before.
func ccsCol(cols map[string]bool, column, missing string) string {
	if cols[column] {
		return "COALESCE(" + column + ", " + missing + ")"
	}
	return missing
}

// ccsCalls are the rows of proxy_request_logs made from from to to.
func ccsCalls(db *sql.DB, from, to time.Time) ([]ccsCall, error) {
	cols, err := ccsColumns(db, "proxy_request_logs")
	if err != nil || len(cols) == 0 {
		return nil, err
	}
	q := "SELECT request_id, app_type, provider_id, model, " +
		ccsCol(cols, "data_source", "'proxy'") + ", " +
		ccsCol(cols, "session_id", "''") + ", " +
		ccsCol(cols, "reasoning_effort", "''") + ", " +
		"input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, " +
		ccsCol(cols, "input_token_semantics", "0") + ", " +
		"COALESCE(CAST(total_cost_usd AS REAL), 0), status_code, created_at, " +
		ccsCol(cols, "latency_ms", "0") + ", " +
		ccsCol(cols, "first_token_ms", "0") +
		" FROM proxy_request_logs WHERE created_at >= ? AND created_at <= ?"
	rows, err := db.Query(q, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ccsCall
	for rows.Next() {
		var c ccsCall
		var at int64
		if err := rows.Scan(&c.id, &c.app, &c.providerID, &c.model, &c.source, &c.session, &c.effort,
			&c.in, &c.out, &c.cacheRead, &c.cacheWrite, &c.sem, &c.cost, &c.status, &at, &c.ms, &c.ttft); err != nil {
			return nil, err
		}
		c.at = time.Unix(at, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ccsDay is a row of usage_daily_rollups.
type ccsDay struct {
	date, app, providerID, model, requestModel, pricingModel string
	requests, ok                                             int
	in, out, cacheRead, cacheWrite                           int64 // in less its cache
	cost                                                     float64
	ms                                                       int64
}

func (d ccsDay) key() string {
	return strings.Join([]string{d.date, d.app, d.providerID, d.model, d.requestModel, d.pricingModel}, "\x00")
}

func (d ccsDay) sum() ccsSum {
	n := d.ok
	if n == 0 && d.in+d.out+d.cacheRead+d.cacheWrite > 0 {
		n = 1
	}
	return ccsSum{N: n, In: d.in, Out: d.out, CacheRead: d.cacheRead, CacheWrite: d.cacheWrite, Cost: d.cost}
}

// ccsDays are the rows of usage_daily_rollups, none before CC Switch had
// them.
func ccsDays(db *sql.DB) ([]ccsDay, error) {
	cols, err := ccsColumns(db, "usage_daily_rollups")
	if err != nil || len(cols) == 0 {
		return nil, err
	}
	q := "SELECT date, app_type, provider_id, model, " +
		ccsCol(cols, "request_model", "''") + ", " +
		ccsCol(cols, "pricing_model", "''") + ", " +
		"request_count, success_count, input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, " +
		ccsCol(cols, "input_token_semantics", "0") + ", " +
		"COALESCE(CAST(total_cost_usd AS REAL), 0), " +
		ccsCol(cols, "avg_latency_ms", "0") +
		" FROM usage_daily_rollups"
	rows, err := db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ccsDay
	for rows.Next() {
		var d ccsDay
		var sem int
		if err := rows.Scan(&d.date, &d.app, &d.providerID, &d.model, &d.requestModel, &d.pricingModel,
			&d.requests, &d.ok, &d.in, &d.out, &d.cacheRead, &d.cacheWrite, &sem, &d.cost, &d.ms); err != nil {
			return nil, err
		}
		d.in = ccsFresh(d.app, sem, d.in, d.cacheRead, d.cacheWrite)
		out = append(out, d)
	}
	return out, rows.Err()
}

// ccsProviders are the names of CC Switch's providers, by app and id:
// only the name, never its settings, which hold the keys.
func ccsProviders(db *sql.DB) map[string]string {
	out := map[string]string{}
	cols, err := ccsColumns(db, "providers")
	if err != nil || !cols["name"] {
		return out
	}
	rows, err := db.Query("SELECT id, app_type, name FROM providers")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, app, name string
		if rows.Scan(&id, &app, &name) == nil && name != "" {
			out[app+"\x00"+id] = name
		}
	}
	return out
}

// ccsSessionSources are the session-file rows CC Switch leaves out when
// its proxy logged the call too (usage_stats.rs, DEDUP_SESSION_SOURCES_SQL).
var ccsSessionSources = map[string]bool{"session_log": true, "codex_session": true, "gemini_session": true, "opencode_session": true}

// ccsTwice are the session-file rows of calls CC Switch's proxy logged
// too, as effective_usage_log_filter finds them: a proxy row that
// answered, of the same app (Claude Desktop's for Claude Code's), within
// ccsNear, with the same tokens as the rows keep them. Its models aren't
// compared, so a row may be left out that CC Switch counts: never one
// counted twice.
func ccsTwice(calls []ccsCall) map[string]bool {
	type key struct {
		in, out, cr int64
	}
	proxied := map[key][]ccsCall{}
	for _, c := range calls {
		if c.source == "proxy" && c.status >= 200 && c.status < 300 {
			k := key{c.in, c.out, c.cacheRead}
			proxied[k] = append(proxied[k], c)
		}
	}
	out := map[string]bool{}
	for _, s := range calls {
		if !ccsSessionSources[s.source] {
			continue
		}
		for _, p := range proxied[key{s.in, s.out, s.cacheRead}] {
			if p.app != s.app && !(s.app == "claude" && p.app == "claude-desktop") {
				continue
			}
			if d := p.at.Sub(s.at); d > ccsNear || d < -ccsNear {
				continue
			}
			if p.cacheWrite == s.cacheWrite ||
				(s.cacheWrite == 0 && s.source != "session_log") ||
				(p.cacheWrite == 0 && p.sem == 0 && s.source == "codex_session") {
				out[s.id] = true
				break
			}
		}
	}
	return out
}

// ccsSeen is a call magpie counts already: when, its prompt with the cache
// and its output.
type ccsSeen struct {
	at          time.Time
	prompt, out int64
	used        bool
}

// ccsCounted are the calls magpie counts from since on, other than those
// written from CC Switch: its gateway's, the agents' session files' it
// reads, and the other computers' (a call CC Switch's proxy sent through
// another computer's gateway).
func ccsCounted(since time.Time, logs func(time.Time) []sessions.Call) []ccsSeen {
	var out []ccsSeen
	add := func(at time.Time, in, out_, cr, cw int) {
		if p := int64(in + cr + cw); p+int64(out_) > 0 {
			out = append(out, ccsSeen{at: at, prompt: p, out: int64(out_)})
		}
	}
	Visit(since, func(r Record) {
		if r.Answered() && !ccsOwn(r.RequestID) {
			add(r.Time, r.Input, r.Output, r.CacheRead, r.CacheWrite)
		}
	})
	for _, c := range logs(since) {
		if c.Error == "" {
			add(c.Time, c.Input, c.Output, c.CacheRead, c.CacheWrite)
		}
	}
	for _, c := range sharedRecords(since) {
		if c.Answered() && !ccsOwn(c.RequestID) {
			add(c.Time, c.Input, c.Output, c.CacheRead, c.CacheWrite)
		}
	}
	return out
}

func ccsOwn(rid string) bool {
	return strings.HasPrefix(rid, ccsCallRID) || strings.HasPrefix(rid, ccsDayRID)
}

// ccsUncounted are those of calls no call of seen is, as the head of this
// file says: first by prompt and output, then by prompt alone, each seen
// call taken once.
func ccsUncounted(calls []ccsCall, seen []ccsSeen) []ccsCall {
	byPrompt := map[int64][]*ccsSeen{}
	for i := range seen {
		byPrompt[seen[i].prompt] = append(byPrompt[seen[i].prompt], &seen[i])
	}
	matched := make([]bool, len(calls))
	for _, sameOut := range []bool{true, false} {
		for i, c := range calls {
			if matched[i] {
				continue
			}
			var best *ccsSeen
			for _, s := range byPrompt[c.prompt()] {
				d := s.at.Sub(c.at)
				if s.used || d > ccsNear || d < -ccsNear || (sameOut && s.out != c.out) {
					continue
				}
				if best == nil || absDur(d) < absDur(best.at.Sub(c.at)) {
					best = s
				}
			}
			if best != nil {
				best.used, matched[i] = true, true
			}
		}
	}
	var out []ccsCall
	for i, c := range calls {
		if !matched[i] {
			out = append(out, c)
		}
	}
	return out
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func ccsAccount(names map[string]string, app, id string) string {
	if n := names[app+"\x00"+id]; n != "" {
		return n
	}
	return id
}

func ccsCost(c float64) *float64 {
	if c <= 0 {
		return nil // CC Switch had no price for it: magpie's is used
	}
	return &c
}

func ccsCallRecord(c ccsCall, names map[string]string) Record {
	return Record{
		Time:            c.at.UTC(),
		Agent:           ccsAgent(c.app),
		Provider:        CCSwitchProvider,
		ProviderAccount: ccsAccount(names, c.app, c.providerID),
		Model:           c.model,
		Input:           int(c.fresh()),
		Output:          int(c.out),
		CacheRead:       int(c.cacheRead),
		CacheWrite:      int(c.cacheWrite),
		Effort:          c.effort,
		Millis:          c.ms,
		TTFT:            c.ttft,
		Status:          200,
		RequestID:       ccsCallRID + c.id,
		Session:         c.session,
		OwnCost:         ccsCost(c.cost),
	}
}

// ccsDayRecords are the calls that make up what day grew by since was was
// written: n of them at its local noon, its tokens and cost split so they
// add up to it, each its rid by the day and its number.
func ccsDayRecords(d ccsDay, was ccsSum, computer string, names map[string]string) []Record {
	now := d.sum()
	n := now.N - was.N
	if n <= 0 {
		return nil
	}
	day, err := time.ParseInLocation(time.DateOnly, d.date, time.Local)
	if err != nil {
		return nil
	}
	at := day.Add(12 * time.Hour)
	h := sha256.Sum256([]byte(d.key()))
	id := ccsDayRID + computer + ":" + hex.EncodeToString(h[:8]) + ":"
	split := func(total int64, i int) int {
		if total <= 0 {
			return 0
		}
		q, r := total/int64(n), total%int64(n)
		if int64(i) < r {
			q++
		}
		return int(q)
	}
	cost := now.Cost - was.Cost
	out := make([]Record, 0, n)
	left := cost
	for i := range n {
		r := Record{
			Time:            at.UTC(),
			Agent:           ccsAgent(d.app),
			Provider:        CCSwitchProvider,
			ProviderAccount: ccsAccount(names, d.app, d.providerID),
			Model:           d.model,
			Input:           split(now.In-was.In, i),
			Output:          split(now.Out-was.Out, i),
			CacheRead:       split(now.CacheRead-was.CacheRead, i),
			CacheWrite:      split(now.CacheWrite-was.CacheWrite, i),
			Millis:          d.ms,
			Status:          200,
			RequestID:       id + fmt.Sprint(was.N+i),
		}
		if cost > 0 {
			c := cost / float64(n)
			if i == n-1 {
				c = left
			}
			left -= c
			r.OwnCost = &c
		}
		out = append(out, r)
	}
	return out
}

// ReadCCSwitch reads CC Switch's usage history and writes what magpie
// doesn't count yet to the log, as the head of this file says. Nothing is
// done without CC Switch's database, and a reading that fails keeps what
// was read before, so the next one tries again from there.
func ReadCCSwitch(ctx context.Context) error {
	ccsMu.Lock()
	defer ccsMu.Unlock()
	path := ccsIO.db()
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	db, done, err := sqlitedb.OpenReadOnly(path, sqlitedb.WALState(path))
	if err != nil {
		return err
	}
	defer done()
	now := ccsIO.now()
	state := readCCSState()
	to := now.Add(-ccsSettle)
	from := time.Time{}
	if !state.Through.IsZero() {
		from = state.Through.Add(-ccsOverlap)
	}
	low := from.Add(-ccsNear)
	if from.IsZero() {
		low = time.Unix(0, 0)
	}
	calls, err := ccsCalls(db, low, to.Add(ccsNear))
	if err != nil {
		return err
	}
	days, err := ccsDays(db)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	names := ccsProviders(db)
	logs := LogCalls
	if logs == nil {
		logs = sessions.Calls
	}
	// the days summed already: a call of one is CC Switch's to sum into it
	// (one written late, from an old session file), and is counted with
	// the day's rollup
	rolled := ""
	for _, d := range days {
		rolled = max(rolled, d.date)
	}
	twice := ccsTwice(calls)
	var due []ccsCall
	rids := map[string]bool{}
	for _, c := range calls {
		if c.at.Before(from) || c.at.After(to) || !c.answered() || twice[c.id] || c.at.Local().Format(time.DateOnly) <= rolled {
			continue
		}
		due = append(due, c)
		rids[ccsCallRID+c.id] = true
	}
	logged, ok := reportedHas(rids)
	if !ok {
		return fmt.Errorf("can't read %s", Path())
	}
	due = slices.DeleteFunc(due, func(c ccsCall) bool { return logged[ccsCallRID+c.id] })
	var recs []Record
	if len(due) > 0 {
		earliest := due[0].at
		for _, c := range due {
			if c.at.Before(earliest) {
				earliest = c.at
			}
		}
		for _, c := range ccsUncounted(due, ccsCounted(earliest.Add(-ccsNear), logs)) {
			recs = append(recs, ccsCallRecord(c, names))
		}
	}
	dayRecs, sums := ccsDaysDue(days, state, logs, names)
	recs = append(recs, dayRecs...)
	if len(recs) > 0 {
		if _, err := IngestReported(recs); err != nil {
			return err
		}
	}
	state.Through = to
	for k, s := range sums {
		state.Days[k] = s
	}
	state.holdBack(logs, to, recs)
	return writeCCSState(state)
}

// A call written from CC Switch can be read later from the agent's session
// file too: the agent's Sessions turned on after the import (a fresh
// install reads no agent's files until asked, sessions.Reads), or a file
// read late. The gateway's matcher pairs a session file's call with a
// record by its request id alone (matchedBlocks), and CC Switch's ids are
// its own, so both would be listed. Such a session file's call is held
// back from every list of the session files' calls beside the log (hides,
// cleared.go; OwnDays for the other computers), matched as a reading
// matches (ccsUncounted), and so are a day's session files' calls by an
// agent whose day was written from CC Switch's rollup. The record written
// stays: it was counted first, and the figures of the log alone
// (Summarize), which read no session file, count it once already. What is
// held is worked out again at each reading and every ccsHoldEvery
// between, so a call that is read no more (Sessions turned off again) is
// held no more, and it is kept in cc-switch-usage.json for the next start.

// ccsHeld are the session files' calls held back, by ccsHeldKey, and a sum
// of them for the caches built on what hides leaves out (readCleared).
type ccsHeld struct {
	keys map[string]bool
	sum  string
}

var ccsHeldAs atomic.Pointer[ccsHeld]

// ccsHeldKey is a session file's call by what every row made of it keeps
// (logRecord, and rowChunk's packed rows, which keep no message id): its
// time to the nanosecond, session, request, input and output.
func ccsHeldKey(at time.Time, session, rid string, in, out int) string {
	return strconv.FormatInt(at.UnixNano(), 36) + "\x00" + session + "\x00" + rid + "\x00" + strconv.Itoa(in) + "\x00" + strconv.Itoa(out)
}

// holds is whether r is a session file's call held back.
func (h *ccsHeld) holds(r *Record) bool {
	return h != nil && len(h.keys) > 0 && h.keys[ccsHeldKey(r.Time, r.Session, r.RequestID, r.Input, r.Output)]
}

func (h *ccsHeld) key() string {
	if h == nil {
		return ""
	}
	return h.sum
}

func setCCSHeld(keys []string) {
	if len(keys) == 0 {
		ccsHeldAs.Store(nil)
		return
	}
	h := &ccsHeld{keys: make(map[string]bool, len(keys))}
	for _, k := range keys {
		h.keys[k] = true
	}
	sorted := slices.Sorted(maps.Keys(h.keys))
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	h.sum = hex.EncodeToString(sum[:8])
	ccsHeldAs.Store(h)
}

// holdBack works out the calls to hold back again (ccsHoldBack), with the
// records just written, recs, and the log looked through up to to.
func (s *ccsState) holdBack(logs func(time.Time) []sessions.Call, to time.Time, recs []Record) {
	for _, r := range recs {
		if !s.From.IsZero() && r.Time.Before(s.From) {
			s.From = r.Time
		}
	}
	held, first := ccsHoldBack(s.From, logs)
	if s.From.IsZero() {
		s.From = first
		if first.IsZero() {
			s.From = to
		}
	}
	s.Held = held
	setCCSHeld(held)
}

// ccsHoldBack are the session files' calls to hold back, as the comment
// above says, of the calls written from CC Switch from from on (zero: the
// whole log), and the first of those.
func ccsHoldBack(from time.Time, logs func(time.Time) []sessions.Call) (held []string, first time.Time) {
	since := from
	if !since.IsZero() {
		since = since.Add(-ccsNear)
	}
	var written []ccsCall
	days := map[string]bool{} // local date + "\x00" + agent
	// logSince starts from the earliest time a session-file call could match
	// a CC Switch record: ccsNear before an individual call, or local
	// midnight (00:00:00) of a daily rollup whose synthetic record sits at
	// local noon (#10806).
	var logSince time.Time
	needSince := func(t time.Time) {
		if logSince.IsZero() || t.Before(logSince) {
			logSince = t
		}
	}
	Visit(since, func(r Record) {
		if ccsOwn(r.RequestID) && (first.IsZero() || r.Time.Before(first)) {
			first = r.Time
		}
		switch {
		case strings.HasPrefix(r.RequestID, ccsCallRID) && r.Answered():
			// sem 2: the record's input is fresh already
			written = append(written, ccsCall{at: r.Time, sem: 2, in: int64(r.Input), out: int64(r.Output), cacheRead: int64(r.CacheRead), cacheWrite: int64(r.CacheWrite)})
			needSince(r.Time.Add(-ccsNear))
		case strings.HasPrefix(r.RequestID, ccsDayRID):
			local := r.Time.Local()
			y, m, d := local.Date()
			needSince(time.Date(y, m, d, 0, 0, 0, 0, time.Local))
			for _, a := range ccsFamily(r.Agent) {
				days[local.Format(time.DateOnly)+"\x00"+a] = true
			}
		}
	})
	if len(written) == 0 && len(days) == 0 {
		return nil, first
	}
	if logSince.IsZero() || (!first.IsZero() && first.Add(-ccsNear).Before(logSince)) {
		logSince = first.Add(-ccsNear)
	}
	// the calls the gateway served are its rows' (ownCalls)
	cs := ownCalls(logs(logSince))
	var seen []ccsSeen
	var of []int // seen's calls, by their index in cs
	for i, c := range cs {
		if c.Error != "" {
			continue
		}
		if days[c.Time.Local().Format(time.DateOnly)+"\x00"+c.Agent] {
			held = append(held, ccsHeldKey(c.Time, c.Session, c.RequestID, c.Input, c.Output))
			continue
		}
		if p := int64(c.Input + c.CacheRead + c.CacheWrite); p+int64(c.Output) > 0 {
			seen = append(seen, ccsSeen{at: c.Time, prompt: p, out: int64(c.Output)})
			of = append(of, i)
		}
	}
	ccsUncounted(written, seen)
	for j, s := range seen {
		if s.used {
			c := cs[of[j]]
			held = append(held, ccsHeldKey(c.Time, c.Session, c.RequestID, c.Input, c.Output))
		}
	}
	return held, first
}

// HoldCCSwitchTwins works out again which session files' calls are held
// back, as ReadCCSwitch does after a reading, without reading CC Switch.
func HoldCCSwitchTwins() error {
	ccsMu.Lock()
	defer ccsMu.Unlock()
	if _, err := os.Stat(ccsPath()); err != nil {
		// CC Switch never read here
		setCCSHeld(nil)
		return nil
	}
	state := readCCSState()
	logs := LogCalls
	if logs == nil {
		logs = sessions.Calls
	}
	was, wasFrom := state.Held, state.From
	state.holdBack(logs, ccsIO.now(), nil)
	if slices.Equal(was, state.Held) && wasFrom.Equal(state.From) {
		return nil
	}
	return writeCCSState(state)
}

// ccsDaysDue are the calls to write of CC Switch's days that grew since
// they were read, and what each is taken as then: a day of an agent
// magpie counts a call of (other than one written from a day of CC
// Switch's: its calls written one by one count) is left to magpie. A
// day's calls have rids by the day and their number, so a day read again
// with cc-switch-usage.json lost writes none of those written before.
func ccsDaysDue(days []ccsDay, state ccsState, logs func(time.Time) []sessions.Call, names map[string]string) ([]Record, map[string]ccsSum) {
	sums := map[string]ccsSum{}
	var grown []ccsDay
	first := ""
	for _, d := range days {
		was, now := state.Days[d.key()], d.sum()
		if now.N <= was.N {
			continue
		}
		grown = append(grown, d)
		if first == "" || d.date < first {
			first = d.date
		}
	}
	if len(grown) == 0 {
		return nil, sums
	}
	since, err := time.ParseInLocation(time.DateOnly, first, time.Local)
	if err != nil {
		return nil, sums
	}
	counted := map[string]bool{} // date + "\x00" + agent
	note := func(at time.Time, agent string) {
		counted[at.Local().Format(time.DateOnly)+"\x00"+agent] = true
	}
	Visit(since, func(r Record) {
		if !strings.HasPrefix(r.RequestID, ccsDayRID) && r.Answered() {
			note(r.Time, r.Agent)
		}
	})
	for _, c := range logs(since) {
		if c.Error != "" {
			continue
		}
		note(c.Time, c.Agent)
	}
	computer, _ := Computer()
	var out []Record
	for _, d := range grown {
		key := d.key()
		was := state.Days[key]
		if slices.ContainsFunc(ccsFamily(d.app), func(a string) bool { return counted[d.date+"\x00"+a] }) {
			// magpie's own: the day isn't read again until it grows
			sums[key] = d.sum()
			continue
		}
		recs := ccsDayRecords(d, was, computer, names)
		if len(recs) == 0 {
			continue
		}
		out = append(out, recs...)
		sums[key] = d.sum()
	}
	return out, sums
}

// KeepCCSwitchRead reads CC Switch's usage history two minutes after the
// start and every ccsEvery after, until ctx ends.
func KeepCCSwitchRead(ctx context.Context) {
	// what was held back before, until it is worked out again
	setCCSHeld(readCCSState().Held)
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if last.IsZero() || time.Since(last) >= ccsEvery {
			rctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			_ = ReadCCSwitch(rctx)
			cancel()
			last = time.Now()
		} else {
			_ = HoldCCSwitchTwins()
		}
		t.Reset(ccsHoldEvery)
	}
}
