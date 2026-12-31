package usage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// threadID is a thread's id as Codex makes one at at, its UUIDv7.
func threadID(at time.Time, n int) string {
	ms := at.UnixMilli()
	return fmt.Sprintf("%08x-%04x-7%03x-8000-%012x", ms>>16, ms&0xffff, n, n)
}

// settledReads is what reads the settled days (the Requests page, the
// heatmap, Codex's effort), each with how many chunks it paired.
type settledReads struct {
	t                    *testing.T
	session              string
	pages, heats, effort []int
}

func newSettledReads(t *testing.T) *settledReads {
	s := &settledReads{t: t}
	pageSplitting = func(n int) { s.pages = append(s.pages, n) }
	heatPairing = func(n int) { s.heats = append(s.heats, n) }
	effortPairing = func(n int) { s.effort = append(s.effort, n) }
	t.Cleanup(func() { pageSplitting, heatPairing, effortPairing = nil, nil, nil })
	s.restart()
	t.Cleanup(s.restart)
	return s
}

// restart drops what only this process keeps.
func (s *settledReads) restart() {
	requestCache.Lock()
	requestCache.parts, requestCache.pageOld, requestCache.pairs, requestCache.pages = nil, nil, nil, map[pageKey]RequestPage{}
	requestCache.heatParts, requestCache.heatOld, requestCache.heats = nil, nil, nil
	requestCache.Unlock()
	codexEffort.Lock()
	codexEffort.periods = map[Period]*effortEntry{}
	codexEffort.Unlock()
	codexEffortBuilding.Lock()
	effortOlds = map[Period]*effortOld{}
	codexEffortBuilding.Unlock()
}

type settledAnswer struct {
	Page   RequestPage
	In     RequestPage // the calls of one session, its subagents' too
	InHeat Heatmap
	Heat   Heatmap
	Effort map[string][]sessions.ModelEffort
}

// read starts again and asks each; most is the most chunks each paired.
func (s *settledReads) read() (got settledAnswer, most [3]int) {
	s.t.Helper()
	s.restart()
	from := [3]int{len(s.pages), len(s.heats), len(s.effort)}
	got = settledAnswer{Page: QueryPage(All, Filter{}, 0, 50), Heat: HeatmapOf(Filter{}), Effort: CodexModelEffort(All)}
	if s.session != "" {
		got.In, got.InHeat = QueryPage(All, Filter{Query: s.session}, 0, 50), HeatmapOf(Filter{Query: s.session})
	}
	for i, n := range [3][]int{s.pages, s.heats, s.effort} {
		for _, v := range n[from[i]:] {
			most[i] = max(most[i], v)
		}
	}
	return got, most
}

// cold is what each tells with nothing kept on disk.
func (s *settledReads) cold() settledAnswer {
	s.t.Helper()
	os.RemoveAll(dayFileDir())
	for _, p := range []string{pageDiskPath(), heatDiskPath(), effortDiskPath()} {
		if err := os.Remove(p); err != nil {
			s.t.Fatal(err)
		}
	}
	got, _ := s.read()
	return got
}

func (s *settledReads) below(when string, got, all [3]int) {
	s.t.Helper()
	for i, name := range []string{"the page", "the heatmap", "Codex's effort"} {
		if got[i] >= all[i] {
			s.t.Errorf("%s: %s paired %d chunks of %d", when, name, got[i], all[i])
		}
	}
}

func sameSettled(t *testing.T, when string, got, want settledAnswer) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		t.Errorf("%s:\n%s\ncounted again:\n%s", when, a, b)
	}
}

