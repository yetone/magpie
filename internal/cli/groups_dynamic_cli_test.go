package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestDynamicRoutingCLI(t *testing.T) {
	groupsHome(t)

	// parseRouting accepts dynamic and its aliases.
	for _, in := range []string{"dynamic", "Dynamic", "autopilot", "adaptive"} {
		got, err := parseRouting(in)
		if err != nil || got != provider.Dynamic {
			t.Fatalf("parseRouting(%q) = (%q, %v), want (%q, nil)", in, got, err, provider.Dynamic)
		}
	}
	if routingName(provider.Dynamic) != "dynamic" {
		t.Fatalf("routingName(Dynamic) = %q, want dynamic", routingName(provider.Dynamic))
	}

	// Provider routing rejects routing=dynamic as group-only.
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	if err := applyPairs(p, []string{"routing=dynamic"}); err == nil || !strings.Contains(err.Error(), "group's") {
		t.Fatalf("provider routing=dynamic should be refused, got %v", err)
	}

	// addGroup with routing=dynamic works with NO models= (defaults to all chat models "*") and accepts exclude=.
	g, err := addGroup("Autopilot", []string{
		"routing=dynamic",
		"goal=saver",
		"floor=workhorse",
		"escalate=off",
		"offload=on",
		"exclude=a/m2",
	})
	if err != nil {
		t.Fatalf("addGroup dynamic: %v", err)
	}
	if g.Routing != provider.Dynamic || g.Classifier == "" {
		t.Fatalf("unexpected dynamic group: %+v", g)
	}
	if len(g.Match) != 1 || g.Match[0] != "*" {
		t.Fatalf("expected default match [*], got %v", g.Match)
	}
	if len(g.Exclude) != 1 || g.Exclude[0] != "a/m2" {
		t.Fatalf("expected exclude [a/m2], got %v", g.Exclude)
	}
	if g.Dynamic == nil || g.Dynamic.Goal != provider.DynamicGoalSaver || g.Dynamic.Floor != provider.DynamicTierWorkhorse || !g.Dynamic.NoEscalate || g.Dynamic.NoOffload {
		t.Fatalf("unexpected dynamic config: %+v", g.Dynamic)
	}

	// setGroup updates dynamic fields, exclude+/exclude-, and rejects bad values.
	g, err = setGroup(g.ID, []string{"goal=speed", "floor=auto", "escalate=on", "offload=off", "exclude+=b/*"})
	if err != nil {
		t.Fatalf("setGroup dynamic: %v", err)
	}
	if len(g.Exclude) != 2 || g.Exclude[1] != "b/*" {
		t.Fatalf("expected exclude+= b/*, got %v", g.Exclude)
	}
	g, err = setGroup(g.ID, []string{"exclude-=a/m2"})
	if err != nil {
		t.Fatalf("setGroup exclude-: %v", err)
	}
	if len(g.Exclude) != 1 || g.Exclude[0] != "b/*" {
		t.Fatalf("expected exclude-= a/m2 -> [b/*], got %v", g.Exclude)
	}
	if g.Dynamic.Goal != provider.DynamicGoalSpeed || g.Dynamic.Floor != "" || g.Dynamic.NoEscalate || !g.Dynamic.NoOffload {
		t.Fatalf("updated dynamic config: %+v", g.Dynamic)
	}
	if _, err := setGroup(g.ID, []string{"goal=bogus"}); err == nil {
		t.Fatal("expected bad goal error")
	}
	if _, err := setGroup(g.ID, []string{"floor=mega"}); err == nil {
		t.Fatal("expected bad floor error")
	}

	// showGroup and groups() render cleanly without panics.
	if err := showGroup(g); err != nil {
		t.Fatalf("showGroup: %v", err)
	}
	if err := groups(); err != nil {
		t.Fatalf("groups: %v", err)
	}
}
