package provider

import (
	"context"
	"slices"
	"testing"
)

// plugins#1751: Copilot's /models lists a model whose policy reads
// "enabled" while its billing.restricted_to leaves the account's plan
// out (claude-opus-5.5 is for pro_plus, business, enterprise and max), and
// Copilot answers it 400 "The requested model is not supported." An
// account is listed only the models its plan is named for; one whose plan
// magpie hasn't read is listed them all. The list is the owner's account's
// real reply (testdata/copilot-models-2026-08-01.json).
func TestCopilotListsWhatThePlanIsFor(t *testing.T) {
	signIn(t)
	api, _ := copilotVersionedAPI(t)
	for _, x := range []struct {
		plan, sku string
		want      []string
	}{
		// as a usage reading keeps it (label) and as GitHub says it
		{"Pro", "", []string{"auto", "gpt-6-luna", "grok-4.7", "gpt-4.1"}},
		{"individual", "", []string{"auto", "gpt-6-luna", "grok-4.7", "gpt-4.1"}},
		{"Pro+", "", []string{"auto", "claude-opus-5.5", "gpt-6-luna", "grok-4.7", "gpt-4.1"}},
		{"Max", "free_github_star_quota", []string{"auto", "claude-opus-5.5", "gpt-6-luna", "grok-4.7", "gpt-4.1"}},
		{"Business", "", []string{"auto", "claude-opus-5.5", "gpt-6-luna", "grok-4.7", "gpt-4.1"}},
		{"Free", "free_limited_copilot", []string{"auto", "gpt-6-luna", "gpt-4.1"}},
		// a student's plan, read by its SKU
		{"individual", "free_educational_quota", []string{"auto", "gpt-6-luna", "gpt-4.1"}},
		// a plan with no name here, or none read: the whole list (Auto is
		// listed beside every plan's)
		{"Future_plan", "", []string{"auto", "claude-opus-5.5", "gpt-6-luna", "grok-4.7", "gpt-4.1"}},
		{"", "", []string{"auto", "claude-opus-5.5", "gpt-6-luna", "grok-4.7", "gpt-4.1"}},
	} {
		if err := addCopilotLogin("hubot", x.plan, "gho_plan", ""); err != nil {
			t.Fatal(err)
		}
		if x.sku != "" {
			refreshCopilotEntitlement(copilotApp{User: "hubot", Token: "gho_plan"}, "", x.sku)
		}
		copilotSessions = map[string]copilotSession{"gho_plan": copilotTestSession(api.URL, false)}
		ms, err := copilotModels(context.Background(), copilotApp{User: "hubot", Token: "gho_plan"})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range ms {
			got = append(got, m.ID)
		}
		slices.Sort(got)
		want := slices.Clone(x.want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("plan %q sku %q: listed %v, want %v", x.plan, x.sku, got, want)
		}
		removeCopilotTestLogin(t, "hubot")
	}
}

func removeCopilotTestLogin(t *testing.T, user string) {
	t.Helper()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := slices.DeleteFunc(readLogins(), func(l savedLogin) bool { return l.Agent == "copilot" && l.User == user })
	if err := writeLogins(ls); err != nil {
		t.Fatal(err)
	}
}
