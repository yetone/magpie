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

	// addGroup with routing=dynamic auto-picks classifier and applies dynamic pairs.
	g, err := addGroup("Autopilot", []string{
		"models=*",
		"routing=dynamic",
		"goal=saver",
		"floor=workhorse",
		"escalate=off",
		"offload=on",
	})
	if err != nil {
		t.Fatalf("addGroup dynamic: %v", err)
	}
	if g.Routing != provider.Dynamic || g.Classifier == "" {
		t.Fatalf("unexpected dynamic group: %+v", g)
	}
	if g.Dynamic == nil || g.Dynamic.Goal != provider.DynamicGoalSaver || g.Dynamic.Floor != provider.DynamicTierWorkhorse || !g.Dynamic.NoEscalate || g.Dynamic.NoOffload {
		t.Fatalf("unexpected dynamic config: %+v", g.Dynamic)
	}

	// setGroup updates dynamic fields and rejects bad values.
	g, err = setGroup(g.ID, []string{"goal=speed", "floor=auto", "escalate=on", "offload=off"})
	if err != nil {
		t.Fatalf("setGroup dynamic: %v", err)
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
