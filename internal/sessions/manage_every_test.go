package sessions

import (
	"cmp"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

// everyPage is rows from to to of every agent's sessions in one list.
func everyPage(from, to int) (rows []Managed, n int) {
	rows, n, _ = pageOf(EveryAgent, from, to)
	return rows, n
}

// byLast sorts rows as the page lists them.
func byLast(rows []Managed) {
	slices.SortStableFunc(rows, func(a, b Managed) int {
		return cmp.Or(b.Last.Compare(a.Last), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Agent, b.Agent))
	})
}

// TestEveryAgentInOneList: the list of every agent's sessions is each
// agent's own list put together by last activity, wherever a page begins
// and ends, each row with its subagents' spending, copies and branches.
func TestEveryAgentInOneList(t *testing.T) {
	changed := 0
	for seed := range uint64(2) {
		claude, codex := setup(t)
		w := &statsWorld{t: t, r: rand.New(rand.NewPCG(seed, 77)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
		for range 70 {
			w.change()
		}
		// asked first: nothing is read yet
		all, n := everyPage(0, 1<<30)
		want := append(ListAgent("claude"), ListAgent("codex")...)
		byLast(want)
		if len(want) < 16 || n != len(want) || !reflect.DeepEqual(all, want) {
			t.Fatalf("seed %d: %d rows of %d\n%+v\nthe agents' own %d\n%+v", seed, len(all), n, all, len(want), want)
		}
		for i := range want {
			if i > 0 && want[i].Agent != want[i-1].Agent {
				changed++
			}
		}
		for range 6 {
			from := w.r.IntN(len(want))
			to := from + 1 + w.r.IntN(5)
			if rows, _ := everyPage(from, to); !reflect.DeepEqual(rows, want[from:min(to, len(want))]) {
				t.Fatalf("seed %d: rows %d to %d\n%+v\nthe list's\n%+v", seed, from, to, rows, want[from:min(to, len(want))])
			}
		}
	}
	if changed < 5 {
		t.Fatalf("the agents' sessions aren't mixed (%d changes), nothing is shown", changed)
	}
}

// threeAgents writes n sessions of one file for each of Claude Code, Codex
// and Pi, their times taking turns, and gives the paths, newest first.
func threeAgents(t *testing.T, claude, codex string, n int) []string {
	t.Helper()
	start := time.Date(2026, 9, 21, 1, 0, 0, 0, time.UTC)
	pi := os.Getenv("PI_CODING_AGENT_DIR")
	var out []string
	write := func(path string, at time.Time, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		out = append(out, path)
	}
	for i := range n {
		id := fmt.Sprintf("%08x-0000-4000-8000-%012x", i+1, i+1)
		at := start.Add(time.Duration(3*i) * time.Minute)
		s := at.Format(time.RFC3339)
		write(filepath.Join(claude, "projects", "-work", id+".jsonl"), at, fmt.Sprintf(`{"type":"user","uuid":"u-%[1]s","sessionId":%[1]q,"timestamp":%[2]q,"cwd":"/work","message":{"role":"user","content":"hi"}}
{"type":"assistant","uuid":"a-%[1]s","parentUuid":"u-%[1]s","sessionId":%[1]q,"timestamp":%[2]q,"cwd":"/work","requestId":"r-%[1]s","message":{"id":"m-%[1]s","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5}}}
`, id, s))
		at = at.Add(time.Minute)
		s = at.Format(time.RFC3339)
		write(filepath.Join(codex, "sessions", "2026", "09", "21", "rollout-2026-09-21T01-00-00-"+id+".jsonl"), at, fmt.Sprintf(`{"timestamp":%[2]q,"type":"session_meta","payload":{"id":%[1]q,"timestamp":%[2]q,"cwd":"/work"}}
{"timestamp":%[2]q,"type":"turn_context","payload":{"model":"gpt-5","cwd":"/work"}}
{"timestamp":%[2]q,"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15},"total_token_usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}}
`, id, s))
		at = at.Add(time.Minute)
		s = at.Format(time.RFC3339)
		write(filepath.Join(pi, "sessions", "--work--", "2026-09-21T01-00-00-000Z_"+id+".jsonl"), at, fmt.Sprintf(`{"type":"session","version":3,"id":%[1]q,"timestamp":%[2]q,"cwd":"/work"}
{"type":"message","id":"u-%[1]s","parentId":null,"timestamp":%[2]q,"message":{"role":"user","content":[{"type":"text","text":"hi"}]}}
{"type":"message","id":"a-%[1]s","parentId":"u-%[1]s","timestamp":%[2]q,"message":{"role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"ok"}],"usage":{"input":10,"output":5,"cacheRead":0,"cacheWrite":0,"totalTokens":15}}}
`, id, s))
	}
	slices.Reverse(out)
	return out
}

// countReads counts the session files read from here on, by path.
func countReads(t *testing.T) (read func() []string) {
	t.Helper()
	var lock sync.Mutex
	seen := map[string]bool{}
	scanHook = func(p string, _ int64) {
		lock.Lock()
		defer lock.Unlock()
		seen[p] = true
	}
	t.Cleanup(func() { scanHook = nil })
	return func() []string {
		lock.Lock()
		defer lock.Unlock()
		var out []string
		for p := range seen {
			out = append(out, p)
		}
		clear(seen)
		return out
	}
}

// TestEveryAgentReadsThePageOnly: an open of the list of every agent's
// sessions with nothing read yet reads the files of the page it shows, not
// every session file of every agent, and one with nothing changed reads
// none.
func TestEveryAgentReadsThePageOnly(t *testing.T) {
	claude, codex := t.TempDir(), t.TempDir()
	setup(t)
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	Reset()
	files := threeAgents(t, claude, codex, 40)
	const limit = 10
	read := countReads(t)
	rows, n := everyPage(0, limit)
	if n != len(files) || len(rows) != limit {
		t.Fatalf("%d rows of %d, want %d of %d", len(rows), n, limit, len(files))
	}
	for i, r := range rows {
		if want := []string{"pi", "codex", "claude"}[i%3]; r.Agent != want || r.Path != files[i] || r.Tokens.sum() == 0 || r.Pending {
			t.Fatalf("row %d: %s %s, %d tokens, pending %v; want %s's %s", i, r.Agent, r.Path, r.Tokens.sum(), r.Pending, want, files[i])
		}
	}
	got := read()
	slices.Sort(got)
	want := slices.Clone(files[:limit])
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("%d of %d session files read for a page of %d:\n%v", len(got), len(files), limit, got)
	}
	everyPage(0, limit)
	if got := read(); len(got) != 0 {
		t.Fatalf("nothing changed, and %d files were read again: %v", len(got), got)
	}
	// the next page reads its own
	if rows, _ := everyPage(limit, 2*limit); len(rows) != limit || rows[0].Path != files[limit] {
		t.Fatalf("the second page: %+v", rows)
	}
	if got := read(); len(got) != limit {
		t.Fatalf("%d files read for the second page of %d", len(got), limit)
	}
}

// TestEveryAgentWhenAnOldSessionGoesOn: a session read long ago, at the
// bottom of the list, comes first once it has a new turn, and only its file
// is read for that.
func TestEveryAgentWhenAnOldSessionGoesOn(t *testing.T) {
	claude, codex := t.TempDir(), t.TempDir()
	setup(t)
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	Reset()
	files := threeAgents(t, claude, codex, 10)
	everyPage(0, len(files))
	oldest := files[len(files)-1]
	at := time.Date(2026, 9, 22, 1, 0, 0, 0, time.UTC)
	f, err := os.OpenFile(oldest, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(f, `{"type":"assistant","uuid":"later","sessionId":"00000001-0000-4000-8000-000000000001","timestamp":%q,"cwd":"/work","requestId":"later","message":{"id":"later","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5}}}
`, at.Format(time.RFC3339))
	if err := errors.Join(err, f.Close(), os.Chtimes(oldest, at, at)); err != nil {
		t.Fatal(err)
	}
	read := countReads(t)
	rows, _ := everyPage(0, 5)
	if rows[0].Path != oldest || !rows[0].Last.Equal(at) || rows[0].Pending || rows[1].Path != files[0] {
		t.Fatalf("first %s at %v (pending %v), then %s; want %s, then %s", rows[0].Path, rows[0].Last, rows[0].Pending, rows[1].Path, oldest, files[0])
	}
	if got := read(); !slices.Equal(got, []string{oldest}) {
		t.Fatalf("read %v, want only %s", got, oldest)
	}
}

// TestEveryAgentWhenFilesWereTouched: files copied or touched since their
// sessions' last turn say nothing of when that was. Such an open still
// reads no more than a page's rows an agent, says of what it didn't come to
// that it is still to read, and asked again comes to the agents' own order.
func TestEveryAgentWhenFilesWereTouched(t *testing.T) {
	claude, codex := t.TempDir(), t.TempDir()
	setup(t)
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	Reset()
	files := threeAgents(t, claude, codex, 40)
	now := time.Now()
	for i, p := range files { // the oldest session's file the newest
		at := now.Add(time.Duration(i-len(files)) * time.Second)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	const limit, agents = 5, 3
	read := countReads(t)
	asks := 0
	for {
		rows, n := everyPage(0, limit)
		if len(rows) != limit || n != len(files) {
			t.Fatalf("%d rows of %d", len(rows), n)
		}
		if got := read(); len(got) > agents*limit {
			t.Fatalf("one open read %d files, want at most %d", len(got), agents*limit)
		}
		pending := false
		for _, r := range rows {
			pending = pending || r.Pending
		}
		if asks++; asks == 1 && !pending {
			t.Fatal("rows not read yet don't say so")
		}
		if !pending {
			for i, r := range rows {
				if r.Path != files[i] {
					t.Fatalf("row %d is %s, want %s", i, r.Path, files[i])
				}
			}
			break
		}
		if asks > len(files) {
			t.Fatal("asked again and again, and never read")
		}
	}
}

// TestEveryAgentWhileFilesAreReadBehind: with more to read than the page
// waits for, its rows stand on a glance and say so, and are whole once
// read.
func TestEveryAgentWhileFilesAreReadBehind(t *testing.T) {
	claude, codex := t.TempDir(), t.TempDir()
	setup(t)
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	Reset()
	files := threeAgents(t, claude, codex, 10)
	was := quickBytes
	quickBytes = 1
	t.Cleanup(func() { quickBytes = was })
	const limit = 6
	rows, _ := everyPage(0, limit)
	for i, r := range rows {
		if r.Path != files[i] || !r.Pending {
			t.Fatalf("row %d: %s %s, pending %v", i, r.Agent, r.Path, r.Pending)
		}
	}
	behindRuns.Wait()
	rows, _ = everyPage(0, limit)
	for i, r := range rows {
		if r.Path != files[i] || r.Pending || r.Tokens.sum() == 0 {
			t.Fatalf("read, row %d: %s %s, pending %v, %d tokens", i, r.Agent, r.Path, r.Pending, r.Tokens.sum())
		}
	}
}
