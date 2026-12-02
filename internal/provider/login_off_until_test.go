package provider

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// holdOffClock holds the clock a timed stop is measured against at *now.
func holdOffClock(t *testing.T, now *time.Time) {
	t.Helper()
	old := offClock
	offClock = func() time.Time { return *now }
	t.Cleanup(func() { offClock = old })
}

// savedOf is the saved account of agent named user, as logins.json has it.
func savedOf(t *testing.T, agent, user string) savedLogin {
	t.Helper()
	b, err := os.ReadFile(loginsPath())
	if err != nil {
		t.Fatal(err)
	}
	var ls []savedLogin
	if err := json.Unmarshal(b, &ls); err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		if l.Agent == agent && strings.EqualFold(l.User, user) {
			return l
		}
	}
	t.Fatalf("no saved %s %s in %s", agent, user, b)
	return savedLogin{}
}

func usersOn(p *Provider) []string {
	var out []string
	for _, a := range p.AccountsOn() {
		out = append(out, a.Account.User)
	}
	return out
}

// infiniter on Discord: an account whose month's free allowance is spent
// is stopped for seven days, and is used again by itself after them —
// routing passes it over until then, and takes it again at the time.
func TestTimedOffComesBack(t *testing.T) {
	signIn(t)
	now := time.Date(2026, 12, 2, 23, 30, 0, 0, time.UTC)
	holdOffClock(t, &now)
	saveLogins(t, savedLogin{Agent: "codex", User: "spent@example.com", Auth: json.RawMessage(`{}`), On: true})
	p, err := Find("codex")
	if err != nil || p.Account == nil {
		t.Fatalf("codex: %+v %v", p, err)
	}
	if got := usersOn(p); len(got) != 2 {
		t.Fatalf("before: %v", got)
	}

	until := now.Add(7 * 24 * time.Hour)
	if err := SetLoginOffFor("codex", "spent@example.com", until); err != nil {
		t.Fatal(err)
	}
	// kept with the account, as the time it is
	if s := savedOf(t, "codex", "spent@example.com"); s.On || s.OffUntil != until.Format(time.RFC3339) {
		t.Fatalf("saved %+v", s)
	}
	check := func(when string, on bool) {
		t.Helper()
		got := usersOn(p)
		if (len(got) == 2) != on || len(got) == 0 || got[0] != "me@example.com" {
			t.Fatalf("%s: accounts on %v, want spent@ on %v", when, got, on)
		}
		for _, l := range Logins("codex") {
			if l.User != "spent@example.com" {
				continue
			}
			if l.On != on || on != (l.OffUntil == nil) || !on && !l.OffUntil.Equal(until) {
				t.Fatalf("%s: listed %+v (off until %v)", when, l, l.OffUntil)
			}
		}
	}
	check("stopped", false)
	now = until.Add(-time.Second)
	check("a second before", false)
	if wakeTimedOff() {
		t.Fatal("woken before its time")
	}

	now = until
	check("at its time", true)
	// and written so, once
	if !wakeTimedOff() {
		t.Fatal("not written as on")
	}
	if s := savedOf(t, "codex", "spent@example.com"); !s.On || s.OffUntil != "" {
		t.Fatalf("written %+v", s)
	}
	if wakeTimedOff() {
		t.Fatal("written twice")
	}
	check("after", true)
}

