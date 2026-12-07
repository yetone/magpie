package library

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sqlitedb"
)

// What context-mode kept out of its agents' context, read from its own
// record, the way its ctx_stats tool reads it (src/core/tools/stats.ts at
// 2.2.7). context-mode keeps one SQLite database for each project it ran
// in, <data>/projects/<key>/context.db, where <data> is
// $CONTEXT_MODE_DATA_DIR or ~/.context-mode. Each tool call it served is a
// row of events: sandbox_bytes is what the tool made, returned_bytes what
// went to the model. ctx_stats counts the calls that are a tool's and not
// its own (CALLS below), and what a session's agent (or subagent) kept
// out is what it made less what it sent, never below zero; a project's is
// the sum of its sessions'. magpie adds the projects up. Its tokens are
// context-mode's own estimate, bytes / 4 (STATS_BYTES_PER_TOKEN), made on
// the page.
//
// It only reads: each database is opened as sqlitedb.OpenReadOnly says,
// so nothing is written or added in context-mode's folder. A database
// that can't be read makes the whole count unknown, never smaller.

// CtxModeStats is what context-mode kept out, over every project.
type CtxModeStats struct {
	Calls int64 `json:"calls"`
	// Produced is the bytes its tools made, Returned the bytes sent to the
	// model, Saved those kept out (as ctx_stats counts them)
	Produced int64 `json:"produced"`
	Returned int64 `json:"returned"`
	Saved    int64 `json:"saved"`
	Projects int   `json:"projects"`
	// Last is the last call, Unix ms
	Last int64 `json:"last,omitempty"`
	// Days are what it kept out each day it ran, oldest first
	Days []CtxModeDay `json:"days,omitempty"`
	// Agents are what it kept out for each agent, by magpie's agent kind
	// (context-mode's claude-code is claude)
	Agents map[string]CtxModeUse `json:"agents,omitempty"`
}

// CtxModeDay is one day's calls.
type CtxModeDay struct {
	Date     string `json:"date"` // 2006-01-02, local
	Calls    int64  `json:"calls"`
	Produced int64  `json:"produced"`
	Saved    int64  `json:"saved"`
}

// CtxModeUse is one agent's calls.
type CtxModeUse struct {
	Calls int64 `json:"calls"`
	Saved int64 `json:"saved"`
	Last  int64 `json:"last,omitempty"`
}

// ctxDataRoot is where context-mode keeps its databases.
func ctxDataRoot() string {
	if d := os.Getenv("CONTEXT_MODE_DATA_DIR"); d != "" {
		return d
	}
	return filepath.Join(home(), ".context-mode")
}

// ctxCalls is ctx_stats' CALLS: a tool's calls, not its cost rows or
// ctx_stats itself.
const ctxCalls = "tool IS NOT NULL AND kind <> 'cost' AND tool <> 'ctx_stats'"

var ctxStatsMemo struct {
	sync.Mutex
	stamp string
	stats *CtxModeStats
}

// ReadCtxModeStats reads what context-mode kept out. No data folder, or
// one with no database in it, is nothing kept out yet; any database that
// can't be read is an error. A count is read again only when a database
// changed; a failure is tried again on the next read.
func ReadCtxModeStats() (*CtxModeStats, error) {
	dbs, stamp, err := ctxDatabases(ctxDataRoot())
	if err != nil {
		return nil, err
	}
	ctxStatsMemo.Lock()
	defer ctxStatsMemo.Unlock()
	if ctxStatsMemo.stats != nil && ctxStatsMemo.stamp == stamp {
		return ctxStatsMemo.stats, nil
	}
	s, err := readCtxStats(dbs)
	if err != nil {
		ctxStatsMemo.stats = nil
		return nil, err
	}
	ctxStatsMemo.stamp, ctxStatsMemo.stats = stamp, s
	return s, nil
}

