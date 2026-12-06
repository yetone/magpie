package provider

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// StringKe (#4532): removing the account Claude Code is signed in to was
// refused while Codex's switched first. Claude Code is signed in to the
// next account first now, and the removed one's sign-in is left nowhere:
// not in Claude Code, and not in another record.
func TestForgetLiveClaudeSwitchesFirst(t *testing.T) {
	_, _ = claudeThree(t)
	live, ok := liveLogin("claude")
	if !ok || claudeEmail(live.User) != "pro@x.com" {
		t.Fatalf("live %+v", live)
	}
	gone := live
	if err := ForgetLogin("claude", live.User); err != nil {
		t.Fatal(err)
	}
	forgetAccountCaches()
	now, ok := liveLogin("claude")
	if !ok || claudeEmail(now.User) == "pro@x.com" {
		t.Fatalf("Claude Code still on %+v", now)
	}
	if c, ok := parseClaudeCredentials(now.Auth); !ok || c.OAuth.RefreshToken != "r-"+claudeEmail(now.User) {
		t.Fatalf("Claude Code's sign-in isn't %s's: %+v", now.User, c)
	}
	var users []string
	for _, l := range Logins("claude") {
		users = append(users, l.User)
	}
	if len(users) != 2 || strings.Contains(strings.Join(users, ","), "pro@x.com") {
		t.Fatalf("saved %v", users)
	}
	if _, others := claudeHolders(readLogins(), gone); len(others) != 0 {
		t.Fatalf("the removed sign-in is kept in %+v", others)
	}
}

func TestForgetSelectedClaudeKeepsItsOnlySignIn(t *testing.T) {
	_, _ = claudeThree(t)
	users, active := loginUsers(Logins("claude"))
	if len(users) != 3 || active == "" {
		t.Fatalf("fixture: %v, active %q", users, active)
	}
	picked := []string{active}
	for _, user := range users {
		if user != active {
			picked = append(picked, user)
		}
	}
	results, err := ForgetSelectedLogins("claude", picked)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results[0].User != active || !strings.Contains(results[0].Error, "only account") ||
		results[1].Error != "" || results[2].Error != "" {
		t.Fatalf("removal results: %+v", results)
	}
	if left, now := loginUsers(Logins("claude")); len(left) != 1 || left[0] != active || now != active {
		t.Fatalf("the original login should remain: %v, active %q", left, now)
	}
}

// StringKe on X: several ticked accounts removed at once, one of them
// refused. Only the ticked are tried, each once though named twice; the
// refused one says why; the account in use stays, since it would hand over
// to the refused one; the one not ticked is never touched.
func TestForgetSelectedOneFails(t *testing.T) {
	prof, creds := claudeThree(t)
	prof("solo@x.com", "solo@x.com's Organization")
	creds("solo@x.com", "pro")
	forgetAccountCaches()
	rememberLogins(true)
	users, active := loginUsers(Logins("claude"))
	if len(users) != 4 || active == "" {
		t.Fatalf("fixture: %v, active %q", users, active)
	}
	var others []string
	for _, user := range users {
		if user != active {
			others = append(others, user)
		}
	}
	bad, gone, keep := others[0], others[1], others[2]
	var tried []string
	forgetOne = func(agent, user string) error {
		tried = append(tried, user)
		if user == bad {
			return errors.New("refused by the test")
		}
		return ForgetLogin(agent, user)
	}
	t.Cleanup(func() { forgetOne = ForgetLogin })

	results, err := ForgetSelectedLogins("claude", []string{active, bad, strings.ToUpper(gone), gone})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results[0].User != active || !strings.Contains(results[0].Error, "before removing the current one") ||
		results[1].User != bad || results[1].Error != "refused by the test" ||
		results[2].User != gone || results[2].Error != "" {
		t.Fatalf("results: %+v", results)
	}
	if strings.Join(tried, "|") != bad+"|"+gone {
		t.Fatalf("removals tried: %q, want only %q and %q", tried, bad, gone)
	}
	left, now := loginUsers(Logins("claude"))
	if now != active || len(left) != 3 || slices.Contains(left, gone) || !slices.Contains(left, bad) || !slices.Contains(left, keep) {
		t.Fatalf("left %v, active %q; want all but %q, %q still in use", left, now, gone, active)
	}
}

// Claude Code's account in use is never signed out by a removal, even its
// only one: its sign-in may be in the keychain, and magpie serves its
// saved accounts while it is signed out (claudeStandIn). The refusal says
// it is the only one, not "sign it in to another first", and an account
// added by setup-token, which Claude Code can't be signed in to, doesn't
// count as another.
func TestForgetOnlyClaudeIsKept(t *testing.T) {
	home := claudeHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	shellFakes(t)
	creds := claudeSignIn(t, home, time.Now().Add(time.Hour))
	writeFile(t, home+"/.claude.json", map[string]any{"oauthAccount": map[string]any{"emailAddress": "cc@example.com"}})
	rememberLogins(true)
	live, ok := liveLogin("claude")
	if !ok {
		t.Fatal("no Claude Code sign-in")
	}
	loginsMu.Lock()
	err := writeLogins(upsertLogin(readLogins(), savedLogin{Agent: "claude", User: "ci@x.com", On: true, Auth: []byte(`{"setupToken":"sk-ant-oat01-x"}`)}))
	loginsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var signedIn *SignedInError
	err = ForgetLogin("claude", live.User)
	if !errors.As(err, &signedIn) || !signedIn.Only || !strings.Contains(err.Error(), "only account") {
		t.Fatalf("claude in use: %v", err)
	}
	if _, err := os.Stat(creds); err != nil {
		t.Fatalf("credentials went: %v", err)
	}
	if now, ok := liveLogin("claude"); !ok || now.User != live.User {
		t.Fatalf("Claude Code moved to %+v", now)
	}
	found := false
	for _, l := range Logins("claude") {
		found = found || l.User == live.User
	}
	if !found {
		t.Fatal("the account was forgotten")
	}
}
