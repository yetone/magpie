package provider

import "testing"

// A limit on conversations at once (gakiclin1 on X) is kept with the
// provider, within 0–MaxSessionsLimit, and 0 takes it off; a
// subscription's is kept with its picks and is every account's of it.
func TestSetSessions(t *testing.T) {
	signIn(t)
	if err := Save(Provider{ID: "or", Name: "OpenRouter", Key: "k", Models: []string{"m"}, Chat: "http://127.0.0.1:9/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := SetSessions("or", 3); err != nil {
		t.Fatal(err)
	}
	if p, err := Find("or"); err != nil || p.MaxSessions != 3 || p.SessionLimit() != 3 {
		t.Fatalf("after SetSessions 3: %+v %v", p, err)
	}
	for _, n := range []int{-1, MaxSessionsLimit + 1} {
		if err := SetSessions("or", n); err == nil {
			t.Fatalf("SetSessions %d was taken", n)
		}
	}
	if p, _ := Find("or"); p.MaxSessions != 3 {
		t.Fatalf("a refused limit changed it: %d", p.MaxSessions)
	}
	p, _ := Find("or")
	p.MaxSessions = 50000
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("or"); p.MaxSessions != MaxSessionsLimit {
		t.Fatalf("saved past the bound: %d", p.MaxSessions)
	}
	if err := SetSessions("or", 0); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("or"); p.MaxSessions != 0 || p.SessionLimit() != 0 {
		t.Fatalf("off: %d", p.MaxSessions)
	}

	if err := SetSessions("codex", 2); err != nil {
		t.Fatal(err)
	}
	if s, ok := storedPicks("codex"); !ok || s.MaxSessions != 2 {
		t.Fatalf("codex's picks: %+v", s)
	}
	n := 0
	for _, a := range All() {
		if a.ID == "codex" && a.Account != nil {
			n++
			if a.SessionLimit() != 2 {
				t.Fatalf("codex account %s: limit %d", a.Account.User, a.SessionLimit())
			}
		}
	}
	if n == 0 {
		t.Fatal("no codex account listed")
	}
}
