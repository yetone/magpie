package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A group's week of turns: how many moved up and down, and how many
// requests one that moved up stayed on the strong member, to the request
// that moved it down or to its end; another group's turns, and those
// before the week, left out; read again from the file after a restart.
func TestGroupMoves(t *testing.T) {
	fresh(t)
	moves.forget()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	add := func(ago time.Duration, s moveSample) {
		s.At = now.Add(-ago).Unix()
		moves.add("g", s, now.Add(-ago))
	}
	add(storeWeek+time.Minute, moveSample{Reqs: 9, Up: 2})  // before the week
	add(5*time.Minute, moveSample{Reqs: 3})                 // never moved
	add(4*time.Minute, moveSample{Reqs: 8, Up: 2, Down: 5}) // up for 3, then down
	add(3*time.Minute, moveSample{Reqs: 6, Up: 3})          // up for the rest: 4
	add(2*time.Minute, moveSample{Reqs: 7, Down: 4})        // began hard, down
	add(time.Minute, moveSample{Reqs: 20, Up: 1})           // up from its start: 20
	moves.add("other", moveSample{At: now.Unix(), Reqs: 4, Up: 1}, now)
	want := Moves{Turns: 5, Up: 3, Down: 2, UpFor: 4, UpP95: 20, Back: 1}
	if got, ok := GroupMoves("g", now); !ok || got != want {
		t.Fatalf("%+v %v, want %+v", got, ok, want)
	}
	moves.forget()
	if got, ok := GroupMoves("g", now); !ok || got != want {
		t.Fatalf("after a restart: %+v %v", got, ok)
	}
	if b, err := os.ReadFile(filepath.Join(HistoryDir(), movesFile)); err != nil || !strings.Contains(string(b), `"n":8,"u":2,"d":5`) {
		t.Fatalf("%s %v", b, err)
	}
	if _, ok := GroupMoves("none", now); ok {
		t.Fatal("a group with no turns")
	}
	moves.add("still", moveSample{At: now.Unix(), Reqs: 3}, now)
	if got, ok := GroupMoves("still", now); ok {
		t.Fatalf("a group none of whose turns moved: %+v", got)
	}
	noteMoves("g", turnRule{}, now) // not counted from its start
	if n := len(moves.week("g", now)); n != 5 {
		t.Fatalf("%d turns", n)
	}
}

// Through the gateway: a turn that started on the easy member, moved up
// at its second request, came back down at its fourth and ended at its
// fifth is counted as the next turn begins, once (the agent sending the
// new turn's first request again is the same turn), and so is a turn
// that never moved.
func TestRuleNotesMoves(t *testing.T) {
	s, c, now, _ := smartRuled(t, "")
	priceSmall(t)
	moves.forget()
	c.set("2", 0)
	words := "make the tests pass"
	fail := "--- FAIL: TestParse\npanic: runtime error: index out of range [3]\n\ngoroutine 7 [running]:\nmain.parse(/src/a.go:12)"
	again := strings.Replace(fail, "[3]", "[4]", 1)
	clean := [][2]string{{"go test ./...", "ok  \texample.com/a\t0.011s"}, {"go test -count=1 ./...", "ok  \texample.com/a\t0.012s"}, {"cat a.go", "package main"}, {"sed -i 's/4/5/' a.go", ""}}
	rounds := [][2]string{{"go test ./...", fail}, {"cat a.go", "package main"}, {"go test ./...", again}}
	steps := []struct {
		body, from string
	}{
		{toolChat(words), "ka"},
		{toolChat(words, rounds...), "kb"}, // stuck: up
		{toolChat(words, append(rounds, [2]string{"sed -i 's/3/4/' a.go", ""})...), "kb"},
		{toolChat(words, append(append(rounds, [2]string{"sed -i 's/3/4/' a.go", ""}), clean...)...), "ka"}, // settled: down
		{toolChat(words, append(append(append(rounds, [2]string{"sed -i 's/3/4/' a.go", ""}), clean...), [2]string{"go test ./...", "ok"})...), "ka"},
	}
	for i, st := range steps {
		if out, r := postOK(t, s, "cc", st.body); !strings.Contains(out, "from "+st.from) {
			t.Fatalf("request %d: %s %+v", i+1, out, r.Rule)
		}
	}
	if _, ok := GroupMoves("r", now()); ok {
		t.Fatal("counted before the turn ended")
	}
	last := steps[len(steps)-1].body
	next := strings.TrimSuffix(last, "]}") + `,{"role":"assistant","content":"done"},{"role":"user","content":"thanks, now add a doc comment"}]}`
	postOK(t, s, "cc", next)
	postOK(t, s, "cc", next) // the agent sent it again
	want := Moves{Turns: 1, Up: 1, Down: 1, UpFor: 2, UpP95: 2, Back: 1}
	if got, ok := GroupMoves("r", now()); !ok || got != want {
		t.Fatalf("%+v %v, want %+v", got, ok, want)
	}
	third := strings.TrimSuffix(next, "]}") + `,{"role":"assistant","content":"added"},{"role":"user","content":"and a line in the README"}]}`
	postOK(t, s, "cc", third)
	got := moves.week("r", now())
	if len(got) != 2 || got[0].Reqs != 5 || got[0].Up != 2 || got[0].Down != 4 || got[1].Reqs != 1 || got[1].Up != 0 || got[1].Down != 0 {
		t.Fatalf("%+v", got)
	}
}
