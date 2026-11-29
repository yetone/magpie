package gateway

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A message says the reply before went wrong in each language magpie
// speaks, or asks the same again; a new ask that only mentions an old
// failure, a "go on" said twice, a "no problem" and a "different file"
// don't.
func TestCorrects(t *testing.T) {
	before := "make the parser tests pass please"
	for _, s := range []string{
		"still failing", "That didn’t work", "it doesn't work", "no, use the other config", "Nope.", "wrong file",
		"same error as before", "you missed the second case", "Try again",
		"还是不行", "不对，应该用 v2", "又报错了", "还是一样的问题", "不是这样的",
		"還是不行", "錯了", "沒解決",
		"まだ動かない", "違います、そっちじゃない", "同じエラーが出ます",
		"Funktioniert immer noch nicht", "das ist falsch", "Nein, die andere Datei",
		before, "  Make the parser   tests pass please ",
	} {
		if !corrects(s, before) {
			t.Errorf("%q: not a correction", s)
		}
	}
	long := "Now add a cache to the lexer as well, keyed by file. " + strings.Repeat("Keep it small. ", 12) + "The old one didn't work because of the key."
	for _, s := range []string{
		"", "go on", "thanks, now add docs", "no problem, now the lexer", "notes for the release", "nowhere near done, keep going",
		"继续", "好的，下一步", "看一下别的文件", "違うファイルも見てください", "danke, weiter", long,
	} {
		if corrects(s, before) {
			t.Errorf("%q: a correction", s)
		}
	}
	if corrects("go on", "go on") {
		t.Error(`"go on" twice is asked again`)
	}
}

// Each member's turns of the week and how many were corrected, the most
// answered first; another group's, and those before the week, left out;
// read again from the file after a restart.
func TestGroupCorrections(t *testing.T) {
	fresh(t)
	corrections.forget()
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)
	noteTurn("g", "a/small", true, now.Add(-storeWeek-time.Minute)) // before the week
	for i, c := range []struct {
		m    string
		corr bool
	}{{"b/big", false}, {"a/small", true}, {"a/small", false}, {"a/small", true}, {"b/big", true}} {
		noteTurn("g", c.m, c.corr, now.Add(time.Duration(i-5)*time.Minute))
	}
	noteTurn("other", "b/big", true, now)
	noteTurn("g", "", true, now) // no member known: nothing
	want := []Corrected{{Member: "a/small", Turns: 3, Corrected: 2}, {Member: "b/big", Turns: 2, Corrected: 1}}
	if got := GroupCorrections("g", now); !slices.Equal(got, want) {
		t.Fatalf("%+v, want %+v", got, want)
	}
	if got := GroupCorrections("none", now); got != nil {
		t.Fatalf("a group with no turns: %+v", got)
	}
	corrections.forget()
	if got := GroupCorrections("g", now); !slices.Equal(got, want) {
		t.Fatalf("after a restart: %+v", got)
	}
	if b, err := os.ReadFile(filepath.Join(HistoryDir(), correctionsFile)); err != nil || !strings.Contains(string(b), `"m":"a/small","c":true`) {
		t.Fatalf("%s %v", b, err)
	}
}

// Through the gateway: as each turn begins, the member that answered the
// one before is counted, corrected when the new message says so; a retry
// of a turn's first request is the same turn, counted once, and a turn
// with nothing before it counts nobody.
func TestRuleNotesCorrections(t *testing.T) {
	s, c, now, _ := smartRuled(t, "")
	corrections.forget()
	said := []string{"rename the helper in parser.go"}
	turn := func(answer, from string) {
		t.Helper()
		c.set(answer, 0)
		out, _ := postOK(t, s, "cc", chat(said[0], said[1:], 0, ""))
		if !strings.Contains(out, "from "+from) {
			t.Fatalf("%q: %s, want from %s", said[len(said)-1], out, from)
		}
	}
	turn("2", "ka") // easy: a/small
	if got := GroupCorrections("r", now()); got != nil {
		t.Fatalf("the first turn: %+v", got)
	}
	said = append(said, "还是不行，测试还在报错")
	turn("1", "kb") // the correction is hard: b/big
	turn("1", "kb") // the agent sent it again
	said = append(said, "thanks, now add a doc comment")
	turn("2", "kb") // stays where the cache is
	want := []Corrected{{Member: "a/small", Turns: 1, Corrected: 1}, {Member: "b/big", Turns: 1}}
	if got := GroupCorrections("r", now()); !slices.Equal(got, want) {
		t.Fatalf("%+v, want %+v", got, want)
	}
	if n := len(corrections.week("r", now())); n != 2 {
		t.Fatalf("%d turns", n)
	}
}
