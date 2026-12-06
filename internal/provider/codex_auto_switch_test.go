package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #8542: Switch-only keeps its #1907 default for an old providers.json,
// where no automatic-switch choice was ever written. A new explicit choice
// can then stop magpie moving Codex's sign-in, while the account rows' own
// SwitchLogin remains a manual pick.
func TestCodexSwitchOnlyAutoSwitchChoice(t *testing.T) {
	home := signIn(t) // me@example.com, acct-1
	rememberLogins(true)
	codexSignIn(t, home, "spare@example.com", "r-spare")
	rememberLogins(true)
	codexSignIn(t, home, "me@example.com", "r-1")
	rememberLogins(true)
	used := map[string]float64{"acct-me@example.com": 100, "acct-spare@example.com": 20}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{
			"primary_window": map[string]any{"used_percent": used[r.Header.Get("chatgpt-account-id")], "limit_window_seconds": 18000}}})
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })

	next := func() (string, bool) {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		_, to, _, ok := NextLogin(context.Background(), "codex")
		return to, ok
	}
	signedIn := func() string {
		t.Helper()
		var live codexAuth
		readJSON(filepath.Join(home, ".codex", "auth.json"), &live)
		return live.Tokens.RefreshToken
	}

	if err := SetLoginOn("codex", "spare@example.com", true); err != nil {
		t.Fatal(err)
	}
	if err := SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if m := SignInMovesOf("codex"); m == nil || m.Mode != "moves" {
		t.Fatalf("an old switch-only configuration moves the sign-in by default: %+v", m)
	}
	if to, ok := next(); !ok || to != "spare@example.com" {
		t.Fatalf("old switch-only configuration switched to %q, %v; want spare@example.com", to, ok)
	}

	if err := SetAutoSwitch("codex", false); err != nil {
		t.Fatalf("turn off switch-only's automatic switch: %v", err)
	}
	if m := SignInMovesOf("codex"); m == nil || m.Mode != "off" {
		t.Fatalf("the sign-in is left to the user after the switch is turned off: %+v", m)
	}
	if to, ok := next(); ok || to != "" {
		t.Fatalf("automatic switch moved to %q, %v after it was turned off", to, ok)
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"autoSwitchSet": true`) {
		t.Fatalf("the explicit automatic-switch choice was not saved: %s", b)
	}

	// A restart reads the same explicit choice, and turning only-switch off
	// and on does not lose it.
	if err := SetSwitchOnly("codex", false); err != nil {
		t.Fatal(err)
	}
	if err := SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if to, ok := next(); ok || to != "" {
		t.Fatalf("automatic switch came back after switch-only was toggled: %q, %v", to, ok)
	}

	// The existing manual account pick still signs Codex in with the switch
	// off.
	if err := SwitchLogin("codex", "spare@example.com"); err != nil {
		t.Fatalf("manual switch: %v", err)
	}
	if got := signedIn(); got != "r-spare" {
		t.Fatalf("Codex signed in with %q after the manual pick", got)
	}

	if err := SetAutoSwitch("codex", true); err != nil {
		t.Fatalf("turn the automatic switch back on: %v", err)
	}
	if m := SignInMovesOf("codex"); m == nil || m.Mode != "moves" {
		t.Fatalf("the automatic switch did not come back: %+v", m)
	}
}
