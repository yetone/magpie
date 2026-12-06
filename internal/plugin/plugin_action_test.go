package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// actionSandbox is the fake plugin signed in once (blue@fake), its card
// naming actions, with auth.action to run them when on.
func actionSandbox(t *testing.T, on bool) Provider {
	t.Helper()
	sandbox(t)
	if on {
		t.Setenv("FAKE_ACTIONS", filepath.Join(t.TempDir(), "actions"))
	} else {
		t.Setenv("FAKE_ACTIONS_LIST", "1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	a, err := Authorize(ctx, "fakeco", 1, map[string]string{"where": "work", "team": "blue"}, NewAccount)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Finish(ctx, a.Session, "good"); err != nil {
		t.Fatal(err)
	}
	ps, err := Providers(ctx)
	if err != nil || len(ps) != 1 {
		t.Fatalf("Providers = %+v, %v", ps, err)
	}
	return ps[0]
}

// A host that hasn't read the card yet (a CLI's own, started for the
// press) reads it first, and runs only an action it named.
func TestPluginActionReadsTheCardFirst(t *testing.T) {
	p := actionSandbox(t, true)
	if !p.Actions {
		t.Fatalf("the plugin with auth.action doesn't say it has actions: %+v", p)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := AccountAction(ctx, "fakeco", "", "top-up")
	if err != nil || r.URL != "https://fake.example/top-up?acct=blue%40fake" {
		t.Fatalf("top-up on a fresh host: %+v, %v", r, err)
	}
	for _, id := range []string{"fifth", "Bad ID!", "nolabel", ""} {
		if _, err := AccountAction(ctx, "fakeco", "", id); err == nil || !strings.Contains(err.Error(), "doesn't have the action") {
			t.Fatalf("%q: %v", id, err)
		}
	}
	b, _ := os.ReadFile(os.Getenv("FAKE_ACTIONS"))
	if got := strings.TrimSpace(string(b)); got != "blue@fake top-up" {
		t.Fatalf("pressed %q", got)
	}
	u, err := AccountUsage(ctx, "fakeco", "")
	if err != nil || len(u.Actions) != 4 || u.Actions[0].Label != "Use a banked reset" {
		t.Fatalf("usage: %+v, %v", u.Actions, err)
	}
}

// A plugin with no auth.action names no actions on its card, whatever
// its usage says, and a press is refused.
func TestPluginWithoutActionHook(t *testing.T) {
	p := actionSandbox(t, false)
	if p.Actions {
		t.Fatalf("a plugin with no auth.action says it has actions: %+v", p)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	u, err := AccountUsage(ctx, "fakeco", "")
	if err != nil || len(u.Actions) != 0 {
		t.Fatalf("usage: %+v, %v", u.Actions, err)
	}
	if _, err := AccountAction(ctx, "fakeco", "", "top-up"); err == nil || !strings.Contains(err.Error(), "has no card actions") {
		t.Fatalf("a press: %v", err)
	}
}