func writeThread(t *testing.T, id, source string, made, at time.Time, input int) string {
	t.Helper()
	path := filepath.Join(sessions.CodexDir(), "sessions", made.Format("2006/01/02"), "rollout-"+made.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
	writeCodexCall(t, path, id, id, source, "resp-"+id, "m", "low", at, input, 10)
	return path
}

func childOf(t *testing.T, parent string) string {
	t.Helper()
	b, err := json.Marshal(codexSpawn(parent))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// threadHistory is threads made 40, 20, 10 and 5 days ago and one made an
// hour ago, with a call each.
func threadHistory(t *testing.T) (now time.Time, ids []string) {
	pairAtOnce(t)
	pageHome(t)
	now = holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	for i, days := range []int{40, 20, 10, 5, 0} {
		at := now.AddDate(0, 0, -days).Add(-time.Hour)
		id := threadID(at, i)
		writeThread(t, id, `"vscode"`, at, at, 100+i)
		ids = append(ids, id)
	}
	return now, ids
}

// A new Codex thread, or a subagent an old one starts, leaves the settled
// days as counted: a start after one pairs only the last days' chunks, on
// the same day and on the next. Naming every thread there is, each start
// with one new since the last counted the whole history again (#2278).
func TestNewThreadKeepsSettledDays(t *testing.T) {
	now, ids := threadHistory(t)
	reads := newSettledReads(t)
	_, all := reads.read()

	writeThread(t, threadID(now.Add(-10*time.Minute), 10), `"vscode"`, now, now.Add(-9*time.Minute), 1)
	writeThread(t, threadID(now.Add(-8*time.Minute), 11), childOf(t, ids[1]), now, now.Add(-7*time.Minute), 2)
	got, n := reads.read()
	reads.below("two threads more", n, all)
	if got.Page.Total != 7 || len(got.Effort) != 7 {
		t.Fatalf("two threads more: %d requests, %d threads' effort", got.Page.Total, len(got.Effort))
	}
	sameSettled(t, "two threads more", got, reads.cold())

	now = holdClock(t, now.AddDate(0, 0, 1))
	writeThread(t, threadID(now.Add(-10*time.Minute), 12), `"vscode"`, now, now.Add(-9*time.Minute), 3)
	got, n = reads.read()
	reads.below("the next day", n, all)
	sameSettled(t, "the next day", got, reads.cold())
}

// What a settled call is counted under still names it: an old thread that
// turns out a subagent, and a new one whose rollout holds calls from before
// it was made, are counted again.
func TestThreadOfSettledCallNamed(t *testing.T) {
	now, ids := threadHistory(t)
	reads := newSettledReads(t)
	reads.session = ids[0]
	_, all := reads.read()
	old := now.AddDate(0, 0, -20).Add(-time.Hour)
	writeThread(t, ids[1], childOf(t, ids[0]), old, old, 101)
	got, n := reads.read()
	if n[0] < all[0] || n[1] < all[1] {
		t.Errorf("an old thread became a subagent: paired %v of %v", n, all)
	}
	if got.In.Total != 2 {
		t.Errorf("an old thread became a subagent: its session has %d requests", got.In.Total)
	}
	sameSettled(t, "an old thread became a subagent", got, reads.cold())

	for i, days := range []int{20, 3} { // of a settled chunk, and of a recent one
		id, at := threadID(now.Add(-10*time.Minute), 20+i), now.AddDate(0, 0, -days)
		writeThread(t, id, `"vscode"`, now, at, 7)
		reads.read()
		writeThread(t, id, childOf(t, ids[0]), now, at, 7)
		got, _ = reads.read()
		if got.In.Total != 3+i {
			t.Errorf("a new thread with a call %d days old became a subagent: its session has %d requests", days, got.In.Total)
		}
		sameSettled(t, fmt.Sprintf("a new thread with a call %d days old became a subagent", days), got, reads.cold())
	}
}

// Another rollout can tell of a thread too, one of today's calls alone: the
// file of its old call is as it was.
func TestThreadOfSettledCallToldElsewhere(t *testing.T) {
	for _, days := range []int{20, 3} { // of a settled chunk, and of a recent one
		now, ids := threadHistory(t)
		reads := newSettledReads(t)
		id := threadID(now.Add(-10*time.Minute), 30)
		reads.session = id
		writeThread(t, id, `"vscode"`, now, now.AddDate(0, 0, -days), 7)
		if was, _ := reads.read(); was.In.Total != 1 || was.In.Rows[0].SessionRole != "main" {
			t.Fatalf("%d days: %+v", days, was.In.Rows)
		}
		writeThread(t, id, childOf(t, ids[0]), now.Add(-time.Minute), now.Add(-time.Minute), 8)
		got, _ := reads.read()
		sameSettled(t, fmt.Sprintf("a new thread with a call %d days old told a subagent elsewhere", days), got, reads.cold())
	}
}

// A thread's parent is named with it: a row shows both.
func TestYoungParentNamed(t *testing.T) {
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.Local)
	child, parent, other := threadID(cut.AddDate(0, 0, -9), 1), threadID(cut.AddDate(0, 0, 2), 2), threadID(cut.AddDate(0, 0, 2), 3)
	sum := func(parentRole, otherRole string) string {
		h := sha256.New()
		hashCodexIdentities(h, map[string]sessions.CodexIdentity{
			child:  {ID: child, Role: "subagent", ParentSession: parent},
			parent: {ID: parent, Role: parentRole},
			other:  {ID: other, Role: otherRole},
		}, youngFrom(cut))
		return hex.EncodeToString(h.Sum(nil))
	}
	if sum("subagent", "main") == sum("unknown", "main") {
		t.Error("an old thread's new parent isn't named")
	}
	if sum("subagent", "main") != sum("subagent", "unknown") {
		t.Error("a new thread no old one names is")
	}
}

// Only a UUIDv7 made a day or more past the cut is young; the day's margin
// is for clocks apart, and any other id is named as before.
func TestYoungThread(t *testing.T) {
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.Local)
	from := youngFrom(cut)
	for _, c := range []struct {
		id   string
		want bool
	}{
		{threadID(cut.Add(48*time.Hour), 1), true},
		{threadID(cut.Add(24*time.Hour), 1), true},
		{threadID(cut.Add(24*time.Hour-time.Millisecond), 1), false},
		{threadID(cut.Add(-time.Hour), 1), false},
		{"ffffffff-ffff-4fff-8fff-ffffffffffff", false}, // a UUIDv4 says no time
		{"ffffffff-ffff-7", false},
		{"z", false},
		{"", false},
	} {
		if got := youngThread(c.id, from); got != c.want {
			t.Errorf("%q made from %q on: %v", c.id, from, got)
		}
	}
	if youngThread(threadID(cut.Add(48*time.Hour), 1), "") {
		t.Error("from none, a thread is young")
	}
}
