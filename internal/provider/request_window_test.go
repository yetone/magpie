package provider

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A limit on requests in a longer window (CryptoSarom on X) is kept with
// the provider, both halves or neither, each within its bound, and 0 0
// takes it off; a subscription's is kept with its picks and is every
// account's of it.
func TestSetWindow(t *testing.T) {
	signIn(t)
	if err := Save(Provider{ID: "or", Name: "OpenRouter", Key: "k", Models: []string{"m"}, Chat: "http://127.0.0.1:9/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := SetWindow("or", 100, 300); err != nil {
		t.Fatal(err)
	}
	is := func(when string, n, m int) {
		t.Helper()
		p, err := Find("or")
		if err != nil {
			t.Fatal(err)
		}
		ln, per := p.WindowLimit()
		if p.WindowRequests != n || p.WindowMinutes != m || ln != n || per != time.Duration(m)*time.Minute {
			t.Fatalf("%s: %d in %d minutes, limit %d in %s", when, p.WindowRequests, p.WindowMinutes, ln, per)
		}
	}
	is("after SetWindow 100 300", 100, 300)
	for _, bad := range [][2]int{{-1, 300}, {MaxWindowRequests + 1, 300}, {100, -1}, {100, MaxWindowMinutes + 1}, {100, 0}, {0, 300}} {
		if err := SetWindow("or", bad[0], bad[1]); err == nil {
			t.Fatalf("SetWindow %v was taken", bad)
		}
	}
	is("after refused ones", 100, 300)

	p, _ := Find("or")
	p.WindowRequests, p.WindowMinutes = 50000, 99999
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	is("saved past the bounds", MaxWindowRequests, MaxWindowMinutes)
	for _, half := range [][2]int{{100, 0}, {0, 300}} {
		p.WindowRequests, p.WindowMinutes = half[0], half[1]
		if err := Save(*p); err != nil {
			t.Fatal(err)
		}
		is("saved with one half", 0, 0)
	}
	if err := SetWindow("or", 5, 1); err != nil {
		t.Fatal(err)
	}
	is("the least window", 5, 1)
	if err := SetWindow("or", 0, 0); err != nil {
		t.Fatal(err)
	}
	is("off", 0, 0)

	if err := SetWindow("codex", 30, 60); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range All() {
		if a.ID == "codex" && a.Account != nil {
			n++
			if ln, per := a.WindowLimit(); ln != 30 || per != time.Hour {
				t.Fatalf("codex account %s: %d in %s", a.Account.User, ln, per)
			}
			// one made afresh by its sign-in carries no settings
			bare := Provider{ID: a.ID, Account: a.Account}
			if ln, per := bare.WindowLimit(); ln != 30 || per != time.Hour {
				t.Fatalf("codex account %s made afresh: %d in %s", a.Account.User, ln, per)
			}
		}
	}
	if n == 0 {
		t.Fatal("no codex account listed")
	}
}

// Nobody who sets no window gets one: a providers.json from before it is
// saved again without a word of it, and its other limits as they were.
func TestNoWindowIsNotWritten(t *testing.T) {
	signIn(t)
	if err := Save(Provider{ID: "or", Name: "OpenRouter", Key: "k", MaxRPM: 20, Models: []string{"m"}, Chat: "http://127.0.0.1:9/v1"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := SetSessions("or", 3); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{string(b), string(after)} {
		if strings.Contains(s, "window") {
			t.Fatalf("a window nobody set is written:\n%s", s)
		}
	}
	if !strings.Contains(string(after), `"maxRPM": 20`) {
		t.Fatalf("the other limit is gone:\n%s", after)
	}
}

func TestMinutesInWords(t *testing.T) {
	for m, want := range map[int]string{1: "1 minute", 30: "30 minutes", 60: "1 hour", 90: "90 minutes", 300: "5 hours",
		1440: "24 hours", 2880: "2 days", 3000: "50 hours", 10080: "7 days"} {
		if got := MinutesInWords(m); got != want {
			t.Errorf("MinutesInWords(%d) = %q, want %q", m, got, want)
		}
	}
}
