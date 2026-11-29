package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A group's card says how long its classifier kept its turns waiting in
// the week: the median and the 95th percentile of the turns it was asked
// for, another group's and those before the week left out, read again
// from the file after a restart and capped at storeKeep turns.
func TestGroupDeciding(t *testing.T) {
	fresh(t)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)
	noteDeciding("g", 99_999, now.Add(-storeWeek-time.Minute)) // before the week
	for i := 1; i <= 20; i++ {
		noteDeciding("g", int64(i*100), now.Add(time.Duration(i-21)*time.Minute))
	}
	noteDeciding("other", 5, now)
	want := Deciding{Turns: 20, Median: 1000, P95: 1900}
	if d, ok := GroupDeciding("g", now); !ok || d != want {
		t.Fatalf("%+v %v, want %+v", d, ok, want)
	}
	if _, ok := GroupDeciding("none", now); ok {
		t.Fatal("a group never asked has a wait")
	}
	// a week on, none of them
	if d, ok := GroupDeciding("g", now.Add(storeWeek+time.Hour)); ok {
		t.Fatalf("a week on: %+v", d)
	}
	// the app restarted: read from the file
	deciding.forget()
	if d, ok := GroupDeciding("g", now); !ok || d != want {
		t.Fatalf("after a restart: %+v %v", d, ok)
	}
	// the window of another process than the one serving reads the file
	// again once it changed; the serving one never does (its own is ahead)
	b, _ := os.ReadFile(filepath.Join(HistoryDir(), decidingFile))
	var by map[string][]decidingSample
	if err := json.Unmarshal(b, &by); err != nil {
		t.Fatal(err)
	}
	by["g"] = append(by["g"], decidingSample{At: now.Unix(), Ms: 3000})
	writeDeciding(t, by, time.Now().Add(time.Hour))
	if d, ok := GroupDeciding("g", now); !ok || d.Turns != 21 || d.P95 != 2000 {
		t.Fatalf("changed by another process: %+v %v", d, ok)
	}
	noteDeciding("g", 100, now)
	by["g"] = by["g"][:1]
	writeDeciding(t, by, time.Now().Add(2*time.Hour))
	if d, _ := GroupDeciding("g", now); d.Turns != 22 {
		t.Fatalf("the serving process read its file again: %+v", d)
	}
	// a busy group keeps its latest storeKeep
	for i := range storeKeep + 5 {
		noteDeciding("busy", int64(i), now)
	}
	if d, _ := GroupDeciding("busy", now); d.Turns != storeKeep || d.Median != 5+storeKeep/2-1 {
		t.Fatalf("busy: %+v", d)
	}
}

// A half-written or unreadable file is a week with no turns, and the next
// turn writes it whole again.
func TestGroupDecidingBadFile(t *testing.T) {
	fresh(t)
	deciding.forget()
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)
	if err := os.MkdirAll(HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(HistoryDir(), decidingFile), []byte(`{"g":[{"t":1,"ms":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if d, ok := GroupDeciding("g", now); ok {
		t.Fatalf("half a file: %+v", d)
	}
	noteDeciding("g", 420, now)
	deciding.forget()
	if d, ok := GroupDeciding("g", now); !ok || d.Turns != 1 || d.Median != 420 {
		t.Fatalf("written again: %+v %v", d, ok)
	}
	left, _ := filepath.Glob(filepath.Join(HistoryDir(), decidingFile+".*"))
	if len(left) > 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

// A smart group's turn adds the classifier's wait to the group's week
// once, when the turn begins: its tool rounds don't ask it again.
func TestRuleNotesDeciding(t *testing.T) {
	s, c, now, _ := smartRuled(t, "")
	deciding.forget()
	c.mu.Lock()
	c.wait = 60 * time.Millisecond
	c.mu.Unlock()
	c.set("1", 0)
	words := "refactor the parser into two files"
	_, r := postOK(t, s, "cc", toolChat(words))
	if r.Rule == nil || r.Rule.Classified == nil || r.Rule.Classified.Ms < 60 {
		t.Fatalf("%+v", r.Rule)
	}
	postOK(t, s, "cc", toolChat(words, [2]string{"cat parser.go", "package parser"}))
	// the same message in another conversation: an answer given before,
	// which took no asking
	if _, r2 := postOK(t, s, "cc2", toolChat(words)); r2.Rule == nil || r2.Rule.Classified == nil || !r2.Rule.Classified.Cached {
		t.Fatalf("not cached: %+v", r2.Rule)
	}
	d, ok := GroupDeciding("r", now())
	if !ok || d.Turns != 1 || d.Median < 60 || d.Median != int64(r.Rule.Classified.Ms) {
		t.Fatalf("one turn: %+v %v (route %d ms)", d, ok, r.Rule.Classified.Ms)
	}
	b, err := os.ReadFile(filepath.Join(HistoryDir(), decidingFile))
	if err != nil || !strings.Contains(string(b), `"r":[{"t":`) {
		t.Fatalf("%s %v", b, err)
	}
}

func writeDeciding(t *testing.T, by map[string][]decidingSample, at time.Time) {
	t.Helper()
	b, _ := json.Marshal(by)
	p := filepath.Join(HistoryDir(), decidingFile)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}
