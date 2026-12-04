package provider

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

// An X user: a group from the gallery sent three of its rules to
// opencode-go/deepseek-v4.1-flash, which their magpie hadn't, while it
// had DeepSeek V4. Importing left the member and its rules out. Now the
// GUI's preview and import send such a member to the nearest model of
// its family here (WithNear), which the user may change or leave out.
func nearShared() SharedGroup {
	return SharedGroup{Magpie: ShareMark, Version: ShareVersion, Group: Group{
		ID: "mixed", Name: "Mixed", Routing: Ordered,
		Members: []string{"codex-x/gpt-6.2-sol", "opencode-go/deepseek-v4.1-flash", "codex-x/gpt-image-2", "gone/kimi-k3.1-pro"},
		Rules: []Rule{
			{Use: "opencode-go/deepseek-v4.1-flash", Tokens: 1000},
			{Use: "codex-x/gpt-6.2-sol", Tokens: 9000},
			{Use: "gone/kimi-k3.1-pro", Tokens: 20000},
		},
	}}
}

func TestImportSendsAMissingMemberToTheNearestHere(t *testing.T) {
	shareHome(t,
		Provider{ID: "ds", Name: "DeepSeek", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"deepseek-v3.2", "deepseek-v4-pro", "deepseek-v4"}},
		Provider{ID: "oai", Name: "OpenAI", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.1-sol", "gpt-6.2-astra"}},
	)
	s := nearShared()
	use := WithNear(s, nil)
	want := map[string]string{
		"opencode-go/deepseek-v4.1-flash": "ds/deepseek-v4", // flash isn't here: the one with no tier word apart from it
		"codex-x/gpt-6.2-sol":             "oai/gpt-6.1-sol",
		// gpt-image-2 makes images, and no Kimi is here: left out
	}
	if !maps.Equal(use, want) {
		t.Fatalf("WithNear = %v, want %v", use, want)
	}
	plan := PlanImport(s, use, false)
	for _, m := range plan.Members {
		if m.Here != want[m.Shared] || m.Near != want[m.Shared] {
			t.Fatalf("plan member %+v: want here and near %q", m, want[m.Shared])
		}
	}
	if plan.Dropped != 1 {
		t.Fatalf("plan drops %d rules, want only Kimi's", plan.Dropped)
	}
	res, err := ImportShared(s, use, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Instead) != 0 || !slices.Equal(res.Other, []string{"codex-x/gpt-6.2-sol → oai/gpt-6.1-sol", "opencode-go/deepseek-v4.1-flash → ds/deepseek-v4"}) ||
		!slices.Equal(res.Missing, []string{"codex-x/gpt-image-2", "gone/kimi-k3.1-pro"}) || res.Rules != 1 {
		t.Fatalf("imported %+v", res)
	}
	g := sharedAt(t, res.ID)
	if !slices.Equal(g.Members, []string{"oai/gpt-6.1-sol", "ds/deepseek-v4"}) || len(g.Rules) != 2 || g.Rules[0].Use != "ds/deepseek-v4" {
		t.Fatalf("group %+v", g)
	}

	// the user's say goes over the nearest: another model, or none
	mine := WithNear(s, map[string]string{"opencode-go/deepseek-v4.1-flash": "ds/deepseek-v4-pro", "codex-x/gpt-6.2-sol": ""})
	if mine["opencode-go/deepseek-v4.1-flash"] != "ds/deepseek-v4-pro" || mine["codex-x/gpt-6.2-sol"] != "" {
		t.Fatalf("WithNear over the user's picks = %v", mine)
	}
	if plan := PlanImport(s, mine, false); plan.Members[0].Here != "" || plan.Members[0].Near != "oai/gpt-6.1-sol" || plan.Members[1].Here != "ds/deepseek-v4-pro" {
		t.Fatalf("plan with the user's picks %+v", plan.Members)
	}

	// without WithNear (the CLI, a pasted text's ImportGroup), as before:
	// none of its members here, nothing to add
	var none *ShareError
	if _, err := ImportShared(s, nil, false); !errors.As(err, &none) || none.Why != "none_here" || len(none.Models) != 4 {
		t.Fatalf("import with no say: %v", err)
	}
}

// A member's tier word picks among a family's models, its effort goes
// with it, and a model of another tier only when neither names one.
func TestNearHere(t *testing.T) {
	shareHome(t,
		Provider{ID: "ds", Name: "DeepSeek", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"deepseek-v4-pro", "deepseek-v4-flash", "deepseek-v3.2"}},
		Provider{ID: "an", Name: "Anthropic", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"claude-sonnet-5-5", "claude-opus-5-1"}},
	)
	entries := providerEntries()
	for m, want := range map[string]string{
		"gone/deepseek-v4.1-flash:high": "ds/deepseek-v4-flash:high",
		"gone/DeepSeek-V4.1-Pro":        "ds/deepseek-v4-pro",
		"gone/deepseek-chat":            "ds/deepseek-v3.2", // chat is a tier none here names: the one naming none
		"gone/claude-opus-5-5":          "an/claude-opus-5-1",
		"gone/claude-haiku-5-5":         "",
		"gone/gpt-6.2-sol":              "",
		"group/elsewhere":               "",
		"gone/m9":                       "", // one letter says no family
	} {
		if got := nearHere(entries, m); got != want {
			t.Errorf("nearHere(%s) = %q, want %q", m, got, want)
		}
	}
}
