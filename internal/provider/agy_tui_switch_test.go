package provider

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
)

// agyTUIWorld is agyWorld with agy-tui's plugin in agy-cli's place: both
// a@x.com and b@x.com have a home of their own there, and agy is signed in
// to a@x.com in the stand-in keyring. It answers a's home too.
func agyTUIWorld(t *testing.T) (w *agyWorldT, aHome string) {
	t.Helper()
	w = agySwitchSeams(t)
	agyPluginAdded(t, agyTUIID, "Antigravity", AgyTUIPackage)
	agyTUISignedIn(t)
	aHome, w.bHome = agyTUIAccountHome("homea0001"), agyTUIAccountHome("homeb0001")
	agyHomeSignIn(t, aHome, agyValue("a@x.com", "ra", "acc-a", time.Now().Add(time.Hour)))
	agyHomeSignIn(t, w.bHome, agyValue("b@x.com", "rb", "acc-b", time.Now().Add(-time.Minute)))
	if err := SetSwitchOnly(agyTUIID, true); err != nil {
		t.Fatal(err)
	}
	return w, aHome
}

func agyTUISignedIn(t *testing.T) {
	t.Helper()
	writePluginAuth(t, map[string]any{
		"agy-tui":        map[string]any{"type": "api", "key": "agy-tui:homea0001", "metadata": map[string]any{"email": "a@x.com", "agyHome": "homea0001"}},
		"agy-tui#bbbbbb": map[string]any{"type": "api", "key": "agy-tui:homeb0001", "metadata": map[string]any{"email": "b@x.com", "agyHome": "homeb0001"}},
	})
}

