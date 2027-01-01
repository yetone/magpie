package usage

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/testenv"
)

// feedWindowTest is a feed over the gateway's log and the session files
// as magpie reads them (no LogCalls), at a held clock.
func feedWindowTest(t *testing.T) time.Time {
	t.Helper()
	pageHome(t)
	settleLogClock(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	ResetFeedForTest()
	t.Cleanup(ResetFeedForTest)
	old := LogCalls
	LogCalls = nil
	t.Cleanup(func() { LogCalls = old })
	return now
}

type claudeTurn struct {
	at    time.Time
	input int
	req   string
}

// claudeFile writes a Claude Code transcript of session sid, one answer
// for each turn, last written at mod.
func claudeFile(t *testing.T, sid string, mod time.Time, turns ...claudeTurn) string {
	t.Helper()
	var lines []string
	for i, c := range turns {
		at := c.at.UTC()
		req := ""
		if c.req != "" {
			req = fmt.Sprintf(`"requestId":%q,`, c.req)
		}
		lines = append(lines,
			fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"go on"},"uuid":"u%d","timestamp":%q,"parentUuid":null,"isSidechain":false,"cwd":"/Users/me/proj","sessionId":%q,"userType":"external","entrypoint":"cli","version":"2.1.0"}`,
				i, at.Add(-15*time.Second).Format(time.RFC3339Nano), sid),
			fmt.Sprintf(`{"type":"assistant","uuid":"a%d",%s"timestamp":%q,"message":{"id":"msg_%s_%d","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"end_turn","stop_sequence":null,"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d,"output_tokens":3,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}},"parentUuid":"u%d","isSidechain":false,"cwd":"/Users/me/proj","sessionId":%q,"userType":"external","entrypoint":"cli","version":"2.1.0"}`,
				i, req, at.Format(time.RFC3339Nano), sid[:8], i, c.input, i, sid))
	}
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-Users-me-proj")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, sid+".jsonl")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, mod, mod); err != nil {
		t.Fatal(err)
	}
	return file
}

// feedDrain reads every page from cursor on.
func feedDrain(t *testing.T, cursor string, limit int) ([]FeedItem, string) {
	t.Helper()
	var items []FeedItem
	for {
		p := feedRead(t, cursor, limit)
		items = append(items, p.Items...)
		cursor = p.Next
		if !p.More {
			return items, cursor
		}
	}
}

// feedAgrees checks that the feed's rows are the whole ledger's: the same
// ids, at the same versions, and its index by time of exactly them.
func feedAgrees(t *testing.T, step string) {
	t.Helper()
	rows := LedgerOfAt(All, Filter{}, Clock()).Rows
	want := map[string]uint64{}
	seen := map[string]int{}
	for i := range rows {
		r := &rows[i]
		k := feedKey(r)
		want[feedID(k, seen[k])] = feedVersion(r)
		seen[k]++
	}
	feed.Lock()
	defer feed.Unlock()
	got := map[string]uint64{}
	for id, e := range feed.entries {
		if !e.gone {
			got[id] = e.ver
		}
	}
	if !maps.Equal(got, want) {
		var only, stale []string
		for id, v := range got {
			if w, ok := want[id]; !ok {
				only = append(only, id)
			} else if w != v {
				stale = append(stale, id)
			}
		}
		var missing []string
		for id := range want {
			if _, ok := got[id]; !ok {
				missing = append(missing, id)
			}
		}
		t.Fatalf("%s: the feed holds %d rows, the ledger %d: %d not in the ledger, %d missing, %d at another version", step, len(got), len(want), len(only), len(missing), len(stale))
	}
	var timed []string
	for i, x := range feed.byTime {
		if i > 0 && feed.byTime[i-1].t > x.t {
			t.Fatalf("%s: byTime out of order at %d", step, i)
		}
		timed = append(timed, x.id)
	}
	slices.Sort(timed)
	if ids := slices.Sorted(maps.Keys(want)); !slices.Equal(timed, ids) {
		t.Fatalf("%s: byTime holds %d ids, the ledger %d rows", step, len(timed), len(ids))
	}
}

// saltbo (#8752): a change read the whole ledger again, every call of the
// history, for one new call. A read after a change reads what changed:
// its allocations don't grow with the history.
func TestFeedAfterAChangeReadsWhatChanged(t *testing.T) {
	var allocs [2]float64
	for i, n := range []int{10, 4000} {
		feedWindowTest(t)
		historyLog(t, n)
		_, cursor := feedDrain(t, FeedStart, 500)
		k := 0
		allocs[i] = testenv.AllocsPerRun(5, func() {
			k++
			Append(Record{Time: Clock().Add(-time.Duration(k) * time.Millisecond), Agent: "codex", Provider: "relay", Model: "m", Session: "s", Input: 7, Status: 200})
			p := feedRead(t, cursor, 100)
			if len(p.Items) != 1 || p.Items[0].Row.Input != 7 {
				t.Fatalf("%d rows: a call made since: %+v", n, p.Items)
			}
			cursor = p.Next
		})
		feedAgrees(t, fmt.Sprintf("%d rows", n))
	}
	t.Logf("a new call and its read: %.0f allocations over 10 rows, %.0f over 4000", allocs[0], allocs[1])
	if grown := allocs[1] - allocs[0]; grown > 4000 {
		t.Fatalf("a read after one new call over 4000 rows made %.0f allocations more than over 10: it read the whole ledger again", grown)
	}
}

// Each kind of change, read as what changed, leaves the feed as a read of
// the whole ledger would: the gateway's new call, a session file's new
// call, an old call mended, a session file gone, the gateway taking over
// a file's call. And pages read from the start, from a cursor far behind,
// are those of a read of the whole ledger.
func TestFeedWindowAgreesWithTheWholeLedger(t *testing.T) {
	now := feedWindowTest(t)
	historyLog(t, 1500)
	const a, b = "3c9a1f0e-5b2d-4e7a-8c6f-1d0e9b8a7c65", "7d1e2f3a-4b5c-4d6e-8f70-9a1b2c3d4e5f"
	monthAgo := now.AddDate(0, 0, -30)
	turnsA := []claudeTurn{{at: monthAgo, input: 11}, {at: monthAgo.Add(time.Minute), input: 12}, {at: monthAgo.Add(2 * time.Minute), input: 13}}
	claudeFile(t, a, monthAgo.Add(3*time.Minute), turnsA...)
	turnsB := []claudeTurn{{at: now.Add(-time.Hour), input: 21, req: "req_b0"}, {at: now.Add(-50 * time.Minute), input: 22, req: "req_b1"}}
	fileB := claudeFile(t, b, now.Add(-49*time.Minute), turnsB...)
	_, cursor := feedDrain(t, FeedStart, 300)
	feedAgrees(t, "the first read")
	head, _ := feedDrain(t, FeedStart, 300) // nothing changed: the same, and nothing told again
	if n := len(head); n != 1500+5 {
		t.Fatalf("the ledger has %d rows", n)
	}
	behind := feedRead(t, FeedStart, 3).Next

	step := func(name string, live, gone int) {
		t.Helper()
		items, next := feedDrain(t, cursor, 100)
		l, g := 0, 0
		for _, it := range items {
			if it.Gone {
				g++
			} else {
				l++
			}
		}
		if live >= 0 && l != live || gone >= 0 && g != gone {
			t.Fatalf("%s: %d live, %d gone: %+v", name, l, g, items)
		}
		feed.Lock()
		from := int64(feedAll)
		if feed.memo != nil {
			from = feed.memo.from
		}
		feed.Unlock()
		if from == feedAll {
			t.Fatalf("%s: the whole ledger was read", name)
		}
		feedAgrees(t, name)
		cursor = next
	}
	Append(Record{Time: now.Add(-30 * time.Second), Agent: "codex", Provider: "relay", Model: "m", Session: "s", Input: 7, Status: 200})
	step("the gateway's new call", 1, 0)
	turnsB = append(turnsB, claudeTurn{at: now.Add(-10 * time.Second), input: 23, req: "req_b2"})
	claudeFile(t, b, now.Add(-9*time.Second), turnsB...)
	step("a file's new call", 1, 0)
	turnsA[1].input = 99
	claudeFile(t, a, now.Add(-8*time.Second), turnsA...)
	step("an old call mended", 1, 0)
	Append(Record{Time: turnsB[1].at.Add(2 * time.Second), Agent: "claude", Provider: "p", Model: "claude-opus-5-5", Input: 22, Output: 3, Status: 200, Session: b, RequestID: "req_b1", Millis: 900})
	step("the gateway's record of a file's call", 1, 1)
	if err := os.Remove(fileB); err != nil {
		t.Fatal(err)
	}
	// its calls are kept (kept_calls.go): read again from a new source
	step("a file gone", -1, -1)

	// a reader far behind pages as a read of the whole ledger pages it
	window, _ := feedDrain(t, behind, 60)
	feed.Lock()
	seq := feed.seq
	feed.base, feed.scanned = nil, ""
	feed.Unlock()
	whole, _ := feedDrain(t, behind, 60)
	feed.Lock()
	told := feed.seq - seq
	feed.Unlock()
	if told != 0 {
		t.Fatalf("a read of the whole ledger told %d changes the reads of what changed hadn't", told)
	}
	if !reflect.DeepEqual(window, whole) {
		t.Fatalf("a reader behind: %d items from reads of what changed, %d from the whole ledger", len(window), len(whole))
	}
	feedAgrees(t, "the end")
}

// callPrint tells apart two calls that differ in any one field: a field
// added to sessions.Call or its Tokens and not hashed fails here.
func TestCallPrintHashesEveryField(t *testing.T) {
	var zero sessions.Call
	base := callPrint(&zero)
	var check func(v reflect.Value, path string)
	check = func(v reflect.Value, path string) {
		for i := range v.NumField() {
			f, name := v.Field(i), path+v.Type().Field(i).Name
			if v.Type().Field(i).Anonymous {
				check(f, name+".")
				continue
			}
			was := reflect.New(f.Type()).Elem()
			was.Set(f)
			switch f.Kind() {
			case reflect.String:
				f.SetString("x")
			case reflect.Int, reflect.Int64:
				f.SetInt(1)
			case reflect.Bool:
				f.SetBool(true)
			case reflect.Pointer:
				f.Set(reflect.New(f.Type().Elem()))
			case reflect.Struct:
				if f.Type() != reflect.TypeFor[time.Time]() {
					t.Fatalf("%s: a %s callPrint doesn't know", name, f.Type())
				}
				f.Set(reflect.ValueOf(time.Unix(1, 0)))
			default:
				t.Fatalf("%s: a %s callPrint doesn't know", name, f.Type())
			}
			if callPrint(&zero) == base {
				t.Errorf("callPrint doesn't hash %s", name)
			}
			f.Set(was)
		}
	}
	check(reflect.ValueOf(&zero).Elem(), "")
}
