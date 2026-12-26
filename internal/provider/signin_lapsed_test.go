package provider

import (
	"encoding/json"
	"testing"
)

// SignedOut goes by the mark each account's own code keeps and its row
// shows as Sign in again, never by a note that isn't about the sign-in,
// never by the agent's own sign-in's row, and never for Claude, whose
// own code passes a refused account over (gaubeebangeel on X).
func TestSignedOutGoesByTheAccountsOwnMark(t *testing.T) {
	signIn(t)
	auth, _ := json.Marshal(map[string]any{"tokens": map[string]any{"refresh_token": "r-saved"}})
	if err := writeLogins([]savedLogin{
		{Agent: "codex", User: "gone@example.com", Auth: auth, Lapsed: "gone@example.com's sign-in has expired — add the account again to use it"},
		{Agent: "codex", User: "noted@example.com", Auth: auth, Lapsed: "usage is down"},
		{Agent: "codex", User: "fine@example.com", Auth: auth},
		{Agent: "codex", User: "own@example.com", Lapsed: "own@example.com's sign-in has expired — sign in again"},
		{Agent: "claude", User: "claude@example.com", Auth: auth, Lapsed: "claude@example.com's sign-in has expired — sign in again"},
	}); err != nil {
		t.Fatal(err)
	}
	out := SignedOut()
	of := func(agent, user string) bool {
		return out.Out(&Provider{ID: agent, Account: &Account{Agent: agent, User: user}})
	}
	for _, c := range []struct {
		agent, user string
		want        bool
	}{
		{"codex", "gone@example.com", true},
		{"codex", "GONE@example.com", true}, // an email's case is the same account
		{"codex", "noted@example.com", false},
		{"codex", "fine@example.com", false},
		{"codex", "own@example.com", false},
		{"codex", "nobody@example.com", false},
		{"claude", "claude@example.com", false},
	} {
		if got := of(c.agent, c.user); got != c.want {
			t.Errorf("%s %s: signed out %v, want %v", c.agent, c.user, got, c.want)
		}
	}
	if out.Out(&Provider{ID: "key"}) {
		t.Error("a key is never signed out")
	}

	// a Copilot account goes by what GitHub said of the token it has now
	t.Cleanup(func() { copilotOutNote("cop", false) })
	if of("copilot", "cop") {
		t.Fatal("copilot signed out before GitHub said so")
	}
	copilotOutNote("Cop", true)
	if !of("copilot", "cop") {
		t.Fatal("copilot refused isn't signed out")
	}
	copilotOutNote("cop", false)
	if of("copilot", "cop") {
		t.Fatal("copilot served again is still signed out")
	}
}
