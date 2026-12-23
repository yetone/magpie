package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/plugin"
)

// countLoginLocks counts the times loginsMu is taken from here on.
func countLoginLocks(t *testing.T) *atomic.Int64 {
	t.Helper()
	n := new(atomic.Int64)
	loginsMu.Lock()
	was := loginsMu.Locked
	loginsMu.Locked = func() { n.Add(1); was() }
	loginsMu.Unlock()
	n.Store(0)
	t.Cleanup(func() {
		loginsMu.Lock()
		loginsMu.Locked = was
		loginsMu.Unlock()
	})
	return n
}

// lockFreeLogins is a home with an account of each kind a request reads:
// Claude Code signed out with a saved account in its place, one on a
// setup-token, Codex signed in with another saved, a Google and a Copilot
// account and two of a plugin's.
func lockFreeLogins(t *testing.T) {
	t.Helper()
	home := signIn(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	noAnthropic(t)
	codexSignIn(t, home, "own@example.com", "r-own")
	seen := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	far := time.Now().Add(24 * time.Hour).UnixMilli()
	writeFile(t, loginsPath(), []map[string]any{
		{"agent": "claude", "user": "on@example.com", "plan": "max", "on": true, "seen": seen,
			"auth": map[string]any{"claudeAiOauth": map[string]any{"accessToken": "tok-on", "refreshToken": "r-on", "expiresAt": far, "subscriptionType": "max"}}},
		{"agent": "claude", "user": "token@example.com", "seen": seen, "auth": map[string]any{"setupToken": "sk-ant-oat01-made-up"}},
		{"agent": "codex", "user": "two@example.com", "on": true, "seen": seen, "auth": map[string]any{"tokens": map[string]any{"refresh_token": "r-two"}}},
		{"agent": "gemini", "user": "g@example.com", "on": true, "seen": seen, "project": "proj-1"},
		{"agent": "plugin:fakeco", "user": "one@fake", "home": "k1", "on": true, "plan": "Pro", "seen": seen},
		{"agent": "plugin:fakeco", "user": "two@fake", "home": "k2", "on": true, "seen": seen},
	})
	loginsSeenAt.Store(0)
	rememberLogins(false)
	Logins("") // what a first look notes is written, once
	All()
}

// A read of logins.json takes no lock: not the accounts a request goes to,
// nor what a plugin's answer says of the sign-in it was made on when that
// is what the account's row says already. Each took loginsMu, and with it
// opened and locked logins.json.lock, so one held through a slow disk held
// every request in flight (#11204: 83 of them waited on it in one dump).
// It is asked with no Hold: each look is one of its own.
func TestReadingLoginsTakesNoLock(t *testing.T) {
	lockFreeLogins(t)
	pp := plugin.Provider{ID: "fakeco", Name: "FakeCo"}
	var acct Provider
	reads := []struct {
		name string
		do   func() bool // false: it didn't read what it is asked for
	}{
		{"claudeStandInAccount", func() bool {
			p, ok := claudeStandInAccount()
			return ok && p.Account.User == "on@example.com"
		}},
		{"Logins", func() bool { return len(Logins("codex")) == 2 }},
		{"OwnPaused", func() bool { return !acct.OwnPaused() }},
		{"All", func() bool { return len(All()) > 0 }},
		{"ClaudeLoginVersion", func() bool { return ClaudeLoginVersion("on@example.com") != "" }},
		{"claudeDoubtOf", func() bool { return !claudeDoubtOf("on@example.com", "v") }},
		{"claudeTokenAccount", func() bool { return !claudeTokenAccount("on@example.com") }},
		{"savedGoogleProject", func() bool { return savedGoogleProject("gemini", "g@example.com") == "proj-1" }},
		{"pluginSignInAt", func() bool { pluginSignInAt(); return true }},
		{"a plugin's plan as kept", func() bool { keepPluginPlan(pp, "k1", "Pro"); return true }},
		{"a plugin's answer", func() bool { notePluginLapse(pp, "k1", http.StatusOK); return true }},
		{"an account magpie has none of", func() bool { notePluginLapse(pp, "k9", http.StatusUnauthorized); return true }},
		// last: Claude Code is on a setup-token of magpie's from here on
		{"ClaudeTokenUser", func() bool {
			writeFile(t, claudeSettingsFile(), map[string]any{"env": map[string]any{claudeTokenEnvKey: "sk-ant-oat01-made-up"}})
			if err := writeClaudeTokenRecord(claudeTokenHash("sk-ant-oat01-made-up")); err != nil {
				t.Fatal(err)
			}
			return ClaudeTokenUser() == "token@example.com"
		}},
	}
	acct, ok := find(All(), "codex")
	if !ok {
		t.Fatal("no codex provider")
	}
	locks := countLoginLocks(t)
	for _, r := range reads {
		loginsSeenAt.Store(time.Now().UnixNano()) // the agents' sign-ins are due their own look each 30s, which writes
		before := locks.Load()
		for range 5 {
			if !r.do() {
				t.Errorf("%s: not what logins.json says", r.name)
				break
			}
		}
		if n := locks.Load() - before; n != 0 {
			t.Errorf("%s took logins.json's lock %d times in 5, want 0", r.name, n)
		}
	}
}

// A change still takes the lock, and is made from what the file says then:
// a refused sign-in is marked, once however often it is refused, and one
// that goes through has the mark taken off.
func TestPluginAnswerLocksForAChangeAlone(t *testing.T) {
	lockFreeLogins(t)
	pp := plugin.Provider{ID: "fakeco", Name: "FakeCo"}
	lapsed := func() bool {
		return loginOf(t, readLogins(), "plugin:fakeco", "one@fake").Lapsed != ""
	}
	locks := countLoginLocks(t)
	for _, x := range []struct {
		status int
		want   bool
	}{{http.StatusUnauthorized, true}, {http.StatusOK, false}} {
		before := locks.Load()
		for range 5 {
			notePluginLapse(pp, "k1", x.status)
		}
		if lapsed() != x.want {
			t.Fatalf("after %d: lapsed %v, want %v", x.status, !x.want, x.want)
		}
		if n := locks.Load() - before; n != 1 {
			t.Errorf("five answers of %d took the lock %d times, want 1", x.status, n)
		}
	}
	before := locks.Load()
	for range 3 {
		keepPluginPlan(pp, "k2", "Max")
	}
	if l := loginOf(t, readLogins(), "plugin:fakeco", "two@fake"); l.Plan != "Max" {
		t.Fatalf("plan %q, want Max", l.Plan)
	}
	if n := locks.Load() - before; n != 1 {
		t.Errorf("a new plan told three times took the lock %d times, want 1", n)
	}
	if loginOf(t, readLogins(), "plugin:fakeco", "two@fake").Lapsed != "" {
		t.Error("the other account's sign-in was marked")
	}
}

// An answer that comes while the one before it waits to write its mark
// stands: it finds the row as it was before that mark and changes nothing
// itself, so the one writing goes by it. With the row left as the earlier
// answer had it, an account that works would say "sign in again".
func TestPluginAnswerDuringAWriteStands(t *testing.T) {
	lockFreeLogins(t)
	pp := plugin.Provider{ID: "fakeco", Name: "FakeCo"}
	was := loginsMu.Locked
	loginsMu.Lock()
	var later chan struct{}
	loginsMu.Locked = func() {
		was()
		if later != nil {
			return
		}
		// the 401 has the lock: a request goes through now, and has said so
		// before the mark is written. One that waits for the lock says it
		// after, which this test isn't about
		later = make(chan struct{})
		go func() {
			defer close(later)
			notePluginLapse(pp, "k1", http.StatusOK)
		}()
		select {
		case <-later:
		case <-time.After(5 * time.Second):
		}
	}
	loginsMu.Unlock()
	defer func() {
		loginsMu.Lock()
		loginsMu.Locked = was
		loginsMu.Unlock()
	}()
	notePluginLapse(pp, "k1", http.StatusUnauthorized)
	if later == nil {
		t.Fatal("the refused sign-in was never written")
	}
	<-later
	if l := loginOf(t, readLogins(), "plugin:fakeco", "one@fake"); l.Lapsed != "" {
		t.Fatalf("the request that went through last left the mark: %q", l.Lapsed)
	}
}

// What another magpie wrote is in a credential the next read hands out,
// though a request holds what it read a moment ago; a list has it once
// the second it is held for is up, as every file held is.
func TestCredentialReadHasAnotherMagpiesWrite(t *testing.T) {
	lockFreeLogins(t)
	// a file written this moment is read each time, held or not
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(loginsPath(), old, old); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	release := filememo.Hold()
	defer release()
	first := ClaudeLoginVersion("on@example.com")
	b, err := os.ReadFile(loginsPath())
	if err != nil {
		t.Fatal(err)
	}
	next := bytes.Replace(b, []byte("r-on"), []byte("r-renewed"), 1)
	if bytes.Equal(b, next) {
		t.Fatalf("no r-on in %s", b)
	}
	if err := os.WriteFile(loginsPath(), next, 0o600); err != nil { // filememo.Forget never hears of it
		t.Fatal(err)
	}
	if got := ClaudeLoginVersion("on@example.com"); got == first || got == "" {
		t.Fatalf("the credential is still the one before another magpie's renewal: %q", got)
	}
}

// A read takes no lock, so one that began before a write can end after it.
// What it read isn't kept as the accounts last read, over the write's: a
// file that doesn't read next would be taken for it, and the sign-in the
// write renewed be lost with the next change.
func TestReadBegunBeforeAWriteIsNotKept(t *testing.T) {
	lockFreeLogins(t)
	was := readLogins()
	began := loginsSeen.Add(1) // a read that has the file as it is now
	loginsMu.Lock()
	ls := readLogins()
	for i := range ls {
		if ls[i].User == "one@fake" {
			ls[i].Plan = "Renewed"
		}
	}
	err := writeLogins(ls)
	loginsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	lastLoginsMu.Lock()
	sawLogins(was, began) // and ends only now
	lastLoginsMu.Unlock()
	if err := os.WriteFile(loginsPath(), []byte(`[{"agent":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if l := loginOf(t, freshLogins(), "plugin:fakeco", "one@fake"); l.Plan != "Renewed" {
		t.Fatalf("a file that doesn't read is taken for the accounts before the last write: plan %q", l.Plan)
	}
}

// A file that can't be read is the accounts read before, not none, to a
// credential's read as well.
func TestUnreadLoginsAreNotNoAccounts(t *testing.T) {
	lockFreeLogins(t)
	n := len(freshLogins())
	if err := os.WriteFile(loginsPath(), []byte(`[{"agent":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := len(freshLogins()); got != n || n == 0 {
		t.Fatalf("%d accounts of a file that doesn't read, %d before", got, n)
	}
	if p, ok := claudeStandInAccount(); !ok || p.Account.User != "on@example.com" {
		t.Fatalf("a request has no account to go to: %+v", p)
	}
	if savedGoogleProject("gemini", "g@example.com") != "proj-1" {
		t.Fatal("a Google account's project is gone")
	}
}

// racingWrites is how many times each of the writers of
// TestReadersRaceRefreshAndSignOut writes.
const racingWrites = 12

// TestLoginsRacer is the other magpie of TestReadersRaceRefreshAndSignOut:
// it changes one account's row again and again.
func TestLoginsRacer(t *testing.T) {
	if os.Getenv("MAGPIE_LOGINS_RACER") == "" {
		t.Skip("run by TestReadersRaceRefreshAndSignOut")
	}
	for n := 1; n <= racingWrites; n++ {
		loginsMu.Lock()
		ls := readLogins()
		found := false
		for i := range ls {
			if ls[i].User == "theirs@example.com" {
				ls[i].Plan, found = strconv.Itoa(n), true
			}
		}
		err := writeLogins(ls)
		loginsMu.Unlock()
		if err != nil || !found {
			t.Fatalf("write %d: %v, found %v", n, err, found)
		}
	}
}

// Requests read the accounts, with no lock, while this magpie refreshes one
// of them over and over, another is signed out, and another magpie writes a
// third. No reader sees an account go missing or a refreshed token go back
// to the one before, the one signed out stays out, and nothing either
// magpie wrote is lost.
func TestReadersRaceRefreshAndSignOut(t *testing.T) {
	savedCodexAccount(t, fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Minute).Unix()), "of": "the old sign-in"}))
	if err := againCodex("leaves@example.com", "acct-leaves"); err != nil {
		t.Fatal(err)
	}
	loginsMu.Lock()
	ls := append(readLogins(), savedLogin{Agent: "plugin:fakeco", User: "theirs@example.com", Home: "k1", Plan: "0", On: true})
	err := writeLogins(ls)
	loginsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	h := holdRefresh(t, false, nil)
	defer filememo.Hold()() // as a request in flight holds what it read

	var out, done atomic.Bool // leaves@ is signed out; the writers are through
	var writers, readers sync.WaitGroup
	defer readers.Wait()
	defer done.Store(true)
	for range 8 {
		readers.Go(func() {
			renewed, theirs := -1, -1
			for !done.Load() {
				gone := out.Load()
				var old, their, leaves bool
				for _, l := range freshLogins() {
					switch l.User {
					case "old@example.com":
						old = true
						var a codexAuth
						if err := json.Unmarshal(l.Auth, &a); err != nil {
							t.Error(err)
						}
						n := strings.Count(a.Tokens.RefreshToken, "-2")
						if n < renewed {
							t.Errorf("a refreshed token went back: refresh %d after %d", n, renewed)
						}
						renewed = n
					case "theirs@example.com":
						their = true
						n, _ := strconv.Atoi(l.Plan)
						if n < theirs {
							t.Errorf("the other magpie's write went back: %d after %d", n, theirs)
						}
						theirs = n
					case "leaves@example.com":
						leaves = true
					}
				}
				if !old || !their {
					t.Errorf("an account went missing: the refreshed %v, the other magpie's %v", old, their)
				}
				if gone && leaves {
					t.Error("the account signed out is back")
				}
				if t.Failed() {
					return
				}
			}
		})
	}
	writers.Go(func() {
		other := exec.Command(os.Args[0], "-test.run=^TestLoginsRacer$", "-test.count=1")
		other.Env = append(os.Environ(), "MAGPIE_LOGINS_RACER=1")
		if out, err := other.CombinedOutput(); err != nil {
			t.Errorf("the other magpie: %v\n%s", err, out)
		}
	})
	writers.Go(func() {
		for n := range racingWrites {
			if _, _, err := renewSavedLogin(context.Background(), "codex", "old@example.com", true); err != nil {
				t.Errorf("refresh %d: %v", n+1, err)
			}
			if n == racingWrites/2 {
				if err := ForgetLogin("codex", "leaves@example.com"); err != nil {
					t.Errorf("signing out: %v", err)
				}
				out.Store(true)
			}
		}
	})
	writers.Wait()
	done.Store(true)
	readers.Wait()

	ls, err = readLoginsFile()
	if err != nil {
		t.Fatal(err)
	}
	refresh := "r-old" + strings.Repeat("-2", racingWrites)
	if got := savedRefreshToken(t, loginOf(t, ls, "codex", "old@example.com")); got != refresh {
		t.Errorf("the refreshed account has %q, want %q", got, refresh)
	}
	if got := loginOf(t, ls, "plugin:fakeco", "theirs@example.com").Plan; got != strconv.Itoa(racingWrites) {
		t.Errorf("the other magpie's last write is %q, want %d", got, racingWrites)
	}
	for _, l := range ls {
		if l.User == "leaves@example.com" {
			t.Error("the account signed out is back in the file")
		}
		if l.Lapsed != "" {
			t.Errorf("%s is said to be expired: %s", l.User, l.Lapsed)
		}
	}
	if n := strings.Count(h.asked(), ",") + 1; n != racingWrites {
		t.Errorf("%d refreshes asked, want %d", n, racingWrites)
	}
}
