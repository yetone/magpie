package provider

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/claudelock"
)

// claudeTokens is a fake Claude sign-in named name, good until in from now.
func claudeTokens(t *testing.T, name string, in time.Duration) json.RawMessage {
	t.Helper()
	return mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{
		"accessToken": name + "-access", "refreshToken": name + "-refresh",
		"expiresAt": time.Now().Add(in).UnixMilli(), "subscriptionType": "max",
	}})
}

// claudeEmptied is what Claude Code leaves of a sign-in Anthropic refused
// to refresh.
func claudeEmptied(t *testing.T) json.RawMessage {
	t.Helper()
	return mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{"accessToken": "", "refreshToken": "", "expiresAt": 0}})
}

func claudeDirFile(user string) string {
	return filepath.Join(claudeAccountDir(user), ".credentials.json")
}

// wantSideOn fails the test unless user can be used, on the sign-in named
// name in logins.json and in the directory Claude Code runs in.
func wantSideOn(t *testing.T, p Provider, user, name string) {
	t.Helper()
	if why := claudeLapseOf(user); why != "" {
		t.Errorf("marked expired: %q", why)
	}
	if a := savedAuth(t, user); !strings.Contains(a, name+"-refresh") {
		t.Errorf("saved sign-in %s; want %s's", a, name)
	}
	if _, err := sideToken(t, p, user); err != nil {
		t.Errorf("can't be used: %v", err)
	}
	if b, _ := os.ReadFile(claudeDirFile(user)); !strings.Contains(string(b), name+"-refresh") {
		t.Errorf("Claude Code runs on %s; want %s's", b, name)
	}
}

