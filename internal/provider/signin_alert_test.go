package provider

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filelock"
)

// signInAlertsOf is what a look at the accounts calls for now, the marks
// kept in path.
func signInAlertsOf(t *testing.T, path string, now time.Time) []SignInAlert {
	t.Helper()
	forgetAccountCaches()
	return checkSignIns(path, signInStates(), now)
}

// setSideClaude writes the saved Claude account side back as it is now.
func setSideClaude(t *testing.T, side savedLogin) {
	t.Helper()
	writeFile(t, loginsPath(), []savedLogin{side})
	forgetAccountCaches()
}

// A Claude account in use whose sign-in Claude Code couldn't use is told
// of once, with the provider a click opens, and again only after it was
// usable in between, for signInSettles (steven_4422 on Discord: nothing
// said so outside the account's row).
func TestSignInAlertClaudeSignedOut(t *testing.T) {
	_, side := claudeAuthFixture(t, claudeAuthLapse)
	path := filepath.Join(t.TempDir(), "signin-alerts.json")
	now := time.Now()
	got := signInAlertsOf(t, path, now)
	if len(got) != 1 || got[0].Kind != "lapsed" || got[0].Provider != "claude" || got[0].User != side.User || got[0].Name == "" {
		t.Fatalf("alerts for a signed-out Claude account: %+v", got)
	}
	if got := signInAlertsOf(t, path, now.Add(5*time.Minute)); len(got) != 0 {
		t.Fatalf("told again: %+v", got)
	}
	side.Lapsed = ""
	setSideClaude(t, side)
	if got := signInAlertsOf(t, path, now.Add(10*time.Minute)); len(got) != 0 {
		t.Fatalf("a usable account told of: %+v", got)
	}
	if got := signInAlertsOf(t, path, now.Add(10*time.Minute+signInSettles)); len(got) != 0 {
		t.Fatalf("a usable account told of: %+v", got)
	}
	side.Lapsed = claudeAuthLapse
	setSideClaude(t, side)
	if got := signInAlertsOf(t, path, now.Add(15*time.Minute+signInSettles)); len(got) != 1 || got[0].Kind != "lapsed" {
		t.Fatalf("signed out again, not told: %+v", got)
	}
}

// An account not in use is told of nothing: no request goes to it.
func TestSignInAlertSkipsAccountsNotInUse(t *testing.T) {
	_, side := claudeAuthFixture(t, claudeAuthLapse)
	side.On = false
	setSideClaude(t, side)
	if got := signInAlertsOf(t, filepath.Join(t.TempDir(), "a.json"), time.Now()); len(got) != 0 {
		t.Fatalf("an account not in use told of: %+v", got)
	}
}

// A Claude sign-in whose refresh token ends within seven days is told of
// once for that end (DIYgod on X: Claude Code's own three days can come
// after the end, which is up to three days before the date kept); one
// further off, or signed in anew, is not.
func TestSignInAlertClaudeEnding(t *testing.T) {
	_, side := claudeAuthFixture(t, "")
	now := time.Now()
	creds := func(ends time.Time) {
		side.Auth = mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{
			"accessToken": "old-access", "refreshToken": "old-refresh",
			"expiresAt": now.Add(time.Hour).UnixMilli(), "refreshTokenExpiresAt": ends.UnixMilli(), "subscriptionType": "max",
		}})
		setSideClaude(t, side)
	}
	path := filepath.Join(t.TempDir(), "signin-alerts.json")
	creds(now.Add(20 * 24 * time.Hour))
	if got := signInAlertsOf(t, path, now); len(got) != 0 {
		t.Fatalf("told of a sign-in 20 days from its end: %+v", got)
	}
	creds(now.Add(8 * 24 * time.Hour))
	if got := signInAlertsOf(t, path, now); len(got) != 0 {
		t.Fatalf("told of a sign-in 8 days from its end: %+v", got)
	}
	ends := now.Add(6*24*time.Hour + time.Hour)
	creds(ends)
	got := signInAlertsOf(t, path, now)
	if len(got) != 1 || got[0].Kind != "ending" || got[0].User != side.User || got[0].EndsAt == nil || !got[0].EndsAt.Equal(time.UnixMilli(ends.UnixMilli())) {
		t.Fatalf("alerts for a sign-in ending in 6 days: %+v", got)
	}
	if got := signInAlertsOf(t, path, now.Add(time.Hour)); len(got) != 0 {
		t.Fatalf("told again of the same end: %+v", got)
	}
	creds(now.Add(30 * 24 * time.Hour)) // signed in anew
	if got := signInAlertsOf(t, path, now.Add(2*time.Hour)); len(got) != 0 {
		t.Fatalf("told of a new sign-in: %+v", got)
	}
	creds(now.Add(24 * time.Hour))
	if got := signInAlertsOf(t, path, now.Add(3*time.Hour)); len(got) != 1 || got[0].Kind != "ending" {
		t.Fatalf("the new sign-in's end not told: %+v", got)
	}
}