func agyHomeSignIn(t *testing.T, home, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(agyTokenFile(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyTokenFile(home), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func agyHomeHolds(t *testing.T, home string) string {
	t.Helper()
	b, err := os.ReadFile(agyTokenFile(home))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// With Only switch agy's sign-in on, picking one of agy-tui's accounts
// signs agy in to it with a copy: the keyring holds its renewed sign-in,
// and each account keeps its home and its place in plugin-auth.json, for
// the gateway serves both from there (Paid_Lin on X). The renewed sign-in
// is written back to the account's home, what the keyring held is kept in
// a 0600 copy, and the switch is recorded.
func TestAgyTUISwitchCopiesTheSignIn(t *testing.T) {
	w, aHome := agyTUIWorld(t)
	if p, err := Find(agyTUIID); err != nil || !p.SwitchOnly || p.KeptToAgent() || !p.On() {
		t.Fatalf("Find = %+v, %v: agy-tui's accounts no longer serve once agy is switched with them", p, err)
	}
	if got := agyFirstOf(agyTUIID); got != "a@x.com" {
		t.Fatalf("first is %q", got)
	}
	was, aWas, auth := w.kr.value, agyHomeHolds(t, aHome), agyAuthEmails(t)
	if err := SwitchLogin(agyTUIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	s, err := agyParse(w.kr.value)
	if err != nil || s.Email != "b@x.com" || s.refreshToken() != "rb" || s.Token["access_token"] != "fresh-b" {
		t.Fatalf("the keyring holds %s", w.kr.value)
	}
	if !s.expiry().After(time.Now().Add(50 * time.Minute)) {
		t.Fatalf("the renewed sign-in's expiry is %v", s.expiry())
	}
	if w.google.Load() != 1 {
		t.Fatalf("Google was asked %d times", w.google.Load())
	}
	if got, err := agyParse(agyHomeHolds(t, w.bHome)); err != nil || got.Email != "b@x.com" || got.refreshToken() != "rb" || got.Token["access_token"] != "fresh-b" {
		t.Fatalf("b's home holds %+v, %v: it has to go on serving, renewed", got, err)
	}
	if got := agyHomeHolds(t, aHome); got != aWas {
		t.Fatalf("a's home was changed: %s", got)
	}
	if got := agyAuthEmails(t); len(got) != 2 || got["agy-tui"] != auth["agy-tui"] || got["agy-tui#bbbbbb"] != auth["agy-tui#bbbbbb"] {
		t.Fatalf("plugin-auth.json: %v, was %v", got, auth)
	}
	if got := agyFirstOf(agyTUIID); got != "b@x.com" {
		t.Fatalf("first is %q after the switch", got)
	}
	if fi, err := os.Stat(agyBackupPath()); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("backup: %v, %v", fi, err)
	}
	if b, _ := os.ReadFile(agyBackupPath()); string(b) != was {
		t.Fatalf("the backup holds %s", b)
	}
	if at := AgySwitchedAt(); time.Since(at) > time.Minute {
		t.Fatalf("switched at %v", at)
	}
	if got, err := AgySwitches(); err != nil || len(got) != 1 || got[0].From != "a@x.com" || got[0].To != "b@x.com" {
		t.Fatalf("switches noted: %+v", got)
	}
}

// Picking the account agy is on already asks Google nothing and writes no
// keyring; only the list's order moves.
func TestAgyTUISwitchToAgysOwnAccount(t *testing.T) {
	w, _ := agyTUIWorld(t)
	w.kr.value = agyValue("b@x.com", "rb-own", "acc-own", time.Now().Add(time.Hour))
	was, bWas := w.kr.value, agyHomeHolds(t, w.bHome)
	if err := SwitchLogin(agyTUIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if w.kr.value != was || len(w.kr.writes) != 0 || w.google.Load() != 0 || agyHomeHolds(t, w.bHome) != bWas {
		t.Fatalf("%d keyring writes, %d Google calls", len(w.kr.writes), w.google.Load())
	}
	if got := agyFirstOf(agyTUIID); got != "b@x.com" {
		t.Fatalf("first is %q", got)
	}
}

// With agy signed in to no one, the pick signs it in; there is nothing to
// keep a copy of.
func TestAgyTUISwitchWithAgySignedOut(t *testing.T) {
	w, _ := agyTUIWorld(t)
	w.kr.value = ""
	if err := SwitchLogin(agyTUIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if s, err := agyParse(w.kr.value); err != nil || s.Email != "b@x.com" || s.Token["access_token"] != "fresh-b" {
		t.Fatalf("the keyring holds %s", w.kr.value)
	}
	if _, err := os.Stat(agyBackupPath()); err == nil {
		t.Fatal("a copy of no sign-in was kept")
	}
	if got, err := AgySwitches(); err != nil || len(got) != 1 || got[0].From != "" || got[0].To != "b@x.com" {
		t.Fatalf("switches noted: %+v", got)
	}
}

// The homes from before the plugin moved its state folder are found too.
func TestAgyTUISwitchFromTheOldStateFolder(t *testing.T) {
	w, _ := agyTUIWorld(t)
	old := filepath.Join(os.Getenv("XDG_STATE_HOME"), agyTUIOldStateDir, "accounts", "homeb0001")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(w.bHome, old); err != nil {
		t.Fatal(err)
	}
	if err := SwitchLogin(agyTUIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if s, err := agyParse(w.kr.value); err != nil || s.Email != "b@x.com" {
		t.Fatalf("the keyring holds %s", w.kr.value)
	}
	if s, err := agyParse(agyHomeHolds(t, old)); err != nil || s.Token["access_token"] != "fresh-b" {
		t.Fatalf("the old folder's home holds %+v, %v", s, err)
	}
	if agySignedInAt(w.bHome) {
		t.Fatal("a second home was made in the new folder")
	}
}

// Whatever stops a switch leaves agy, both homes and the order as they
// were, and says why.
func TestAgyTUISwitchRefusals(t *testing.T) {
	other := agyValue("c@x.com", "rc", "acc-c", time.Now().Add(time.Hour))
	cases := []struct {
		name string
		set  func(t *testing.T, w *agyWorldT)
		user string
		says string
		// changes: the case itself changes b's home
		changes bool
	}{
		{"keyring unreadable", func(t *testing.T, w *agyWorldT) { w.kr.readErr = os.ErrPermission }, "", "doesn't know who agy is signed in to", false},
		{"keyring holds something else", func(t *testing.T, w *agyWorldT) {
			w.kr.value = "go-keyring-base64:" + base64.StdEncoding.EncodeToString([]byte("not json"))
		}, "", "isn't one magpie can read", false},
		{"agy on an account with no home here", func(t *testing.T, w *agyWorldT) { w.kr.value = other }, "", "add it there first", false},
		{"no such account", nil, "z@x.com", "no Antigravity account", false},
		{"in a turn", func(t *testing.T, w *agyWorldT) {
			home, _ := os.UserHomeDir()
			if err := os.WriteFile(agyConversation(t, home, "c1.db-wal"), []byte("step"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "", "middle of a turn", false},
		{"agy running", func(t *testing.T, w *agyWorldT) {
			agyRunning(t, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
		}, "", "agy", false},
		{"home without a sign-in", func(t *testing.T, w *agyWorldT) {
			if err := os.Remove(agyTokenFile(w.bHome)); err != nil {
				t.Fatal(err)
			}
		}, "", "can't be read; sign in to it again", true},
		{"home of another account", func(t *testing.T, w *agyWorldT) { agyHomeSignIn(t, w.bHome, other) }, "", "holds another account's sign-in", true},
		{"no home named", func(t *testing.T, w *agyWorldT) {
			writePluginAuth(t, map[string]any{
				"agy-tui":        map[string]any{"type": "api", "key": "agy-tui:homea0001", "metadata": map[string]any{"email": "a@x.com", "agyHome": "homea0001"}},
				"agy-tui#bbbbbb": map[string]any{"type": "api", "key": "agy-tui:../b", "metadata": map[string]any{"email": "b@x.com", "agyHome": "../b"}},
			})
		}, "", "names no home magpie knows", false},
		{"Google refuses it", func(t *testing.T, w *agyWorldT) { w.refuse.Store(true) }, "", "sign in to it again", false},
		{"Google unreachable", func(t *testing.T, w *agyWorldT) { w.googleUp.Store(false) }, "", "has run out", false},
		{"renewed for a request meanwhile", func(t *testing.T, w *agyWorldT) {
			f := func() { agyHomeSignIn(t, w.bHome, agyValue("b@x.com", "rb2", "acc-b2", time.Now().Add(time.Hour))) }
			w.during.Store(&f)
		}, "", "changed while magpie was renewing it", true},
		{"the keyring keeps another", func(t *testing.T, w *agyWorldT) {
			w.kr.keeps = func(v string) string {
				if s, err := agyParse(v); err == nil && s.Email == "b@x.com" {
					return other
				}
				return v
			}
		}, "", "didn't keep", false},
		{"the keyring keeps an older sign-in of the account", func(t *testing.T, w *agyWorldT) {
			w.kr.keeps = func(v string) string {
				if s, err := agyParse(v); err == nil && s.Email == "b@x.com" {
					return agyValue("b@x.com", "rb-old", "acc-old", time.Now().Add(time.Hour))
				}
				return v
			}
		}, "", "didn't keep", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, aHome := agyTUIWorld(t)
			if c.set != nil {
				c.set(t, w)
			}
			was, aWas := w.kr.value, agyHomeHolds(t, aHome)
			user := c.user
			if user == "" {
				user = "b@x.com"
			}
			err := SwitchLogin(agyTUIID, user)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("err = %v, want %q in it", err, c.says)
			}
			if w.kr.value != was {
				t.Fatalf("the keyring holds %s", w.kr.value)
			}
			if got := agyHomeHolds(t, aHome); got != aWas {
				t.Fatalf("a's home was changed: %s", got)
			}
			if !c.changes {
				if s, err := agyParse(agyHomeHolds(t, w.bHome)); err != nil || s.Email != "b@x.com" || s.refreshToken() != "rb" {
					t.Fatalf("b's home holds %+v, %v", s, err)
				}
			}
			if got := agyFirstOf(agyTUIID); got != "a@x.com" {
				t.Fatalf("first is %q after a refused switch", got)
			}
			if sw, err := AgySwitches(); err != nil || len(sw) != 0 || !AgySwitchedAt().IsZero() {
				t.Fatalf("a refused switch was noted: %v, %+v, %v", AgySwitchedAt(), sw, err)
			}
		})
	}
	// what was renewed for a request while Google was asked is kept
	w, _ := agyTUIWorld(t)
	f := func() { agyHomeSignIn(t, w.bHome, agyValue("b@x.com", "rb2", "acc-b2", time.Now().Add(time.Hour))) }
	w.during.Store(&f)
	if err := SwitchLogin(agyTUIID, "b@x.com"); err == nil {
		t.Fatal("switched on a sign-in that changed meanwhile")
	}
	if s, err := agyParse(agyHomeHolds(t, w.bHome)); err != nil || s.refreshToken() != "rb2" {
		t.Fatalf("b's home holds %+v, %v: the request's renewal was written over", s, err)
	}
}

// With Only switch agy's sign-in off, as it is for everyone until they
// turn it on, a pick among agy-tui's accounts moves only the order: agy's
// own sign-in isn't read into, written or renewed.
func TestAgyTUISwitchOffLeavesKeyring(t *testing.T) {
	w, _ := agyTUIWorld(t)
	if err := SetSwitchOnly(agyTUIID, false); err != nil {
		t.Fatal(err)
	}
	was, bWas := w.kr.value, agyHomeHolds(t, w.bHome)
	if err := SwitchLogin(agyTUIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if got := agyFirstOf(agyTUIID); got != "b@x.com" {
		t.Fatalf("first is %q", got)
	}
	if w.kr.value != was || len(w.kr.writes) != 0 || w.google.Load() != 0 || agyHomeHolds(t, w.bHome) != bWas {
		t.Fatalf("%d keyring writes, %d Google calls", len(w.kr.writes), w.google.Load())
	}
	if _, err := os.Stat(agyBackupPath()); err == nil {
		t.Fatal("agy's sign-in was copied with the switch off")
	}
	if got, err := AgySwitches(); err != nil || len(got) != 0 {
		t.Fatalf("switches noted: %+v", got)
	}
}

// agy has one sign-in, so one of its two subscriptions switches it:
// turning it on for one turns it off, with Switch automatically, for the
// other.
func TestAgySwitcherIsOneOfTheTwo(t *testing.T) {
	agyTUIWorld(t)
	agyCLIBeside(t)
	if err := SetAutoSwitch(agyTUIID, true); err != nil {
		t.Fatal(err)
	}
	if got := AgySwitcher(); got != agyTUIID {
		t.Fatalf("AgySwitcher = %q", got)
	}
	if err := SetSwitchOnly(agyCLIID, true); err != nil {
		t.Fatal(err)
	}
	if got := AgySwitcher(); got != agyCLIID {
		t.Fatalf("AgySwitcher = %q after agy-cli was turned on", got)
	}
	if p, err := Find(agyTUIID); err != nil || p.SwitchOnly || p.AutoSwitch {
		t.Fatalf("agy-tui still switches agy: %+v, %v", p, err)
	}
	if err := SetSwitchOnly(agyTUIID, true); err != nil {
		t.Fatal(err)
	}
	if got := AgySwitcher(); got != agyTUIID {
		t.Fatalf("AgySwitcher = %q after agy-tui was turned on again", got)
	}
	if p, err := Find(agyTUIID); err != nil || p.AutoSwitch {
		t.Fatalf("Switch automatically came back by itself: %+v, %v", p, err)
	}
}

// Switch automatically works for agy-tui's accounts as for agy-cli's: at
// the spent share of the account agy is on, to the next with room, once
// agy has quit; never by itself unless it is on.
func TestAgyTUISwitchesByItselfWhenSpent(t *testing.T) {
	soon := time.Now().Add(3 * time.Hour)
	left := func(gemini float64) SubscriptionQuota {
		return SubscriptionQuota{Windows: []QuotaWindow{agyPoolWindow("Gemini", gemini, soon)}}
	}
	for _, c := range []struct {
		name string
		auto bool
		a, b float64
		to   string
	}{
		{"off by default", false, 100, 5, ""},
		{"a spent, b has room", true, 99, 5, "b@x.com"},
		{"both spent", true, 100, 98, ""},
		{"a has room", true, 60, 0, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, _ := agyTUIWorld(t)
			if c.auto {
				if err := SetAutoSwitch(agyTUIID, true); err != nil {
					t.Fatal(err)
				}
			}
			agyUsageOf(t, agyTUIID, map[string]SubscriptionQuota{"a@x.com": left(c.a), "b@x.com": left(c.b)})
			to, waiting, err := SwitchAgyWhenSpent(context.Background())
			if err != nil || waiting || to != c.to {
				t.Fatalf("SwitchAgyWhenSpent = %q, %v, %v; want %q", to, waiting, err, c.to)
			}
			s, err := agyParse(w.kr.value)
			if err != nil || s.Email != firstNonEmpty(c.to, "a@x.com") || agyFirstOf(agyTUIID) != s.Email {
				t.Fatalf("agy is on %q (%v), first is %q", s.Email, err, agyFirstOf(agyTUIID))
			}
		})
	}
	t.Run("waits for agy", func(t *testing.T) {
		w, _ := agyTUIWorld(t)
		if err := SetAutoSwitch(agyTUIID, true); err != nil {
			t.Fatal(err)
		}
		agyUsageOf(t, agyTUIID, map[string]SubscriptionQuota{"a@x.com": left(100), "b@x.com": left(0)})
		agyRunning(t, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
		if to, waiting, err := SwitchAgyWhenSpent(context.Background()); err != nil || !waiting || to != "" || len(w.kr.writes) != 0 {
			t.Fatalf("with agy running = %q, %v, %v; %d writes", to, waiting, err, len(w.kr.writes))
		}
		if got := AgyWaiting(); got == nil || got.From != "a@x.com" || got.To != "b@x.com" || !slices.Equal(got.PIDs, []int{20}) {
			t.Fatalf("AgyWaiting = %+v", got)
		}
		agyRunning(t)
		if to, waiting, err := SwitchAgyWhenSpent(context.Background()); err != nil || waiting || to != "b@x.com" {
			t.Fatalf("once it quit = %q, %v, %v", to, waiting, err)
		}
		if got := AgyWaiting(); got != nil {
			t.Fatalf("AgyWaiting after the switch = %+v", got)
		}
	})
}

// A pick made in the window while agy runs is kept and made once agy has
// quit, for agy-tui's accounts too.
func TestAgyTUIPickWaitsForAgy(t *testing.T) {
	w, aHome := agyTUIWorld(t)
	aWas := agyHomeHolds(t, aHome)
	agyRunning(t, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
	pick, err := SwitchLoginHow(agyTUIID, "b@x.com")
	if err != nil || pick == nil || !pick.Waiting || pick.To != "b@x.com" || !slices.Equal(pick.PIDs, []int{20}) {
		t.Fatalf("SwitchLoginHow with agy running = %+v, %v", pick, err)
	}
	if len(w.kr.writes) != 0 || agyFirstOf(agyTUIID) != "a@x.com" {
		t.Fatalf("written %d times, first %q", len(w.kr.writes), agyFirstOf(agyTUIID))
	}
	if got := AgyWaiting(); got == nil || !got.Picked || got.From != "a@x.com" || got.To != "b@x.com" {
		t.Fatalf("AgyWaiting for the pick = %+v", got)
	}
	retryAgyPick(context.Background())
	if len(w.kr.writes) != 0 {
		t.Fatal("switched with agy still running")
	}
	agyRunning(t)
	retryAgyPick(context.Background())
	if s, err := agyParse(w.kr.value); err != nil || s.Email != "b@x.com" || agyFirstOf(agyTUIID) != "b@x.com" || AgyWaiting() != nil {
		t.Fatalf("once agy quit: the keyring has %q (%v), first %q, waiting %+v", s.Email, err, agyFirstOf(agyTUIID), AgyWaiting())
	}
	if got := agyHomeHolds(t, aHome); got != aWas {
		t.Fatalf("a's home was changed: %s", got)
	}
}

// agyCLIBeside adds agy-cli, signed in, beside agyTUIWorld's agy-tui.
func agyCLIBeside(t *testing.T) {
	t.Helper()
	agyPluginsAdded(t, plugin.Provider{ID: agyTUIID, Name: "Antigravity", Spec: AgyTUIPackage},
		plugin.Provider{ID: agyCLIID, Name: "Antigravity CLI", Spec: agyCLIPackage})
	both, err := plugin.AuthEntries()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{"agy-cli": map[string]any{"type": "api", "key": "agy", "metadata": map[string]any{"email": "a@x.com"}}}
	for k, e := range both {
		m[k] = e
	}
	writePluginAuth(t, m)
}

// The tick a waiting pick asks is agy-tui's own: agy-cli beside it, not
// ticked, doesn't drop the pick, and agy-tui's turned off does.
func TestAgyTUIPickAsksItsOwnTick(t *testing.T) {
	w, _ := agyTUIWorld(t)
	agyCLIBeside(t)
	if p, err := Find(agyCLIID); err != nil || p.SwitchOnly {
		t.Fatalf("agy-cli = %+v, %v, want it here and not ticked", p, err)
	}
	held := func(user string) {
		t.Helper()
		agyRunning(t, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
		if pick, err := SwitchLoginHow(agyTUIID, user); err != nil || pick == nil || !pick.Waiting {
			t.Fatalf("SwitchLoginHow with agy running = %+v, %v", pick, err)
		}
		agyRunning(t)
	}
	held("b@x.com")
	retryAgyPick(context.Background())
	if s, err := agyParse(w.kr.value); err != nil || s.Email != "b@x.com" || AgyWaiting() != nil {
		t.Fatalf("once agy quit: the keyring has %q (%v), waiting %+v", s.Email, err, AgyWaiting())
	}
	held("a@x.com")
	writes := len(w.kr.writes)
	if err := SetSwitchOnly(agyTUIID, false); err != nil {
		t.Fatal(err)
	}
	retryAgyPick(context.Background())
	if len(w.kr.writes) != writes || AgyWaiting() != nil {
		t.Fatalf("with the tick off: written %d times more, waiting %+v", len(w.kr.writes)-writes, AgyWaiting())
	}
}
