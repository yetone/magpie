package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func piSwitchFakes(t *testing.T, used map[string]float64) (home, piPath string) {
	t.Helper()
	home = signIn(t) // me@example.com, acct-1
	rememberLogins(true)
	codexSignIn(t, home, "spare@example.com", "r-spare")
	rememberLogins(true)
	codexSignIn(t, home, "third@example.com", "r-third")
	rememberLogins(true)
	codexSignIn(t, home, "codex-live@example.com", "r-live") // Codex stays on codex-live@
	rememberLogins(true)

	piPath = filepath.Join(home, ".pi", "agent", "auth.json")
	oldPi := PiAuthPath
	PiAuthPath = func() string { return piPath }
	t.Cleanup(func() { PiAuthPath = oldPi })
	if err := os.MkdirAll(filepath.Dir(piPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(piPath, []byte(`{"anthropic":{"type":"api_key","key":"sk-ant-keep"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pct := used[r.Header.Get("chatgpt-account-id")]
		_ = json.NewEncoder(w).Encode(map[string]any{
			"plan_type": "plus",
			"rate_limit": map[string]any{
				"primary_window": map[string]any{"used_percent": pct, "limit_window_seconds": 18000},
			},
		})
	}))
	t.Cleanup(fake.Close)
	oldBase := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = oldBase })
	return home, piPath
}

func clearUsageCache() {
	loginUsageCache.Lock()
	loginUsageCache.m = nil
	loginUsageCache.Unlock()
}

// ErEbus on Discord: with PiAutoSwitch on and empty PiPool, Pi rotates from
// its spent ChatGPT account to the next enabled account with room, skips the
// account Codex holds, reads back Pi's latest refreshed tokens before moving,
// and preserves other providers in Pi's auth.json.
func TestPiAutoSwitchDefaultPool(t *testing.T) {
	used := map[string]float64{
		"acct-1":                      100, // me@ (Pi starts here, spent)
		"acct-spare@example.com":      25,  // spare@ (enabled, has room)
		"acct-third@example.com":      10,  // third@ (off)
		"acct-codex-live@example.com": 5,   // codex-live@ (Codex holds it!)
	}
	_, piPath := piSwitchFakes(t, used)
	if err := SetLoginOn("codex", "me@example.com", true); err != nil {
		t.Fatal(err)
	}
	if err := SetLoginOn("codex", "spare@example.com", true); err != nil {
		t.Fatal(err)
	}
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	// Simulate Pi refreshing me@'s tokens itself before rotation.
	pisOwn(t, piPath, "rt-from-pi", 30*time.Minute)

	// Off by default: SwitchPiWhenSpent does nothing.
	clearUsageCache()
	if to, err := SwitchPiWhenSpent(context.Background()); err != nil || to != "" {
		t.Fatalf("off by default: to=%q err=%v", to, err)
	}

	// Turn PiAutoSwitch on: moves me@ -> spare@, skipping codex-live@ (Codex's)
	// and third@ (off in default pool).
	if err := SetPiAutoSwitch("codex", true); err != nil {
		t.Fatal(err)
	}
	clearUsageCache()
	to, err := SwitchPiWhenSpent(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if to != "spare@example.com" {
		t.Fatalf("switched Pi to %q, want spare@example.com", to)
	}
	if cur, _ := PiLogin(); cur != "spare@example.com" {
		t.Fatalf("PiLogin = %q, want spare@example.com", cur)
	}
	// Pi's auth.json now holds spare@ and kept anthropic untouched.
	m := readPi(t, piPath)
	if c := piOf(t, piPath); c.Refresh != "r-spare" || c.AccountID != "acct-spare@example.com" {
		t.Fatalf("pi auth.json = %+v", c)
	}
	if piCompact(m["anthropic"]) != `{"type":"api_key","key":"sk-ant-keep"}` {
		t.Fatalf("anthropic entry changed: %s", m["anthropic"])
	}
	// me@'s saved copy in logins.json kept the refresh token Pi had renewed.
	meSaved, meAuth := piSavedOf(t, "me@example.com")
	if meSaved.Pi || meAuth.Tokens.RefreshToken != "rt-from-pi" {
		t.Fatalf("outgoing account read-back failed: pi=%v rt=%q", meSaved.Pi, meAuth.Tokens.RefreshToken)
	}
	// Codex's active account never moved onto Pi's account; Pi never took Codex's.
	if c := codexLookEvery(map[string]SubscriptionQuota{
		"spare@example.com": {User: "spare@example.com", Windows: []QuotaWindow{{Used: 95}}},
	}); c != codexNearOutEvery {
		t.Fatalf("codexLookEvery with near-out Pi account = %v, want %v", c, codexNearOutEvery)
	}
	// While Pi auto-switch is active on an account, idle Codex sessions do not
	// slow polling down to codexIdleLookEvery.
	oldIdle := codexIdle
	codexIdle = func(time.Time) bool { return true }
	t.Cleanup(func() { codexIdle = oldIdle })
	if every, idle := codexEveryAt(loginSwitchEvery, time.Now()); idle || every != loginSwitchEvery {
		t.Fatalf("codexEveryAt with active Pi auto-switch = (%v, %v), want (%v, false)", every, idle, loginSwitchEvery)
	}
}

// ErEbus on Discord: an explicit PiPool restricts Pi auto-rotation to those
// named candidates (including dedicated Pi accounts left off from the gateway),
// while still refusing to touch the account Codex currently holds.
func TestPiAutoSwitchCandidatePoolAndOrderedReturn(t *testing.T) {
	used := map[string]float64{
		"acct-1":                      100, // me@ (Pi starts here, spent)
		"acct-spare@example.com":      5,   // spare@ (on, plenty of room, NOT in PiPool)
		"acct-third@example.com":      30,  // third@ (off from gateway, IN PiPool)
		"acct-codex-live@example.com": 0,   // codex-live@ (Codex holds it, IN PiPool -> must be skipped!)
	}
	_, _ = piSwitchFakes(t, used)
	if err := SetLoginOn("codex", "spare@example.com", true); err != nil {
		t.Fatal(err)
	}
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	if err := SetPiAutoSwitch("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := SetPiPool("codex", []string{"codex-live@example.com", "third@example.com", "ME@example.com", "third@example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := PiPool(); !slices.Equal(got, []string{"codex-live@example.com", "third@example.com", "ME@example.com"}) {
		t.Fatalf("PiPool dedup = %v", got)
	}

	clearUsageCache()
	to, err := SwitchPiWhenSpent(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if to != "third@example.com" {
		t.Fatalf("with PiPool set, switched to %q, want third@example.com (skipping codex-live@ and non-pool spare@)", to)
	}

	// Under default (Smart) routing, Pi stays on third@ even when me@ recovers.
	used["acct-1"] = 10
	clearUsageCache()
	if to, err := SwitchPiWhenSpent(context.Background()); err != nil || to != "" {
		t.Fatalf("under Smart routing Pi should stay on third@, got %q err=%v", to, err)
	}

	// Under Ordered routing, Pi returns to me@ once me@ has room again.
	if err := SetRouting("codex", Ordered); err != nil {
		t.Fatal(err)
	}
	clearUsageCache()
	if to, err := SwitchPiWhenSpent(context.Background()); err != nil || to != "me@example.com" {
		t.Fatalf("under Ordered routing Pi should return to me@, got %q err=%v", to, err)
	}

	// NextPiInOrder rotates manually within PiPool (skipping Codex's account).
	used["acct-third@example.com"] = 40
	clearUsageCache()
	next, over, err := NextPiInOrder(context.Background())
	if err != nil || over || next != "third@example.com" {
		t.Fatalf("NextPiInOrder = (%q, %v, %v), want (third@example.com, false, nil)", next, over, err)
	}
}

// Mirror keeps PiAutoSwitch and PiPool local to this computer across sync.
func TestPiAutoSwitchStaysLocalAcrossMirror(t *testing.T) {
	used := map[string]float64{"acct-1": 10}
	_, _ = piSwitchFakes(t, used)
	if err := SetPiAutoSwitch("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := SetPiPool("codex", []string{"me@example.com", "spare@example.com"}); err != nil {
		t.Fatal(err)
	}
	f, err := read()
	if err != nil {
		t.Fatal(err)
	}
	incoming := slices.Clone(f.Providers)
	for i := range incoming {
		if incoming[i].ID == "codex" {
			incoming[i].PiAutoSwitch = false
			incoming[i].PiPool = nil
		}
	}
	if err := Mirror(incoming, nil); err != nil {
		t.Fatal(err)
	}
	if !PiAutoSwitchOn() {
		t.Fatal("Mirror cleared local PiAutoSwitch")
	}
	if got := PiPool(); !slices.Equal(got, []string{"me@example.com", "spare@example.com"}) {
		t.Fatalf("Mirror cleared local PiPool: %v", got)
	}
}