// #11245: an account signed in to again while Claude Code still runs on
// the sign-in it had. What that run leaves in the account's directory once
// it ends, the old sign-in emptied as Anthropic refused it or refreshed to
// a later one, is not the new sign-in's.
func TestClaudeSignedInAgainWhileARunGoesOn(t *testing.T) {
	for _, tc := range []struct {
		name string
		left func(t *testing.T) json.RawMessage
	}{
		{"emptied", claudeEmptied},
		{"refreshed", func(t *testing.T) json.RawMessage { return claudeTokens(t, "later", 9*time.Hour) }},
	} {
		for _, first := range []string{"the run's end", "a request"} {
			t.Run(tc.name+", then "+first, func(t *testing.T) {
				p, side := claudeAuthFixture(t, "")
				err := inSavedClaudeDir(side.User, func(string) error {
					if _, err := addLogin(savedLogin{Agent: "claude", User: side.User, Plan: "max", Auth: claudeTokens(t, "again", 8*time.Hour)}); err != nil {
						t.Fatal(err)
					}
					writeFile(t, claudeDirFile(side.User), tc.left(t))
					if first == "a request" {
						wantSideOn(t, p, side.User, "again")
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				wantSideOn(t, p, side.User, "again")
			})
		}
	}
}

// The new sign-in isn't put in the directory while a Claude Code there
// refreshes the old one, which would write that one's over it. The wait
// holds none of magpie's locks: another account can be signed in to.
func TestClaudeDirWaitsForARefreshThere(t *testing.T) {
	p, side := claudeAuthFixture(t, "")
	if _, err := sideToken(t, p, side.User); err != nil {
		t.Fatal(err)
	}
	if _, err := addLogin(savedLogin{Agent: "claude", User: side.User, Plan: "max", Auth: claudeTokens(t, "again", 8*time.Hour)}); err != nil {
		t.Fatal(err)
	}
	dir := claudeAccountDir(side.User)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	release, err := claudelock.Take(real+".lock", claudelock.RefreshStale)
	if err != nil {
		t.Fatal(err)
	}
	type answer struct {
		dir string
		err error
	}
	asked := make(chan answer, 1)
	go func() {
		d, err := claudeSavedDir(side.User)
		asked <- answer{d, err}
	}()
	// a second account, signed in to again and again while the first waits,
	// so that some of it is after the first has begun
	again := claudeTokens(t, "other", 8*time.Hour)
	other := make(chan error, 1)
	go func() {
		for range 20 {
			if _, err := addLogin(savedLogin{Agent: "claude", User: "other@example.com", Plan: "pro", Auth: again}); err != nil {
				other <- err
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		other <- nil
	}()
	select {
	case err := <-other:
		if err != nil {
			t.Errorf("another account: %v", err)
		}
	case <-time.After(claudelock.Wait * 3 / 4):
		t.Error("another account waits for the refresh too")
	}
	select {
	case a := <-asked:
		t.Errorf("the directory was given while a refresh ran there: %+v", a)
		asked <- a
	default:
	}
	// the refresh ends as Claude Code ends one: written, then let go
	writeFile(t, claudeDirFile(side.User), claudeTokens(t, "later", 9*time.Hour))
	release()
	if a := <-asked; a.err != nil || a.dir != dir {
		t.Fatalf("after the refresh: %+v", a)
	}
	syncSavedClaude(side.User)
	wantSideOn(t, p, side.User, "again")
}

// The sign-in in the directory is still read back when it is the
// account's own: what Claude Code refreshed it to is kept, and one it
// emptied is refused.
func TestClaudeSignedInAgainIsStillReadBack(t *testing.T) {
	p, side := claudeAuthFixture(t, "")
	if _, err := addLogin(savedLogin{Agent: "claude", User: side.User, Plan: "max", Auth: claudeTokens(t, "again", 8*time.Hour)}); err != nil {
		t.Fatal(err)
	}
	wantSideOn(t, p, side.User, "again")
	writeFile(t, claudeDirFile(side.User), claudeTokens(t, "later", 9*time.Hour))
	syncSavedClaude(side.User)
	wantSideOn(t, p, side.User, "later")
	writeFile(t, claudeDirFile(side.User), claudeEmptied(t))
	if _, err := sideToken(t, p, side.User); err == nil || claudeLapseOf(side.User) != claudeAuthLapse {
		t.Fatalf("emptied: %v, lapse %q", err, claudeLapseOf(side.User))
	}
}

// Claude Code's own store holding another sign-in of the account: the one
// in the account's directory isn't that one. The same sign-in read again
// changes nothing.
func TestClaudeDirMarkFollowsTheSignIn(t *testing.T) {
	was := savedLogin{Agent: "claude", User: "side@example.com", DirMark: "m", Auth: claudeTokens(t, "old", time.Hour)}
	same := was
	same.DirMark = ""
	if l := upsertLogin([]savedLogin{was}, same)[0]; l.DirMark != "m" {
		t.Errorf("the same sign-in read again: mark %q", l.DirMark)
	}
	unmarked := same
	if l := upsertLogin([]savedLogin{unmarked}, same)[0]; l.DirMark != "" {
		t.Errorf("the same sign-in, saved before the mark: mark %q", l.DirMark)
	}
	next := same
	next.Auth = claudeTokens(t, "again", 8*time.Hour)
	for _, had := range []savedLogin{was, unmarked} {
		if l := upsertLogin([]savedLogin{had}, next)[0]; l.DirMark == "" || l.DirMark == had.DirMark {
			t.Errorf("another sign-in after mark %q: mark %q", had.DirMark, l.DirMark)
		}
	}
}

// A sign-in carried in from another computer isn't the one emptied here,
// and doesn't replace one Claude Code has refreshed further here.
func TestClaudeSignInCarriedIn(t *testing.T) {
	carry := func(t *testing.T, side savedLogin) SignInsResult {
		t.Helper()
		local, err := CollectSignIns()
		if err != nil {
			t.Fatal(err)
		}
		in := side
		in.Lapsed, in.Refused, in.Auth = "", "", claudeTokens(t, "carried", 8*time.Hour)
		_, plan, _ := MergeSignIns(local, &SignIns{Logins: []savedLogin{in}}, nil)
		if len(plan.put) != 1 {
			t.Fatalf("plan: %+v", plan)
		}
		r, err := ApplySignIns(plan)
		if err != nil {
			t.Fatal(err)
		}
		forgetAccountCaches()
		return r
	}
	t.Run("over one emptied here", func(t *testing.T) {
		p, side := claudeAuthFixture(t, "")
		if _, err := sideToken(t, p, side.User); err != nil {
			t.Fatal(err)
		}
		writeFile(t, claudeDirFile(side.User), claudeEmptied(t))
		syncSavedClaude(side.User)
		if claudeLapseOf(side.User) == "" {
			t.Fatal("not refused")
		}
		if r := carry(t, side); r.Updated != 1 {
			t.Fatalf("result: %+v", r)
		}
		syncSavedClaude(side.User)
		wantSideOn(t, p, side.User, "carried")
	})
	t.Run("behind one refreshed here", func(t *testing.T) {
		p, side := claudeAuthFixture(t, "")
		if _, err := sideToken(t, p, side.User); err != nil {
			t.Fatal(err)
		}
		writeFile(t, claudeDirFile(side.User), claudeTokens(t, "later", 9*time.Hour))
		if r := carry(t, side); r.Updated != 0 || r.Kept != 1 {
			t.Fatalf("result: %+v", r)
		}
		syncSavedClaude(side.User)
		wantSideOn(t, p, side.User, "later")
	})
}

// A mark that can't be read leaves it unknown whose the sign-in there is:
// nothing is marked expired by it, nor put over it.
func TestClaudeDirMarkUnread(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("a file's mode doesn't keep it from being read")
	}
	p, side := claudeAuthFixture(t, "")
	if _, err := sideToken(t, p, side.User); err != nil {
		t.Fatal(err)
	}
	writeFile(t, claudeDirFile(side.User), claudeTokens(t, "later", 9*time.Hour))
	mark := claudeDirMarkPath(claudeAccountDir(side.User))
	if err := os.Chmod(mark, 0); err != nil {
		t.Fatal(err)
	}
	if d, err := claudeSavedDir(side.User); err == nil {
		t.Errorf("given %s", d)
	}
	if a := savedAuth(t, side.User); !strings.Contains(a, "old-refresh") || claudeLapseOf(side.User) != "" {
		t.Errorf("saved sign-in %s, lapse %q", a, claudeLapseOf(side.User))
	}
	if err := os.Chmod(mark, 0o600); err != nil {
		t.Fatal(err)
	}
	syncSavedClaude(side.User)
	wantSideOn(t, p, side.User, "later")
}

// A refusal due to be tried again isn't tried by a wait for the
// directory: the try is the run that gets it.
func TestClaudeDirWaitTakesNoTry(t *testing.T) {
	_, side := claudeAuthFixture(t, "")
	side.Lapsed, side.Refused, side.RetryAt = claudeAuthLapse, claudeLoginVersion(side), time.Now().Add(-time.Second)
	if err := writeLogins([]savedLogin{side}); err != nil {
		t.Fatal(err)
	}
	dir := claudeAccountDir(side.User)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	release, err := claudelock.Take(filepath.Join(dir, ".oauth_refresh.lock"), claudelock.RefreshStale)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := claudeSavedDirNow(side.User); !errors.Is(err, errClaudeLocked) {
		t.Fatalf("while a refresh runs there: %v", err)
	}
	if l := savedClaudeLogin(t, side.User); l.Retries != 0 {
		t.Errorf("the wait took the try: %d", l.Retries)
	}
	release()
	if _, err := claudeSavedDirNow(side.User); err != nil {
		t.Fatal(err)
	}
	if l := savedClaudeLogin(t, side.User); l.Retries != 1 {
		t.Errorf("tries: %d", l.Retries)
	}
}