// Claude Code's own rule: no end said, or an access token that outlasts
// the refresh token's end by more than the warning, is no end to tell.
func TestClaudeSignInEnds(t *testing.T) {
	now := time.Now()
	blob := func(o map[string]any) []byte {
		o["accessToken"], o["refreshToken"] = "a", "r"
		return mustJSONRaw(t, map[string]any{"claudeAiOauth": o})
	}
	if at, ok := claudeSignInEnds(blob(map[string]any{"expiresAt": now.Add(time.Hour).UnixMilli(), "refreshTokenExpiresAt": now.Add(48 * time.Hour).UnixMilli()})); !ok || at.UnixMilli() != now.Add(48*time.Hour).UnixMilli() {
		t.Fatalf("end not read: %v %v", at, ok)
	}
	if _, ok := claudeSignInEnds(blob(map[string]any{"expiresAt": now.Add(time.Hour).UnixMilli()})); ok {
		t.Fatal("an end read where none is said")
	}
	if _, ok := claudeSignInEnds(blob(map[string]any{"expiresAt": now.Add(10 * 24 * time.Hour).UnixMilli(), "refreshTokenExpiresAt": now.Add(time.Hour).UnixMilli()})); ok {
		t.Fatal("an end read under an access token that outlasts it")
	}
	// the three days are Claude Code's, not the week magpie tells of
	if _, ok := claudeSignInEnds(blob(map[string]any{"expiresAt": now.Add(5 * 24 * time.Hour).UnixMilli(), "refreshTokenExpiresAt": now.Add(time.Hour).UnixMilli()})); ok {
		t.Fatal("an end read under an access token that outlasts it by more than three days")
	}
}

// Every subscription whose row says Sign in again is told of, as the
// Providers page decides it: a Claude, Copilot or plugin account's mark,
// and a built-in's that says its sign-in is gone. A failure of the moment
// is not.
func TestSignInGoneAsThePageSaysIt(t *testing.T) {
	for _, c := range []struct {
		agent  string
		plugin bool
		lapsed string
		want   bool
	}{
		{"claude", false, claudeAuthLapse, true},
		{"copilot", false, copilotLapsedText, true},
		{"cursor", true, "Cursor refused this sign-in", true},
		{"codex", false, revokedText("a@example.com"), true},
		{"codex", false, "a@example.com's sign-in has expired — add the account again to use it", true},
		{"chatgpt-api", false, "a@example.com's ChatGPT sign-in has expired — sign in again", true},
		{"codex", false, "usage read failed: HTTP 502", false},
		{"codex", false, "", false},
		{"claude", false, "", false},
	} {
		if got := needsSignIn(c.agent, c.plugin, c.lapsed); got != c.want {
			t.Errorf("needsSignIn(%q, %v, %q) = %v", c.agent, c.plugin, c.lapsed, got)
		}
	}
}

// The marks: one alert per account and kind, cleared when the account is
// usable again; an account not listed keeps its marks a while, so a plugin
// not started yet isn't told of again when it is.
func TestDueSignIns(t *testing.T) {
	now := time.Now()
	marks := map[string]alertMark{}
	gone := []signInState{{Provider: "cursor", Name: "Cursor", User: "U@x", Gone: true}, {Provider: "codex", Name: "Codex", User: "b"}}
	if got := dueSignIns(gone, marks, now); len(got) != 1 || got[0].Provider != "cursor" {
		t.Fatalf("first look: %+v", got)
	}
	if got := dueSignIns(nil, marks, now.Add(time.Hour)); len(got) != 0 || len(marks) != 1 {
		t.Fatalf("not listed: %+v, marks %v", got, marks)
	}
	if got := dueSignIns(gone, marks, now.Add(2*time.Hour)); len(got) != 0 {
		t.Fatalf("told again after a look it wasn't listed in: %+v", got)
	}
	if dueSignIns(nil, marks, now.Add(alertKeep+3*time.Hour)); len(marks) != 0 {
		t.Fatalf("a mark kept past alertKeep: %v", marks)
	}
}

