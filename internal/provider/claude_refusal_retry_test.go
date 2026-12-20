package provider

// k0255947 on X: a Claude account signed in through magpie, and nowhere
// else, had to be signed in again every two or three days, with no error
// shown. Claude Code refreshes the account's sign-in in its own directory
// about every eight hours. A refresh that fails for the moment (a network
// error, a timeout) leaves the sign-in as it was, and the request on the
// expired access token then ends in "Failed to authenticate. API Error:
// 401", the same words as a sign-in that is gone. magpie kept that as a
// refusal for good, and never ran Claude Code there again, so the refresh
// that would have worked was never tried. Only Claude Code emptying the
// sign-in says it is gone (claude_auth.go, doubtClaudeLogin).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// claudeFailedRefresh is Claude Code 2.1.316's line when its refresh
// failed for the moment and Anthropic then refused the expired access
// token.
const claudeFailedRefresh = `Failed to authenticate. API Error: 401 {"type":"error","error":{"type":"authentication_error","message":"OAuth token has expired."}}`

// claudeRetryNow has the saved Claude account user's doubted refusal due
// to be tried now.
func claudeRetryNow(t *testing.T, user string) {
	t.Helper()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	for i := range ls {
		if ls[i].Agent == "claude" && ls[i].User == user {
			if ls[i].RetryAt.IsZero() {
				t.Fatalf("%s has no try to come: %+v", user, ls[i])
			}
			ls[i].RetryAt = time.Now().Add(-time.Second)
			if err := writeLogins(ls); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no saved %s", user)
}

func savedClaudeLogin(t *testing.T, user string) savedLogin {
	t.Helper()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	for _, l := range readLogins() {
		if l.Agent == "claude" && l.User == user {
			return l
		}
	}
	t.Fatalf("no saved %s", user)
	return savedLogin{}
}

func TestClaudeRefusalAfterAFailedRefreshIsTriedAgain(t *testing.T) {
	p, side := claudeAuthFixture(t, "")
	dir, err := sideToken(t, p, side.User)
	if err != nil {
		t.Fatal(err)
	}
	NoteClaudeSignInFailure(side.User, ClaudeLoginVersion(side.User), claudeFailedRefresh)
	// held a while: nothing runs on it, and its row says so
	if _, err := sideToken(t, p, side.User); err == nil || !strings.Contains(err.Error(), "sign in again") {
		t.Fatalf("run at once after the refusal: %v", err)
	}
	if got := claudeLapseOf(side.User); got != claudeAuthLapse {
		t.Fatalf("lapse %q", got)
	}
	if l := savedClaudeLogin(t, side.User); time.Until(l.RetryAt) < claudeRetryFirst-time.Minute || time.Until(l.RetryAt) > claudeRetryFirst {
		t.Fatalf("tried again at %v, want %v on", l.RetryAt, claudeRetryFirst)
	}

	// the wait over: one run is let through, in the directory as it is
	claudeRetryNow(t, side.User)
	got, err := sideToken(t, p, side.User)
	if err != nil || got != dir {
		t.Fatalf("not tried again: dir %q, err %v", got, err)
	}
	// and only one: the next waits twice as long
	if _, err := sideToken(t, p, side.User); err == nil {
		t.Fatal("tried again for a second request")
	}
	if l := savedClaudeLogin(t, side.User); l.Retries != 1 || time.Until(l.RetryAt) < 2*claudeRetryFirst-time.Minute {
		t.Fatalf("next try: %d at %v", l.Retries, l.RetryAt)
	}

	// that run's Claude Code refreshed the sign-in: the account is usable
	writeFile(t, filepath.Join(dir, ".credentials.json"), map[string]any{"claudeAiOauth": map[string]any{
		"accessToken": "new-access", "refreshToken": "new-refresh",
		"expiresAt": time.Now().Add(8 * time.Hour).UnixMilli(), "subscriptionType": "max",
	}})
	if _, err := sideToken(t, p, side.User); err != nil {
		t.Fatalf("refreshed, still refused: %v", err)
	}
	if got := claudeLapseOf(side.User); got != "" {
		t.Fatalf("refreshed, its row says %q", got)
	}
	if l := savedClaudeLogin(t, side.User); !l.RetryAt.IsZero() || l.Retries != 0 || l.Refused != "" {
		t.Fatalf("the refusal is still kept: %+v", l)
	}
}

// Claude Code emptying the sign-in is Anthropic refusing its refresh: that
// refusal is for good, a try due or not.
func TestClaudeDoubtedRefusalEmptiedIsForGood(t *testing.T) {
	p, side := claudeAuthFixture(t, "")
	dir, err := sideToken(t, p, side.User)
	if err != nil {
		t.Fatal(err)
	}
	NoteClaudeSignInFailure(side.User, ClaudeLoginVersion(side.User), claudeFailedRefresh)
	claudeRetryNow(t, side.User)
	writeFile(t, filepath.Join(dir, ".credentials.json"), map[string]any{"claudeAiOauth": map[string]any{"accessToken": "", "refreshToken": "", "expiresAt": 0}})
	if _, err := sideToken(t, p, side.User); err == nil {
		t.Fatal("ran on a sign-in Claude Code emptied")
	}
	if l := savedClaudeLogin(t, side.User); !l.RetryAt.IsZero() || l.Lapsed != claudeAuthLapse {
		t.Fatalf("emptied, still to be tried: %+v", l)
	}
}

// The keep-alive tries a doubted refusal when its wait is over, as no
// request may: a run that goes through clears it, one refused again
// waits longer.
func TestRenewLoginsTriesADoubtedClaudeRefusal(t *testing.T) {
	claudeThree(t)
	keepAliveClean(t)
	var text atomic.Value
	text.Store(resetsAhead("Current week (all models): 1% used · resets Nov 6 at 11am (Asia/Dubai)"))
	fakeClaudeUsage(t, &text, nil)
	max := "max@x.com"
	var fail atomic.Bool
	var runs atomic.Int32
	UsageClaudeVia(func(_ context.Context, dir string) (string, error) {
		if dir != claudeAccountDir(max) {
			return text.Load().(string), nil
		}
		runs.Add(1)
		if fail.Load() {
			return "", errors.New("Claude Code: " + claudeFailedRefresh)
		}
		return text.Load().(string), nil
	})
	if err := SetLoginOn("claude", max, true); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	renewed := func(rs []Renewal) (Renewal, bool) {
		for _, r := range rs {
			if r.User == max {
				return r, true
			}
		}
		return Renewal{}, false
	}

	fail.Store(true)
	if r, _ := renewed(RenewLogins(ctx, 0)); !r.Lapsed || runs.Load() != 1 {
		t.Fatalf("refused: %+v, %d runs", r, runs.Load())
	}
	// its wait not over: not run
	if r, ok := renewed(RenewLogins(ctx, keepAliveEvery)); ok && r.Renewed || runs.Load() != 1 {
		t.Fatalf("run within its wait: %+v, %d runs", r, runs.Load())
	}

	// over, and refused again: it waits longer
	claudeRetryNow(t, max)
	if r, _ := renewed(RenewLogins(ctx, keepAliveEvery)); !r.Lapsed || runs.Load() != 2 {
		t.Fatalf("not tried at its time: %+v, %d runs", r, runs.Load())
	}
	if l := savedClaudeLogin(t, max); l.Retries != 1 || time.Until(l.RetryAt) < 2*claudeRetryFirst-time.Minute {
		t.Fatalf("refused again: next try %d at %v", l.Retries, l.RetryAt)
	}
	if _, _ = renewed(RenewLogins(ctx, keepAliveEvery)); runs.Load() != 2 {
		t.Fatalf("run within its longer wait: %d runs", runs.Load())
	}

	// over, and the run goes through on the sign-in it had (its access
	// token good after all): the account is usable
	claudeRetryNow(t, max)
	fail.Store(false)
	if r, _ := renewed(RenewLogins(ctx, keepAliveEvery)); !r.Renewed || r.Lapsed || runs.Load() != 3 {
		t.Fatalf("the try went through: %+v, %d runs", r, runs.Load())
	}
	for _, lg := range Logins("claude") {
		if lg.User == max && lg.Lapsed != "" {
			t.Fatalf("still lapsed: %+v", lg)
		}
	}
	if l := savedClaudeLogin(t, max); !l.RetryAt.IsZero() || l.Retries != 0 || l.Refused != "" {
		t.Fatalf("the refusal is still kept: %+v", l)
	}
}

func TestClaudeRetryGapDoublesToItsMost(t *testing.T) {
	want := []time.Duration{claudeRetryFirst, 2 * claudeRetryFirst, 4 * claudeRetryFirst}
	for n, w := range want {
		if got := claudeRetryGap(n); got != min(w, claudeRetryMost) {
			t.Fatalf("gap %d: %v, want %v", n, got, w)
		}
	}
	if got := claudeRetryGap(40); got != claudeRetryMost {
		t.Fatalf("gap 40: %v", got)
	}
}

// lookAgain has magpie read Claude Code's own store afresh, as a later
// look does.
func lookAgain() {
	forgetClaudeCredential()
	loginsMu.Lock()
	loginsSeenAt.Store(0)
	loginsMu.Unlock()
	rememberLogins(true)
}

// The account Claude Code itself holds, as one signed in through magpie
// while Claude Code had none is (addLoginAs): k0255947's again after
// v0.1.6886, which doubted the refusal of a saved account's directory
// only. Its refusal after a failed refresh held every request off it
// until Claude Code was signed in again, and nothing ran Claude Code to
// do so.
func TestClaudeOwnRefusalAfterAFailedRefreshIsTriedAgain(t *testing.T) {
	p, _ := claudeAuthFixture(t, "")
	const own = "own@example.com"
	lookAgain()
	if !savedClaudeLogin(t, own).Held {
		t.Fatalf("%s not held by Claude Code: %+v", own, savedClaudeLogin(t, own))
	}
	version := ClaudeLoginVersion(own)
	NoteClaudeSignInFailure(own, version, claudeFailedRefresh)
	if _, _, err := p.Account.Token(context.Background()); err == nil || claudeLapseOf(own) != claudeAuthLapse {
		t.Fatalf("run at once after the refusal: %v, lapse %q", err, claudeLapseOf(own))
	}
	claudeRetryNow(t, own)
	if _, _, err := p.Account.Token(context.Background()); err != nil {
		t.Fatalf("the due try not let through: %v", err)
	}
	// one run a wait: the next request waits for the try's end, or the next
	if _, _, err := p.Account.Token(context.Background()); err == nil {
		t.Fatal("a second run let through on the same try")
	}
	if l := savedClaudeLogin(t, own); l.Retries != 1 || time.Until(l.RetryAt) < claudeRetryGap(1)-time.Minute {
		t.Fatalf("next try %v (retries %d), want %v on", l.RetryAt, l.Retries, claudeRetryGap(1))
	}
	// the try went through on the sign-in it had: it was no refusal
	NoteClaudeSignInWorked(own, version, true)
	if _, _, err := p.Account.Token(context.Background()); err != nil || claudeLapseOf(own) != "" {
		t.Fatalf("worked, still refused: %v, lapse %q", err, claudeLapseOf(own))
	}
	if l := savedClaudeLogin(t, own); !l.RetryAt.IsZero() || l.Retries != 0 || l.Refused != "" {
		t.Fatalf("worked, refusal kept: %+v", l)
	}
}

// Claude Code emptied its own store's refresh token, as when Anthropic
// refused it: the refusal is for good, as before.
func TestClaudeOwnRefusalWithNoRefreshTokenIsForGood(t *testing.T) {
	claudeAuthFixture(t, "")
	const own = "own@example.com"
	lookAgain()
	writeFile(t, filepath.Join(os.Getenv("HOME"), ".claude", ".credentials.json"), map[string]any{"claudeAiOauth": map[string]any{
		"accessToken": "expired-access", "expiresAt": time.Now().Add(-time.Hour).UnixMilli(), "subscriptionType": "max",
	}})
	lookAgain()
	NoteClaudeSignInFailure(own, ClaudeLoginVersion(own), claudeFailedRefresh)
	if l := savedClaudeLogin(t, own); l.Lapsed != claudeAuthLapse || !l.RetryAt.IsZero() {
		t.Fatalf("no refresh token to try, not refused for good: %+v", l)
	}
}

// A turn that went through clears a saved account's doubted refusal too,
// but only of the credential it ran on.
func TestClaudeSignInWorkedClearsOnlyItsVersion(t *testing.T) {
	p, side := claudeAuthFixture(t, "")
	if _, err := sideToken(t, p, side.User); err != nil {
		t.Fatal(err)
	}
	version := ClaudeLoginVersion(side.User)
	NoteClaudeSignInFailure(side.User, version, claudeFailedRefresh)
	NoteClaudeSignInWorked(side.User, "an older credential", false)
	if got := claudeLapseOf(side.User); got != claudeAuthLapse {
		t.Fatalf("an older credential's turn cleared the refusal: %q", got)
	}
	NoteClaudeSignInWorked(side.User, version, false)
	if got := claudeLapseOf(side.User); got != "" {
		t.Fatalf("worked, still lapsed: %q", got)
	}
	if _, err := sideToken(t, p, side.User); err != nil {
		t.Fatalf("worked, not run: %v", err)
	}
}
