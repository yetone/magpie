package memdistill

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/memory"
)

// note saves a memory written in one conversation ("s1"), as the
// memories a test tidies together are: a tidy shows the model what may
// say the same thing, and a conversation's memories may (memory.Alike).
func note(t *testing.T, text, scope, origin string) *memory.Memory {
	t.Helper()
	return noteIn(t, "s1", text, scope, origin)
}

// noteIn saves a memory written in session ("" none).
func noteIn(t *testing.T, session, text, scope, origin string) *memory.Memory {
	t.Helper()
	k, st := memory.Fact, memory.Active
	if origin == memory.FromInferred {
		st = memory.Candidate
	}
	var src *memory.Source
	if session != "" {
		src = &memory.Source{Agent: "codex", Session: session}
	}
	m, _, err := memory.Save(memory.Input{Text: &text, Kind: &k, Scope: &scope, Status: &st}, origin, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func status(t *testing.T, id string) string {
	t.Helper()
	m, err := memory.Get(id)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return m.Status
}

// A tidy shows the model what may say the same thing (here one
// conversation's memories) under short names, the user's own marked fixed; what it names is merged or set
// aside, a name it wasn't shown is left out, and the user's own stays as
// written. What it did is kept, undone once.
func TestDreamTidiesAndUndoes(t *testing.T) {
	sb := newSandbox(t)
	a := note(t, "Ships on Tuesdays", memory.Global, memory.FromAgent)
	b := note(t, "Releases go out each Tuesday", memory.Global, memory.FromAgent)
	c := note(t, "Freeze until Nov 1", memory.Global, memory.FromInferred)
	u := note(t, "Use tabs", memory.Global, memory.FromUser)
	p := note(t, "Alone in its project", "project:github.com/a/b", memory.FromInferred)
	var asked []string
	cs, err := Dream(context.Background(), "auto/m", func(_ context.Context, model, _, system, user string) (string, error) {
		asked = append(asked, model+"\n"+user)
		return "Sure:\n```json\n" + `{"merge":[{"ids":["n1","n2","x9"],"text":"Releases ship on Tuesdays","kind":"FACT"}],"stale":[{"id":"n3","why":"date passed"},{"id":"n4"},{"id":"n99"}]}` + "\n```", nil
	})
	if err != nil || len(asked) != 1 || len(cs) != 2 {
		t.Fatalf("%v %d asked, %+v", err, len(asked), cs)
	}
	sent := asked[0]
	if !strings.HasPrefix(sent, "auto/m\n") || !regexp.MustCompile(`(?m)^n4 \| fact \| \d{4}-\d\d-\d\d \| used 0× \| fixed \| Use tabs$`).MatchString(sent) ||
		strings.Contains(sent, a.ID) || strings.Contains(sent, "Alone in its project") {
		t.Fatalf("sent:\n%s", sent)
	}
	if status(t, a.ID) != memory.Superseded || status(t, b.ID) != memory.Superseded || status(t, c.ID) != memory.Archived ||
		status(t, u.ID) != memory.Active || status(t, p.ID) != memory.Candidate {
		t.Fatal("wrong ones changed")
	}
	if m, _ := memory.Get(cs[0].Into); m == nil || m.Text != "Releases ship on Tuesdays" || m.Status != memory.Active {
		t.Fatalf("merged: %+v", m)
	}
	st, _ := Load()
	if !st.Dreamt.Equal(sb.at) || st.DreamModel != "auto/m" || len(st.Changes) != 2 || st.Changes[1].Why != "date passed" || st.DreamError != "" {
		t.Fatalf("state: %+v", st)
	}
	if n, err := Undo(); err != nil || n != 3 {
		t.Fatalf("undo: %d %v", n, err)
	}
	if status(t, a.ID) != memory.Active || status(t, b.ID) != memory.Active || status(t, c.ID) != memory.Candidate {
		t.Fatal("not undone")
	}
	if n, err := Undo(); err != nil || n != 0 {
		t.Fatalf("undone twice: %d %v", n, err)
	}
}

// A request that fails changes nothing and is kept to show; the tidy is
// due again. With no model there is nothing to ask with, and it says so.
func TestDreamFailureChangesNothing(t *testing.T) {
	newSandbox(t)
	a := note(t, "One", memory.Global, memory.FromInferred)
	note(t, "Two", memory.Global, memory.FromInferred)
	if _, err := SetDream(true); err != nil {
		t.Fatal(err)
	}
	if _, err := Dream(context.Background(), "", nil); err == nil || !strings.Contains(err.Error(), "no model") {
		t.Fatalf("no model: %v", err)
	}
	_, err := Dream(context.Background(), "a/m", func(context.Context, string, string, string, string) (string, error) {
		return "", errors.New("429: slow down")
	})
	if err == nil || status(t, a.ID) != memory.Candidate {
		t.Fatalf("%v", err)
	}
	st, _ := Load()
	if st.DreamError != "a/m: 429: slow down" || !st.Dreamt.IsZero() || len(st.Changes) != 0 {
		t.Fatalf("%+v", st)
	}
}

// A candidate distilled from a conversation and never reviewed is set
// aside after Unreviewed, with no model asked when nothing else could
// change.
func TestDreamSetsAsideUnreviewed(t *testing.T) {
	sb := newSandbox(t)
	old := sb.at.Add(-40 * 24 * time.Hour).Format(time.RFC3339)
	if err := os.WriteFile(memory.Path(), []byte(`{"version":1,"memories":[{"id":"m_old","text":"Old","kind":"fact","scope":"global","origin":"inferred","status":"candidate","created":"`+old+`","updated":"`+old+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cs, err := Dream(context.Background(), "", nil)
	if err != nil || len(cs) != 1 || cs[0].Why != memory.Unreviewed || status(t, "m_old") != memory.Archived {
		t.Fatalf("%+v %v", cs, err)
	}
}

// A tidy is due once a day from DreamHour local time, never before it
// was switched on.
func TestDreamsOnceANight(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, time.Local) }
	cases := []struct {
		s    State
		t    time.Time
		want bool
	}{
		{State{}, day(10, 4), false},
		{State{Dream: true, DreamSince: day(9, 14)}, day(10, 2), false},
		{State{Dream: true, DreamSince: day(9, 14)}, day(10, 4), true},
		{State{Dream: true, DreamSince: day(1, 14), Dreamt: day(10, 3).Add(time.Minute)}, day(10, 23), false},
		{State{Dream: true, DreamSince: day(1, 14), Dreamt: day(10, 3).Add(time.Minute)}, day(11, 3), true},
		{State{Dream: true, DreamSince: day(1, 14), Dreamt: day(8, 5)}, day(10, 1), true},
	}
	for i, c := range cases {
		if got := Dreams(c.s, c.t); got != c.want {
			t.Errorf("%d: %v, want %v", i, got, c.want)
		}
	}
}

// An import the user hasn't changed is tidied too: two that may say the
// same thing are shown the first night and merged, carrying the import's
// tags (#8754; before, an untouched import was never shown).
func TestDreamTidiesUntouchedImports(t *testing.T) {
	sb := newSandbox(t)
	imp := func(id, text string) *memory.Memory {
		return &memory.Memory{ID: id, Text: text, Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromImported, Status: memory.Active, Created: sb.at, Tags: []string{"claude-mem"}}
	}
	if n, err := memory.Import([]*memory.Memory{imp("m_cm1", "Releases ship to production every Tuesday"), imp("m_cm2", "Releases ship to production each Tuesday afternoon")}, nil); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	var asked []string
	cs, err := Dream(context.Background(), "a/m", func(_ context.Context, _, _, _, user string) (string, error) {
		asked = append(asked, user)
		return `{"merge":[{"ids":["n1","n2"],"text":"Releases ship on Tuesdays","kind":"fact"}],"stale":[]}`, nil
	})
	if err != nil || len(asked) != 1 || len(cs) != 1 || !strings.Contains(asked[0], "every Tuesday") {
		t.Fatalf("%v, asked %q, %+v", err, asked, cs)
	}
	if status(t, "m_cm1") != memory.Superseded || status(t, "m_cm2") != memory.Superseded {
		t.Fatal("not merged")
	}
	if m, _ := memory.Get(cs[0].Into); m == nil || m.Status != memory.Active || !slices.Contains(m.Tags, "claude-mem") {
		t.Fatalf("merged: %+v", m)
	}
}

// Two memories that may say the same thing are shown together however
// far apart they sit: before, a scope (and the imports, by id) went to
// the model in windows of 120, so two 126 memories apart were never
// compared (#8815). Only they
// are shown, the rest paired with nothing and too new to look at again.
// Undo puts them back.
func TestDreamComparesAcrossWindows(t *testing.T) {
	sb := newSandbox(t)
	sb.at = time.Now()
	imp := func(id, text string) *memory.Memory {
		return &memory.Memory{ID: id, Text: text, Kind: memory.Fact, Scope: memory.Global, Status: memory.Active, Created: sb.at, Updated: sb.at}
	}
	// imported, so the old sweep took them in id order: the pair 126 apart
	a := imp("m_a0", "Releases ship to production every Tuesday")
	b := imp("m_zz", "Releases ship to production each Tuesday afternoon")
	ms := []*memory.Memory{a}
	for i := range 125 {
		ms = append(ms, imp(fmt.Sprintf("m_f%d", i), fmt.Sprintf("Fact zq%dx holds", i)))
	}
	if n, err := memory.Import(append(ms, b), nil); n != 127 || err != nil {
		t.Fatal(n, err)
	}
	var asks []string
	cs, err := Dream(context.Background(), "a/m", func(_ context.Context, _, _, _, user string) (string, error) {
		asks = append(asks, user)
		var names []string
		for _, l := range strings.Split(user, "\n") {
			if strings.Contains(l, "Releases ship") {
				n, _, _ := strings.Cut(l, " ")
				names = append(names, n)
			}
		}
		if len(names) < 2 {
			return `{"merge":[],"stale":[]}`, nil
		}
		return fmt.Sprintf(`{"merge":[{"ids":[%q,%q],"text":"Releases ship to production every Tuesday afternoon","kind":"fact"}],"stale":[]}`, names[0], names[1]), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status(t, a.ID) != memory.Superseded || status(t, b.ID) != memory.Superseded || len(cs) != 1 {
		t.Fatalf("not merged across windows: %d requests, %+v", len(asks), cs)
	}
	if len(asks) != 1 || strings.Count(asks[0], " | fact | ") != 2 {
		t.Fatalf("shown more than the pair: %q", asks)
	}
	if n, err := Undo(); err != nil || n != 2 || status(t, a.ID) != memory.Active || status(t, b.ID) != memory.Active {
		t.Fatalf("undo: %d %v", n, err)
	}
	if m, err := memory.Get(cs[0].Into); err == nil {
		t.Fatalf("the merged one stays: %+v", m)
	}
}

// A library where nothing may say the same thing, written in the last
// month, costs no request: before, every window of every scope was one
// every night, whatever it held (#8815). The tidy still goes through.
func TestDreamNothingAlikeAsksNothing(t *testing.T) {
	sb := newSandbox(t)
	sb.at = time.Now()
	fillers(t, 300, sb.at)
	for _, text := range []string{"Coffee is brewed at nine", "The staging database lives in Frankfurt", "Prefers tabs over spaces"} {
		noteIn(t, "", text, memory.Global, memory.FromAgent)
	}
	cs, err := Dream(context.Background(), "a/m", func(context.Context, string, string, string, string) (string, error) {
		t.Error("a request with nothing alike")
		return "{}", nil
	})
	if st, _ := Load(); err != nil || len(cs) != 0 || !st.Dreamt.Equal(sb.at) || st.DreamError != "" {
		t.Fatalf("%v %+v %+v", err, cs, st)
	}
}

// What is due goes perAsk a request and SweepChunks requests a night;
// what is left is shown the next night, and what was shown isn't again
// until it is again old (a memory alone, last shown a month ago). A night
// that fails marks nothing shown.
func TestDreamCapsANightAndGoesOn(t *testing.T) {
	sb := newSandbox(t)
	sb.at = time.Now()
	defer func(n int) { perAsk = n }(perAsk)
	perAsk = 2
	if _, err := change(func(s *State) { s.SweepChunks = 2 }); err != nil {
		t.Fatal(err)
	}
	var ms []*memory.Memory
	for i := 1; i <= 6; i++ {
		at := sb.at.Add(-40*24*time.Hour + time.Duration(i)*time.Minute)
		ms = append(ms, &memory.Memory{ID: fmt.Sprintf("m_i%d", i), Text: fmt.Sprintf("Imported note %d", i), Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromImported, Status: memory.Active, Created: at, Updated: at})
	}
	if n, err := memory.Import(ms, nil); n != 6 || err != nil {
		t.Fatal(n, err)
	}
	night := func(fail bool) (shown string, asked int, err error) {
		t.Helper()
		_, err = Dream(context.Background(), "a/m", func(_ context.Context, _, _, _, user string) (string, error) {
			asked++
			if fail {
				return "", errors.New("429")
			}
			for i := 1; i <= 6; i++ {
				if strings.Contains(user, fmt.Sprintf("Imported note %d", i)) {
					shown += fmt.Sprint(i)
				}
			}
			return `{"merge":[],"stale":[]}`, nil
		})
		return shown, asked, err
	}
	if got, n, err := night(false); err != nil || got != "1234" || n != 2 {
		t.Fatalf("first night: %q in %d, %v", got, n, err)
	}
	if got, n, err := night(false); err != nil || got != "56" || n != 1 {
		t.Fatalf("second night: %q in %d, %v", got, n, err)
	}
	if got, n, err := night(false); err != nil || n != 0 {
		t.Fatalf("all shown: %q in %d, %v", got, n, err)
	}
	sb.at = sb.at.Add(31 * 24 * time.Hour)
	if _, _, err := night(true); err == nil {
		t.Fatal("failed night went through")
	}
	if got, n, err := night(false); err != nil || got != "1234" || n != 2 {
		t.Fatalf("a month on: %q in %d, %v", got, n, err)
	}
}

// A reply cut short, with no answer in it, marks nothing shown: the
// group is shown again the next night. Before, the sweep went on past
// it (#8815: 4 of 14 replies ended at the token cap with no text).
func TestDreamCutReplyShownAgain(t *testing.T) {
	newSandbox(t)
	note(t, "One", memory.Global, memory.FromAgent)
	note(t, "Two", memory.Global, memory.FromAgent)
	n := 0
	night := func(reply string) {
		t.Helper()
		if _, err := Dream(context.Background(), "a/m", func(context.Context, string, string, string, string) (string, error) {
			n++
			return reply, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	night("")
	night(`{"merge":[],"stale":[]}`)
	if n != 2 {
		t.Fatalf("cut short and answered: %d requests", n)
	}
	night(`{"merge":[],"stale":[]}`)
	if st, _ := Load(); n != 2 || len(st.Tidied) != 1 {
		t.Fatalf("answered, shown again: %d requests, %v", n, st.Tidied)
	}
}

// fillers imports n memories alike to nothing, written at.
func fillers(t *testing.T, n int, at time.Time) {
	t.Helper()
	var ms []*memory.Memory
	for i := range n {
		ms = append(ms, &memory.Memory{ID: fmt.Sprintf("m_f%d", i), Text: fmt.Sprintf("Fact zq%dx holds", i), Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromAgent, Status: memory.Active, Created: at, Updated: at})
	}
	if got, err := memory.Import(ms, nil); got != n || err != nil {
		t.Fatal(got, err)
	}
}