// Turned off, or on, by hand while stopped for a while: the time is gone,
// and off stays off.
func TestTimedOffTurnedByHand(t *testing.T) {
	signIn(t)
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	holdOffClock(t, &now)
	saveLogins(t, savedLogin{Agent: "codex", User: "two@example.com", Auth: json.RawMessage(`{}`), On: true})
	if err := SetLoginOffFor("codex", "two@example.com", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := SetLoginOn("codex", "two@example.com", false); err != nil {
		t.Fatal(err)
	}
	if s := savedOf(t, "codex", "two@example.com"); s.On || s.OffUntil != "" {
		t.Fatalf("off by hand: %+v", s)
	}
	now = now.Add(2 * time.Hour)
	if wakeTimedOff() || savedOf(t, "codex", "two@example.com").On {
		t.Fatal("an account turned off by hand came back")
	}
	if err := SetLoginOffFor("codex", "two@example.com", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := SetLoginOn("codex", "two@example.com", true); err != nil {
		t.Fatal(err)
	}
	if s := savedOf(t, "codex", "two@example.com"); !s.On || s.OffUntil != "" {
		t.Fatalf("on by hand: %+v", s)
	}
}

// A time that doesn't read is reached: the account was on before it was
// stopped, and is never left off for good by a value no one can see.
func TestTimedOffUnreadTimeIsOn(t *testing.T) {
	signIn(t)
	saveLogins(t, savedLogin{Agent: "codex", User: "odd@example.com", Auth: json.RawMessage(`{}`), OffUntil: "next tuesday"})
	p, _ := Find("codex")
	if got := usersOn(p); len(got) != 2 {
		t.Fatalf("accounts on %v", got)
	}
	// any write from here keeps it on: the next one of the agent's own
	// list, else the loop's
	wakeTimedOff()
	if s := savedOf(t, "codex", "odd@example.com"); !s.On || s.OffUntil != "" {
		t.Fatalf("not written as on: %+v", s)
	}
}

// The account the agent is signed in to is paused for a while, the agent
// staying signed in to it; after it, the gateway takes it again.
func TestTimedPauseOfOwn(t *testing.T) {
	signIn(t)
	now := time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)
	holdOffClock(t, &now)
	saveLogins(t, savedLogin{Agent: "codex", User: "other@example.com", Auth: json.RawMessage(`{}`), On: true})
	p, _ := Find("codex")
	until := now.Add(time.Hour)
	if err := SetLoginOffFor("codex", "me@example.com", until); err != nil {
		t.Fatal(err)
	}
	if !p.OwnPaused() || strings.Join(usersOn(p), ",") != "other@example.com" {
		t.Fatalf("paused: own paused %v, on %v", p.OwnPaused(), usersOn(p))
	}
	// magpie's next look at Codex's sign-in writes the account afresh
	// from it, and the time it is stopped until goes with it
	rememberLogins(true)
	if got := savedOf(t, "codex", "me@example.com").OffUntil; got != until.Format(time.RFC3339) {
		t.Fatalf("after a look at the sign-in, off until %q", got)
	}
	for _, l := range Logins("codex") {
		if l.User == "me@example.com" && (!l.Paused || l.OffUntil == nil || !l.OffUntil.Equal(until)) {
			t.Fatalf("listed %+v", l)
		}
	}
	now = until
	if p.OwnPaused() || len(usersOn(p)) != 2 {
		t.Fatalf("after: own paused %v, on %v", p.OwnPaused(), usersOn(p))
	}
	if !wakeTimedOff() || savedOf(t, "codex", "me@example.com").Paused {
		t.Fatal("not written as resumed")
	}
}

// A subscription whose accounts magpie lists beside the agent's own (a
// plugin's, Copilot, Gemini): the first stopped for a day hands first to
// the next, and is in use again after the day.
func TestTimedOffSideLogin(t *testing.T) {
	t.Cleanup(AntigravityBuiltinForTest())
	claudeHome(t)
	now := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	holdOffClock(t, &now)
	auth := func(r string) json.RawMessage {
		b, _ := json.Marshal(googleAuth{RefreshToken: r})
		return b
	}
	saveLogins(t,
		savedLogin{Agent: "antigravity", User: "a@x.com", Auth: auth("ra"), On: true, First: true},
		savedLogin{Agent: "antigravity", User: "b@x.com", Auth: auth("rb"), On: true})
	ForgetAccounts()
	until := now.Add(24 * time.Hour)
	if err := SetLoginOffFor("antigravity", "a@x.com", until); err != nil {
		t.Fatal(err)
	}
	ForgetAccounts()
	ls := Logins("antigravity")
	if len(ls) != 2 || ls[0].User != "b@x.com" || !ls[0].Active || ls[1].On || ls[1].OffUntil == nil || !ls[1].OffUntil.Equal(until) {
		t.Fatalf("stopped: %+v", ls)
	}
	now = until
	ForgetAccounts()
	ls = Logins("antigravity")
	if len(ls) != 2 || ls[0].User != "b@x.com" || !ls[1].On || ls[1].OffUntil != nil {
		t.Fatalf("after the day: %+v", ls)
	}
	// the one in use refuses as before: nothing else is on to take it
	if err := SetLoginOffFor("antigravity", "b@x.com", now.Add(time.Hour)); err != nil {
		t.Fatalf("with a on again, b can stop: %v", err)
	}
	ForgetAccounts()
	if err := SetLoginOffFor("antigravity", "a@x.com", now.Add(time.Hour)); err == nil {
		t.Fatal("the only account in use was stopped")
	}
}
