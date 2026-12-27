package provider

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// An account's stable id (#905) is set once its login is written and kept
// through a rename: a gateway key held to accounts names it by that, not
// by a name that moves. Until the logins are written, one made of the
// name stands in.
func TestLoginIDStable(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := writeLogins([]savedLogin{{Agent: "codex", User: "me@example.com"}, {Agent: "codex", User: "spare@example.com", On: true}}); err != nil {
		t.Fatal(err)
	}
	ls := readLogins()
	if ls[0].ID == "" || ls[1].ID == "" || ls[0].ID == ls[1].ID {
		t.Fatalf("written without ids: %+v", ls)
	}
	id := ls[0].ID
	ls[0].User = "renamed@example.com"
	if err := writeLogins(ls); err != nil {
		t.Fatal(err)
	}
	if got := LoginID("codex", "renamed@example.com"); got != id {
		t.Fatalf("a rename moved the id: %s, was %s", got, id)
	}
	// a name no account has is one of no account's: another id, matching
	// nothing a candidate carries
	if got := LoginID("codex", "other@example.com"); got == id {
		t.Fatal("another account had the same id")
	}
}

func TestLoginIDReusedName(t *testing.T) {
	claudeHome(t)
	pp := plugin.Provider{ID: "demo", Accounts: []plugin.Account{
		{Key: "demo#slot-a", Type: "api", Hint: "wwww"},
	}}
	pluginLogins(pp)
	const name = "API key …wwww"
	id := LoginID(pluginAgent(pp), name)

	pp.Accounts = append(pp.Accounts, plugin.Account{Key: "demo", Type: "api", Hint: "wwww"})
	pluginLogins(pp)
	b, err := os.ReadFile(loginsPath())
	if err != nil {
		t.Fatal(err)
	}
	var ls []savedLogin
	if err := json.Unmarshal(b, &ls); err != nil {
		t.Fatal(err)
	}
	if len(ls) != 2 || ls[0].User != name || ls[1].User != name+" (slot-a)" {
		t.Fatalf("expected the new account to take the bare name: %+v", ls)
	}
	if ls[1].ID != id || ls[0].ID == "" || ls[0].ID == id {
		t.Fatalf("original id %q, renamed account %q, new account %q", id, ls[1].ID, ls[0].ID)
	}
}

func TestLoginIDAlreadyShared(t *testing.T) {
	claudeHome(t)
	const id = "1111111111111111"
	writeFile(t, loginsPath(), []savedLogin{
		{Agent: "codex", User: "first", ID: id},
		{Agent: "codex", User: "second", ID: id},
		{Agent: "claude", User: "other", ID: id},
	})
	if LoginID("codex", "first") != id || LoginID("claude", "other") != id {
		t.Fatal("the first account or another agent lost its id")
	}
	if got := LoginID("codex", "second"); got == "" || got == id {
		t.Fatalf("second account still shares %q", got)
	}
}

func TestLoginIDAfterSignIn(t *testing.T) {
	signIn(t)
	const id = "2222222222222222"
	if err := writeLogins([]savedLogin{{Agent: "codex", User: "me@example.com", ID: id}}); err != nil {
		t.Fatal(err)
	}
	rememberLogins(true)
	if got := LoginID("codex", "me@example.com"); got != id {
		t.Fatalf("reading the live sign-in moved the saved id from %q to %q", id, got)
	}
}
