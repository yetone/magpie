package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// xiaoyumuxi on Discord: with "Only switch Claude Code's sign-in" on,
// "Switch Claude Code's account automatically" was held on, so a user who
// wanted one account used up before the next had magpie move Claude Code
// to their other account anyway. Under switch-only it is now a switch of
// its own, as Codex's is (#8542): on for a setup saved before the choice,
// and turned off, magpie never moves Claude Code's sign-in, a spent account
// included, while a pick of the user's still signs it in.
func TestClaudeSwitchOnlyAutoSwitchChoice(t *testing.T) {
	home := claudeHome(t)
	cred := claudeSignIn(t, home, time.Now().Add(time.Hour)) // a@example.com, sk-ant-oat01-old
	writeFile(t, home+"/.claude.json", map[string]any{"oauthAccount": map[string]any{"emailAddress": "a@example.com", "accountUuid": "u-a"}})
	rememberLogins(true)
	loginsMu.Lock()
	ls := upsertLogin(readLogins(), savedLogin{Agent: "claude", User: "b@example.com", Plan: "max", On: true, Seen: time.Now().UTC(),
		Auth: mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{"accessToken": "sk-ant-oat01-b", "refreshToken": "sk-ant-ort01-b",
			"expiresAt": time.Now().Add(time.Hour).UnixMilli(), "subscriptionType": "max", "scopes": []string{"user:inference", "user:profile"}}}),
		Profile: mustJSONRaw(t, map[string]any{"emailAddress": "b@example.com", "accountUuid": "u-b"})})
	if err := writeLogins(ls); err != nil {
		t.Fatal(err)
	}
	loginsMu.Unlock()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("usage endpoint read: %s", r.URL)
	}))
	defer fake.Close()
	claudeBase = fake.URL // isolate puts it back

	// a used up, b with room
	used := map[string]float64{"a@example.com": 100, "b@example.com": 10}
	switched := func() string {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		claudeUsage.Lock()
		claudeUsage.m = nil
		claudeUsage.Unlock()
		for user, u := range used {
			NoteClaudeLimits(user, []ClaudeLimit{{Kind: "five_hour", Used: u / 100, ResetsAt: time.Now().Add(time.Hour).Unix()}})
		}
		to, err := SwitchWhenSpent(context.Background(), "claude")
		if err != nil {
			t.Fatal(err)
		}
		return to
	}
	signedInAs := func() string {
		t.Helper()
		b, err := os.ReadFile(cred)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "sk-ant-ort01-b") {
			return "b@example.com"
		}
		return "a@example.com"
	}
	onA := func() {
		t.Helper()
		if err := SwitchLogin("claude", "a@example.com"); err != nil {
			t.Fatal(err)
		}
		setLoginReturn("claude", loginReturn{})
		// as magpie's switch had put it there: one the user signs in to
		// themselves stays while spent (TestOwnSignInToASpentAccountStays)
		signedInByMagpie("claude", "a@example.com")
	}

	if err := SetSwitchOnly("claude", true); err != nil {
		t.Fatal(err)
	}
	onA()
	if p, _ := Find("claude"); !p.AutoSwitchOn() {
		t.Fatal("a switch-only setup saved before the choice doesn't switch by itself")
	}
	if m := SignInMovesOf("claude"); m == nil || m.Mode != "moves" {
		t.Fatalf("switch-only with no choice says %+v, want moves", m)
	}
	if to := switched(); to != "b@example.com" || signedInAs() != "b@example.com" {
		t.Fatalf("switch-only with no choice moved to %q, signed in as %s", to, signedInAs())
	}

	onA()
	if err := SetAutoSwitch("claude", false); err != nil {
		t.Fatalf("turn Claude Code's automatic switch off under switch-only: %v", err)
	}
	if m := SignInMovesOf("claude"); m == nil || m.Mode != "off" || m.ByMagpie {
		t.Fatalf("with the switch off the page says %+v, want off", m)
	}
	if to := switched(); to != "" || signedInAs() != "a@example.com" {
		t.Fatalf("with the switch off magpie moved Claude Code off its used-up account to %q (signed in as %s)", to, signedInAs())
	}
	if claudeLookDue() {
		t.Fatal("with the switch off Claude's sign-in is still looked at every minute")
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"autoSwitchSet": true`) {
		t.Fatalf("the choice was not saved: %s", b)
	}

	// switch-only unticked and ticked again keeps the choice
	if err := SetSwitchOnly("claude", false); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoSwitch("claude", true); err == nil || !strings.Contains(err.Error(), "first") {
		t.Fatalf("turning it on without switch-only = %v", err)
	}
	if err := SetSwitchOnly("claude", true); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "" {
		t.Fatalf("the switch came back with switch-only: moved to %q", to)
	}

	// the user's own pick still signs Claude Code in, and the switch stays off
	if err := SwitchLogin("claude", "b@example.com"); err != nil {
		t.Fatal(err)
	}
	if signedInAs() != "b@example.com" {
		t.Fatal("the user's pick didn't sign Claude Code in")
	}
	if p, _ := Find("claude"); p.AutoSwitchOn() {
		t.Fatal("a pick turned the switch back on")
	}

	onA()
	if err := SetAutoSwitch("claude", true); err != nil {
		t.Fatal(err)
	}
	if m := SignInMovesOf("claude"); m == nil || m.Mode != "moves" {
		t.Fatalf("turned on again it says %+v", m)
	}
	if to := switched(); to != "b@example.com" {
		t.Fatalf("turned on again it moved to %q", to)
	}
}
