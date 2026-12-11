package provider

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// visamzh on X: an account removed from ChatGPT's provider stayed listed
// under Resets and Warm up in its editor for good, with no way there to
// clear it. Removing a Codex account drops what was set for it (its
// auto-use resets, its own warm-up time and that time's zone), and leaves
// the other account's as it was. A settings file that can't be read is
// unknown: the account is still removed, and the file isn't written.
func TestForgetCodexDropsWhatWasSetForIt(t *testing.T) {
	home := signIn(t)
	rememberLogins(true)
	codexSignIn(t, home, "work@example.com", "r-work")
	rememberLogins(true)
	const zone = "Pacific/Kiritimati" // +14, never the test machine's own
	for _, u := range []string{"me@example.com", "work@example.com"} {
		if err := SetCodexAutoResetCase(u, ResetCaseWeek, true); err != nil {
			t.Fatal(err)
		}
		if err := SetCodexAutoResetCase(u, ResetCaseExpiring, false); err != nil {
			t.Fatal(err)
		}
		if err := SetCodexWarmAt(u, "09:00", zone); err != nil {
			t.Fatal(err)
		}
	}
	if s := settings.Load(); len(s.CodexAutoReset) != 2 || len(s.CodexAutoResetOnly) != 2 || len(s.CodexWarmAtOf) != 2 || s.ClockZones[settings.ClockCodexWarmOf("me@example.com")] != zone {
		t.Fatalf("set up: %v %v %v %v", s.CodexAutoReset, s.CodexAutoResetOnly, s.CodexWarmAtOf, s.ClockZones)
	}

	// removed in another case than it was saved in
	if err := ForgetLogin("codex", "ME@example.com"); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	if !slices.Equal(s.CodexAutoReset, []string{"work@example.com"}) {
		t.Errorf("auto-use resets: %v", s.CodexAutoReset)
	}
	if len(s.CodexAutoResetOnly) != 1 || s.CodexAutoResetOnly["work@example.com"] != ResetCaseWeek {
		t.Errorf("auto-use resets kept to one time: %v", s.CodexAutoResetOnly)
	}
	if len(s.CodexWarmAtOf) != 1 || s.CodexWarmAtOf["work@example.com"] != "09:00" {
		t.Errorf("own warm-up times: %v", s.CodexWarmAtOf)
	}
	if _, ok := s.ClockZones[settings.ClockCodexWarmOf("me@example.com")]; ok || s.ClockZones[settings.ClockCodexWarmOf("work@example.com")] != zone {
		t.Errorf("zones: %v", s.ClockZones)
	}

	// settings that can't be read: the last account still goes (Codex
	// signed out), and nothing is written over the file
	bad := []byte(`{"codexAutoReset": ["work@example.com"],`)
	if err := os.WriteFile(settings.Path(), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ForgetLogin("codex", "work@example.com"); err != nil {
		t.Fatal(err)
	}
	if ls := Logins("codex"); len(ls) != 0 {
		t.Fatalf("still listed: %+v", ls)
	}
	if b, _ := os.ReadFile(settings.Path()); !bytes.Equal(b, bad) {
		t.Fatalf("an unreadable settings file was written over: %s", b)
	}
}
