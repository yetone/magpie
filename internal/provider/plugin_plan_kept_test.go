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
