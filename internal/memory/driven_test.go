package memory

import (
	"slices"
	"testing"
	"time"
)

// What a program wrote, in every project it ran in, is tagged Automated
// and never suggested to hold everywhere; the same said by the user is
// suggested (#9006).
func TestDrivenNotSuggestedGlobal(t *testing.T) {
	for _, by := range []string{"sdk-cli", ""} {
		fresh(t)
		k := Fact
		for _, p := range []string{"project:a", "project:b"} {
			text, scope := "The staging host is stage-2.", p
			if _, _, err := Save(Input{Text: &text, Kind: &k, Scope: &scope}, FromInferred, &Source{Agent: "claude", Session: p, Quote: "stage-2", By: by}, nil); err != nil {
				t.Fatal(err)
			}
		}
		if got := suggested(t); len(got) != map[bool]int{true: 0, false: 1}[by != ""] {
			t.Errorf("by %q: suggested %+v", by, got)
		}
		for _, m := range all(t) {
			if slices.Contains(m.Tags, Automated) != (by != "") || m.Sources[0].By != by {
				t.Errorf("by %q: %s: tags %v, sources %+v", by, m.Scope, m.Tags, m.Sources)
			}
		}
	}
}

func all(t *testing.T) []*Memory {
	t.Helper()
	ms, _, err := All()
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// MarkDriven tags what a program wrote and gives its sources By, in
// inferred memories alone, and moves, archives or dates nothing.
func TestMarkDriven(t *testing.T) {
	at := fresh(t)
	k, g := Profile, Global
	mk := func(text, quote, origin string) *Memory {
		m, _, err := Save(Input{Text: &text, Kind: &k, Scope: &g}, origin, &Source{Agent: "claude", Session: "s", Quote: quote}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	bot := mk("The user is a release bot.", "you are the release bot", FromInferred)
	me := mk("The user speaks Chinese.", "answer in chinese", FromInferred)
	typed := mk("The user is a bot, they said.", "you are the release bot", FromUser)
	before := map[string]*Memory{}
	for _, m := range all(t) {
		c := *m
		before[m.ID] = &c
	}
	*at = at.Add(time.Hour)
	n, err := MarkDriven(func(s Source) string {
		if s.Quote == "you are the release bot" {
			return "scheduled"
		}
		return ""
	})
	if err != nil || n != 1 {
		t.Fatalf("tagged %d, %v", n, err)
	}
	for _, m := range all(t) {
		b := before[m.ID]
		if m.Scope != b.Scope || m.Status != b.Status || m.Text != b.Text || !m.Updated.Equal(b.Updated) {
			t.Errorf("%s changed: %+v, was %+v", m.Text, m, b)
		}
		tagged := slices.Contains(m.Tags, Automated)
		if tagged != (m.ID == bot.ID) {
			t.Errorf("%s: tagged %v", m.Text, tagged)
		}
		if m.ID == typed.ID && m.Sources[0].By != "" || m.ID == me.ID && m.Sources[0].By != "" {
			t.Errorf("%s: by %q", m.Text, m.Sources[0].By)
		}
	}
	if n, err := MarkDriven(func(Source) string { return "" }); err != nil || n != 0 {
		t.Fatalf("again: tagged %d, %v", n, err)
	}
}
