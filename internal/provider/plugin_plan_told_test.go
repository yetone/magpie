package provider

import (
	"slices"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// toldPlans is what OnPlan is told while the test runs.
func toldPlans(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var told []string
	planHooks.Lock()
	was := planHooks.fs
	planHooks.fs = []func(agent, user string){func(agent, user string) {
		mu.Lock()
		told = append(told, agent+" "+user)
		mu.Unlock()
	}}
	planHooks.Unlock()
	t.Cleanup(func() {
		planHooks.Lock()
		planHooks.fs = was
		planHooks.Unlock()
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := told
		told = nil
		return out
	}
}

// OnPlan is told of the account whose plan is read as another, by its
// usage reading or by the plugin's own sign-ins, and of one signed in to
// again: what it was refused for its plan is asked once more. Not of a
// reading that says the plan it had.
func TestOnPlanToldOfAChangedPlan(t *testing.T) {
	claudeHome(t)
	told := toldPlans(t)
	pp := func(plan string) plugin.Provider {
		return plugin.Provider{ID: "minimax-code", Name: "MiniMax Code", SignedIn: true, Accounts: []plugin.Account{
			{Key: "minimax-code", Type: "oauth", AccountID: "a@example.com", Plan: plan},
			{Key: "minimax-code#2", Type: "oauth", AccountID: "b@example.com"},
		}}
	}
	want := func(what string, w ...string) {
		t.Helper()
		if got := told(); !slices.Equal(got, w) {
			t.Fatalf("%s: told %q, want %q", what, got, w)
		}
	}
	const a, b = "plugin:minimax-code a@example.com", "plugin:minimax-code b@example.com"
	pluginLogins(pp("Free"))
	want("the accounts first listed")
	keepPluginPlan(pp("Free"), "minimax-code", "Free")
	want("the plan it had")
	keepPluginPlan(pp("Free"), "minimax-code", "Plus")
	want("a reading naming another", a)
	keepPluginPlan(pp("Free"), "minimax-code", "Plus")
	want("the same reading again")
	pluginLogins(pp("Free"))
	want("listed again")
	pluginLogins(pp("Max"))
	want("another plan in the plugin's sign-ins", a)
	keepPluginPlan(pp("Max"), "minimax-code#2", "")
	want("a reading naming none")
	clearPluginLapse(plugin.Saved{Provider: "minimax-code", Account: "minimax-code#2"})
	want("signed in again", b)
}
