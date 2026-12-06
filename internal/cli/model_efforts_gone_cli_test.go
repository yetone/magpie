package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #8803's sibling: `magpie model efforts retired/sample --reset`, where
// retired is a provider that has gone and the display name of another,
// takes the gone provider's levels off, not the live provider's.
func TestModelEffortsResetOfAGoneProviderKeepsTheLiveOnes(t *testing.T) {
	groupsHome(t)
	for _, p := range []provider.Provider{
		{ID: "retired", Name: "Old", Chat: "http://127.0.0.1:1/v1", Key: "k1", Models: []string{"sample"}},
		{ID: "current", Name: "retired", Chat: "http://127.0.0.1:2/v1", Key: "k2", Models: []string{"sample"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"retired/sample", "current/sample"} {
		saidArgs(t, "efforts", ref, "low,high")
	}
	if err := provider.Delete("retired"); err != nil {
		t.Fatal(err)
	}
	out := saidArgs(t, "efforts", "retired/sample", "--reset")
	es := settings.Load().ModelEfforts
	if _, ok := es["retired/sample"]; ok {
		t.Errorf("the gone provider's levels are still kept: %v\n%s", es, out)
	}
	if got := es["current/sample"]; !slices.Equal(got, []string{"low", "high"}) {
		t.Fatalf("the live provider's levels were taken: current/sample = %v\n%s", got, out)
	}
	if !strings.Contains(out, "retired/sample") || strings.Contains(out, "current/sample") {
		t.Errorf("the line names the wrong model:\n%s", out)
	}
	// once it's gone the display name is the live provider's again
	saidArgs(t, "efforts", "retired/sample", "--reset")
	if _, ok := settings.Load().ModelEfforts["current/sample"]; ok {
		t.Error("the display-name reset left current/sample's levels")
	}
}
