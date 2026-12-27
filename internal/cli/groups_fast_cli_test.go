package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A member typed with :fast after it (and its effort) is sent in its
// vendor's fast mode; fast= says which members are, models-= takes one
// out typed either way, and the group reads them back typed as they were.
func TestGroupMembersFast(t *testing.T) {
	groupsHome(t)
	if err := provider.Save(provider.Provider{ID: "oa", Name: "OpenAI", Key: "k", Responses: "https://api.openai.com/v1", Models: []string{"gpt-6.1-sol"}}); err != nil {
		t.Fatal(err)
	}
	g, err := addGroup("Sol", []string{"models=gpt-6.1-sol:high:fast,a/m"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Members, []string{"oa/gpt-6.1-sol:high", "a/m"}) || !slices.Equal(g.Fast, []string{"oa/gpt-6.1-sol:high"}) {
		t.Fatalf("members %v fast %v", g.Members, g.Fast)
	}
	out, err := said(t, func() error { return showGroup(g) })
	if err != nil || !strings.Contains(out, "oa/gpt-6.1-sol:high:fast") || !strings.Contains(out, "· fast") {
		t.Fatalf("shown %v:\n%s", err, out)
	}
	if out, _ = said(t, groups); !strings.Contains(out, "oa/gpt-6.1-sol:high:fast") {
		t.Fatalf("listed:\n%s", out)
	}
	if g, err = setGroup("sol", []string{"fast="}); err != nil || len(g.Fast) != 0 {
		t.Fatalf("fast= %v %v", g.Fast, err)
	}
	if g, err = setGroup("sol", []string{"fast=oa/gpt-6.1-sol:high"}); err != nil || !g.IsFast("oa/gpt-6.1-sol:high") {
		t.Fatalf("fast=… %v %v", g.Fast, err)
	}
	if _, err = setGroup("sol", []string{"fast=a/m"}); err == nil || !strings.Contains(err.Error(), "no fast mode") {
		t.Fatalf("a/m on a relay sent fast: %v", err)
	}
	if g, err = setGroup("sol", []string{"models-=gpt-6.1-sol:high:fast"}); err != nil || !slices.Equal(g.Members, []string{"a/m"}) || len(g.Fast) != 0 {
		t.Fatalf("models-= %v %v %v", g.Members, g.Fast, err)
	}
}

// speed= is the group's own (connor_yang on Discord), shown with the
// group; standard= holds members at the usual speed under it, each
// shown so; standard sends the group as the agent asks again, and a
// speed magpie doesn't know is refused.
func TestGroupSpeedCLI(t *testing.T) {
	groupsHome(t)
	if err := provider.Save(provider.Provider{ID: "oa", Name: "OpenAI", Key: "k", Responses: "https://api.openai.com/v1", Models: []string{"gpt-6.1-sol", "gpt-6.1-mini"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := addGroup("Sol", []string{"models=oa/gpt-6.1-sol,oa/gpt-6.1-mini"}); err != nil {
		t.Fatal(err)
	}
	g, err := setGroup("sol", []string{"speed=fast", "standard=gpt-6.1-mini"})
	if err != nil || g.Speed != provider.SpeedFast || !slices.Equal(g.Standard, []string{"oa/gpt-6.1-mini"}) {
		t.Fatalf("speed %q standard %v: %v", g.Speed, g.Standard, err)
	}
	out, err := said(t, func() error { return showGroup(g) })
	held := func(id string) bool {
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, id+" ") {
				return strings.HasSuffix(strings.TrimSpace(l), "· standard")
			}
		}
		return false
	}
	if err != nil || !strings.Contains(out, "speed     fast") || !held("oa/gpt-6.1-mini") || held("oa/gpt-6.1-sol") {
		t.Fatalf("shown %v:\n%s", err, out)
	}
	if g, err = setGroup("sol", []string{"speed=ultra"}); err != nil || g.Speed != provider.SpeedUltra {
		t.Fatalf("speed=ultra %q %v", g.Speed, err)
	}
	if g, err = setGroup("sol", []string{"speed=standard"}); err != nil || g.Speed != "" {
		t.Fatalf("speed=standard %q %v", g.Speed, err)
	}
	if _, err = setGroup("sol", []string{"speed=warp"}); err == nil || !strings.Contains(err.Error(), "speed") {
		t.Fatalf("speed=warp: %v", err)
	}
}

// rule-only= keeps members for the group's rules (#2101): shown so, and one
// no rule names as sent nothing; empty lets every member take any request.
func TestGroupRuleOnlyCLI(t *testing.T) {
	groupsHome(t)
	if err := provider.Save(provider.Provider{ID: "oa", Name: "OpenAI", Key: "k", Responses: "https://api.openai.com/v1", Models: []string{"gpt-6.1-sol", "gpt-6.1-mini"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := addGroup("Sol", []string{"models=oa/gpt-6.1-sol,oa/gpt-6.1-mini"}); err != nil {
		t.Fatal(err)
	}
	g, err := setGroup("sol", []string{"rule-only=gpt-6.1-mini,oa/gpt-6.1-mini"})
	if err != nil || !slices.Equal(g.RuleOnly, []string{"oa/gpt-6.1-mini"}) {
		t.Fatalf("%v: %v", g.RuleOnly, err)
	}
	line := func(id string) string {
		t.Helper()
		out, err := said(t, func() error { return showGroup(g) })
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, id+" ") {
				return l
			}
		}
		t.Fatalf("no %s in\n%s", id, out)
		return ""
	}
	if l := line("oa/gpt-6.1-mini"); !strings.Contains(l, "only by rule") || !strings.Contains(l, "no rule names it") {
		t.Fatalf("shown %q", l)
	}
	if l := line("oa/gpt-6.1-sol"); strings.Contains(l, "rule") {
		t.Fatalf("shown %q", l)
	}
	g.Rules = []provider.Rule{{Use: "oa/gpt-6.1-mini", Tokens: 1000}}
	if l := line("oa/gpt-6.1-mini"); !strings.Contains(l, "only by rule") || strings.Contains(l, "no rule names it") {
		t.Fatalf("with a rule, shown %q", l)
	}
	if g, err = setGroup("sol", []string{"rule-only="}); err != nil || len(g.RuleOnly) != 0 {
		t.Fatalf("rule-only= %v %v", g.RuleOnly, err)
	}
	if _, err = setGroup("sol", []string{"rule-only=nobody"}); err == nil {
		t.Fatal("a model not in the group was kept")
	}
}
