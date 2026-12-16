package provider

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// An account's plan follows the plan its usage reading names: one kept
// on its row from before (a move from another plugin, an older reading)
// gives way, on the card and on the row (mayne_wong on X: agy-cli kept
// showing the Google AI Pro an account was moved with after it became
// Ultra, as agy-cli's reading named no plan).
func TestPluginReadingPlanReplacesAKeptOne(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": "a"})
	if err != nil {
		t.Fatal(err)
	}
	if err := SubmitSignInCallback(st.ID, "good"); err != nil {
		t.Fatal(err)
	}
	rowPlan := func() string {
		for _, l := range readLogins() {
			if l.Agent == "plugin:fakeco" && l.User == "a@fake" {
				return l.Plan
			}
		}
		t.Fatal("no row for a@fake")
		return ""
	}
	ls := readLogins()
	for i := range ls {
		if ls[i].Agent == "plugin:fakeco" && ls[i].User == "a@fake" {
			ls[i].Plan = "Google AI Pro"
		}
	}
	if err := writeLogins(ls); err != nil {
		t.Fatal(err)
	}
	if got := rowPlan(); got != "Google AI Pro" {
		t.Fatalf("kept plan %q", got)
	}
	if q := LoginUsage(ctx, "plugin:fakeco")["a@fake"]; q.Error != "" || q.Plan != "Fake Pro" {
		t.Fatalf("card: %+v; want the reading's plan", q)
	}
	if got := rowPlan(); got != "Fake Pro" {
		t.Fatalf("row plan %q after the reading; want Fake Pro", got)
	}
}

func TestPluginAuthMetadataPlanSyncsWithoutClobberingUsage(t *testing.T) {
	claudeHome(t)
	pp := func(plan string) plugin.Provider {
		return plugin.Provider{
			ID:       "agy-tui",
			Name:     "Antigravity (agy TUI)",
			SignedIn: true,
			Accounts: []plugin.Account{{Key: "agy-tui", Type: "api", AccountID: "alice@example.com", Plan: plan}},
		}
	}
	planOf := func(ls []pluginLogin) string {
		if len(ls) != 1 {
			t.Fatalf("got %d logins, want 1", len(ls))
		}
		return ls[0].Plan
	}

	// 1. New account inherits plan from plugin-auth.json metadata.plan immediately.
	if got := planOf(pluginLogins(pp("Google AI Pro"))); got != "Google AI Pro" {
		t.Fatalf("initial plan = %q, want Google AI Pro", got)
	}

	// 2. A newer plan kept from a usage reading is not clobbered by stale metadata.plan.
	keepPluginPlan(pp("Google AI Pro"), "agy-tui", "Google AI Ultra")
	if got := planOf(pluginLogins(pp("Google AI Pro"))); got != "Google AI Ultra" {
		t.Fatalf("plan after usage reading = %q, want Google AI Ultra", got)
	}

	// 3. When plugin-auth.json metadata.plan changes (e.g. model refresh), the row updates.
	if got := planOf(pluginLogins(pp("Google AI Pro · Trial"))); got != "Google AI Pro · Trial" {
		t.Fatalf("plan after metadata change = %q, want Google AI Pro · Trial", got)
	}
}