// One sign-out of one account is told of once (shannnnnks on X: a Codex
// account's signed-out push came twice). The account read twice in one
// look, gone and usable, is gone; read usable for a look or two between
// gone ones (the one Codex uses reads only a revoked sign-in as gone, a
// refresh clears the mark a while) it is the same sign-out. Two seats of
// one email go by two labels and are each told of.
func TestDueSignInsOncePerSignOut(t *testing.T) {
	now := time.Now()
	gone := signInState{Provider: "codex", Name: "ChatGPT", User: "a@x · Team", Gone: true}
	fine := gone
	fine.Gone = false
	other := signInState{Provider: "codex", Name: "ChatGPT", User: "a@x · 1a2b3c4d", Gone: true}
	marks := map[string]alertMark{}
	told := 0
	looks := [][]signInState{
		{gone, fine, other},
		{fine, gone, other},
		{fine, other},
		{gone, other},
		{fine, other},
		{fine, other},
		{gone, other},
	}
	var got []SignInAlert
	for i, ss := range looks {
		for _, a := range dueSignIns(ss, marks, now.Add(time.Duration(i)*2*time.Minute)) {
			got = append(got, a)
			if a.User == gone.User {
				told++
			}
		}
	}
	if told != 1 || len(got) != 2 {
		t.Fatalf("one sign-out told of %d times: %+v", told, got)
	}
	// usable for signInSettles, it works again: the next sign-out is new
	late := now.Add(time.Hour)
	dueSignIns([]signInState{fine}, marks, late)
	if got := dueSignIns([]signInState{gone}, marks, late.Add(signInSettles-time.Minute)); len(got) != 0 {
		t.Fatalf("told again before it settled: %+v", got)
	}
	dueSignIns([]signInState{fine}, marks, late.Add(signInSettles))
	if got := dueSignIns([]signInState{fine}, marks, late.Add(2*signInSettles)); len(got) != 0 {
		t.Fatalf("a usable account told of: %+v", got)
	}
	if got := dueSignIns([]signInState{gone}, marks, late.Add(2*signInSettles+time.Minute)); len(got) != 1 || got[0].User != gone.User || got[0].Kind != "lapsed" {
		t.Fatalf("signed out again after working, not told: %+v", got)
	}
}

// An account read twice in a look, once with its sign-in's end and once
// without, is told of its end once, not on every look.
func TestDueSignInsEndingReadTwice(t *testing.T) {
	now := time.Now()
	end := now.Add(48 * time.Hour)
	with := signInState{Provider: "claude", Name: "Claude", User: "a@x", EndsAt: &end}
	without := with
	without.EndsAt = nil
	marks := map[string]alertMark{}
	n := 0
	for i := range 3 {
		n += len(dueSignIns([]signInState{with, without}, marks, now.Add(time.Duration(i)*2*time.Minute)))
	}
	if n != 1 {
		t.Fatalf("an ending sign-in told of %d times", n)
	}
}

// Two magpies looking at once tell of one sign-out once: the marks are
// read and written under a lock across processes, which a second
// magpie's look waits on.
func TestCheckSignInsLockedAcrossMagpies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signin-alerts.json")
	unlock, held := filelock.Lock(path+".lock", time.Second)
	if !held {
		t.Skip("no file locks here")
	}
	ss := []signInState{{Provider: "codex", Name: "ChatGPT", User: "a@x", Gone: true}}
	done := make(chan []SignInAlert)
	go func() { done <- checkSignIns(path, ss, time.Now()) }()
	select {
	case got := <-done:
		unlock()
		t.Fatalf("looked while another magpie held the marks: %+v", got)
	case <-time.After(300 * time.Millisecond):
	}
	// the other magpie told of it meanwhile
	writeFile(t, path, map[string]alertMark{"codex|a@x|gone": {At: time.Now()}})
	unlock()
	if got := <-done; len(got) != 0 {
		t.Fatalf("told again after another magpie did: %+v", got)
	}
}

// A look at the accounts builds the plugins' list once, not once for each
// account (PluginOf) and again for the list of accounts: it ran twice
// every two minutes, all day.
func TestSignInLookBuildsPluginsOnce(t *testing.T) {
	claudeAuthFixture(t, claudeAuthLapse)
	forgetAccountCaches()
	before := pluginsBuilt.Load()
	if len(signInStates()) == 0 {
		t.Fatal("no account looked at")
	}
	if n := pluginsBuilt.Load() - before; n != 1 {
		t.Errorf("the plugins' list built %d times in one look, want 1", n)
	}
}