// ctxDatabases are the projects' databases under root, and a stamp of
// their files that changes when any of them does.
func ctxDatabases(root string) (dbs []string, stamp string, err error) {
	dir := filepath.Join(root, "projects")
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("can't read %s: %w", dir, err)
	}
	var b strings.Builder
	b.WriteString(dir)
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name(), "context.db")
		fi, err := os.Stat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue // a project folder with no database (yet): nothing to count
		}
		if err != nil {
			return nil, "", fmt.Errorf("can't read %s: %w", p, err)
		}
		dbs = append(dbs, p)
		fmt.Fprintf(&b, "|%s %d %d", p, fi.Size(), fi.ModTime().UnixNano())
		// the WAL holds what isn't in the file yet; the -shm index changes
		// as readers come and go, magpie's included, so it isn't stamped
		if fi, err := os.Stat(p + "-wal"); err == nil {
			fmt.Fprintf(&b, " wal %d %d", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return dbs, b.String(), nil
}

// ctxSlot is what one session's agent did in one quarter hour (every
// time zone is a whole number of them from UTC, so each falls in one
// local day).
type ctxSlot struct {
	slot                  int64
	session, agent, sub   string
	calls, made, returned int64
	last                  int64
}

func readCtxStats(dbs []string) (*CtxModeStats, error) {
	s := &CtxModeStats{}
	type group struct{ session, agent, sub string }
	type dayGroup struct {
		date string
		group
	}
	type sums struct{ calls, made, returned int64 }
	groups := map[group]*sums{}
	days := map[dayGroup]*sums{}
	agentLast := map[string]int64{}
	for _, p := range dbs {
		slots, err := readCtxDB(p)
		if err != nil {
			return nil, err
		}
		s.Projects++
		// a session id is context-mode's own, so two projects' never meet;
		// the project still goes in the key, as ctx_stats counts each
		// project apart
		for _, h := range slots {
			g := group{p + "\x00" + h.session, h.agent, h.sub}
			x := groups[g]
			if x == nil {
				x = &sums{}
				groups[g] = x
			}
			x.calls += h.calls
			x.made += h.made
			x.returned += h.returned
			d := dayGroup{time.UnixMilli(h.slot * 900_000).Local().Format("2006-01-02"), g}
			y := days[d]
			if y == nil {
				y = &sums{}
				days[d] = y
			}
			y.calls += h.calls
			y.made += h.made
			y.returned += h.returned
			s.Last = max(s.Last, h.last)
			agentLast[h.agent] = max(agentLast[h.agent], h.last)
		}
	}
	for g, x := range groups {
		saved := max(0, x.made-x.returned)
		s.Calls += x.calls
		s.Produced += x.made
		s.Returned += x.returned
		s.Saved += saved
		if s.Agents == nil {
			s.Agents = map[string]CtxModeUse{}
		}
		k := ctxAgentKind(g.agent)
		u := s.Agents[k]
		u.Calls += x.calls
		u.Saved += saved
		u.Last = max(u.Last, agentLast[g.agent])
		s.Agents[k] = u
	}
	byDate := map[string]*CtxModeDay{}
	for d, y := range days {
		day := byDate[d.date]
		if day == nil {
			day = &CtxModeDay{Date: d.date}
			byDate[d.date] = day
		}
		day.Calls += y.calls
		day.Produced += y.made
		day.Saved += max(0, y.made-y.returned)
	}
	for _, d := range byDate {
		s.Days = append(s.Days, *d)
	}
	sort.Slice(s.Days, func(i, j int) bool { return s.Days[i].Date < s.Days[j].Date })
	return s, nil
}

// ctxAgentKind is magpie's kind of context-mode's agent id.
func ctxAgentKind(id string) string {
	if id == "claude-code" {
		return "claude"
	}
	return id
}

// readCtxDB is one project's calls, by session, agent, subagent and quarter hour.
func readCtxDB(path string) ([]ctxSlot, error) {
	wal := sqlitedb.WALState(path)
	slots, err := readCtxDBOnce(path, wal)
	// context-mode started, or closed, while it was read: read it again
	// the way it is now
	if now := sqlitedb.WALState(path); err == nil && now != wal {
		slots, err = readCtxDBOnce(path, now)
	}
	if err != nil {
		return nil, fmt.Errorf("can't read context-mode's %s: %w", path, err)
	}
	return slots, nil
}

func readCtxDBOnce(path string, wal sqlitedb.WAL) ([]ctxSlot, error) {
	db, done, err := sqlitedb.OpenReadOnly(path, wal)
	if err != nil {
		return nil, err
	}
	defer done()
	cols, err := ctxColumns(db, "events")
	if err != nil {
		return nil, err
	}
	for _, c := range []string{"session_id", "agent", "tool", "kind", "sandbox_bytes", "returned_bytes", "created_at"} {
		if !slices.Contains(cols, c) {
			return nil, fmt.Errorf("its events have no %s: not a context-mode database magpie knows", c)
		}
	}
	// subagent came in context-mode's schema 8: before it, every call is
	// its agent's own
	sub := "''"
	if slices.Contains(cols, "subagent") {
		sub = "COALESCE(subagent, '')"
	}
	rows, err := db.Query(`SELECT created_at / 900000 AS slot, session_id, agent, ` + sub + `, COUNT(*),
		COALESCE(SUM(sandbox_bytes), 0), COALESCE(SUM(returned_bytes), 0), COALESCE(MAX(created_at), 0)
		FROM events WHERE ` + ctxCalls + ` GROUP BY slot, session_id, agent, ` + sub)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ctxSlot
	for rows.Next() {
		var h ctxSlot
		if err := rows.Scan(&h.slot, &h.session, &h.agent, &h.sub, &h.calls, &h.made, &h.returned, &h.last); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ctxColumns are table's columns, none when there is no such table.
func ctxColumns(db *sql.DB, table string) ([]string, error) {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
