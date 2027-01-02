package gateway

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func saveKeyModel(t *testing.T, id, key, model string, k *keyed) {
	t.Helper()
	serveOn(t, id, key, []string{model}, k)
}

// koohoko (#12115): outer has hard (opus, neon) and routine (pace: neon,
// sonnet), with a rule naming routine. neon is 80% used and sonnet 10%,
// resetting at the same time. Through outer's rule, routine must still pick
// sonnet (and flip to neon when sonnet is 80% used), just as asking routine
// directly does.
func TestRuleNamingAPaceGroupSharingAMemberPacesAllMembers(t *testing.T) {
	for _, outerRouting := range []string{provider.Ordered, ""} {
		name := "ordered"
		if outerRouting == "" {
			name = "smart"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			now := time.Now()
			of := map[string]provider.Allowance{}
			keyWindows(t, of)
			of["ko"] = week(50, now.Add(24*time.Hour))
			of["kn"] = week(80, now.Add(24*time.Hour))
			of["ks"] = week(10, now.Add(24*time.Hour))

			po, pn, ps := &keyed{}, &keyed{}, &keyed{}
			saveKeyModel(t, "po", "ko", "opus", po)
			saveKeyModel(t, "pn", "kn", "neon", pn)
			saveKeyModel(t, "ps", "ks", "sonnet", ps)

			if err := provider.SaveGroup(provider.Group{Name: "hard", Members: []string{"po/opus", "pn/neon"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{Name: "routine", Members: []string{"pn/neon", "ps/sonnet"}, Routing: provider.Pace}); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{Name: "outer", Members: []string{"group/hard", "group/routine"}, Routing: outerRouting,
				Patience: -1, Rules: []provider.Rule{{Use: "group/routine", Tokens: 1}}}); err != nil {
				t.Fatal(err)
			}

			s := New()
			code, body := postAs(t, s, "direct-1", `{"model":"group/routine","messages":[{"role":"user","content":"hello"}]}`)
			if code != 200 || !strings.Contains(body, "from ks") {
				t.Fatalf("direct routine: %d %s (want sonnet/ks)", code, body)
			}

			for i := range 3 {
				code, body = postAs(t, s, fmt.Sprintf("outer-sonnet-%d", i), `{"model":"group/outer","messages":[{"role":"user","content":"hello"}]}`)
				if code != 200 || !strings.Contains(body, "from ks") {
					t.Fatalf("outer round %d (neon 80%%, sonnet 10%%): %d %s (want sonnet/ks, tries=%+v)", i, code, body, lastRoute(s).Tries)
				}
			}

			// Flip usage: sonnet 80% used, neon 10% used -> pace must now pick neon.
			of["kn"] = week(10, now.Add(24*time.Hour))
			of["ks"] = week(80, now.Add(24*time.Hour))
			code, body = postAs(t, s, "outer-neon", `{"model":"group/outer","messages":[{"role":"user","content":"hello"}]}`)
			if code != 200 || !strings.Contains(body, "from kn") {
				t.Fatalf("outer flipped (neon 10%%, sonnet 80%%): %d %s (want neon/kn, tries=%+v)", code, body, lastRoute(s).Tries)
			}
		})
	}
}

// A rotate group named by an outer group's rule must rotate across all of
// its members, including one shared with an earlier group — both with one
// unshared member (2 total) and two unshared members (3 total, without
// double-advancing).
func TestRuleNamingARotateGroupSharingAMemberRotatesAllMembers(t *testing.T) {
	t.Run("two_members", func(t *testing.T) {
		fresh(t)
		rotateModelsUp(t, "po", "opus")
		rotateModelsUp(t, "pn", "neon")
		rotateModelsUp(t, "ps", "sonnet")
		if err := provider.SaveGroup(provider.Group{Name: "hard", Members: []string{"po/opus", "pn/neon"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{Name: "routine", Members: []string{"pn/neon", "ps/sonnet"}, Routing: provider.Rotate}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{Name: "outer", Members: []string{"group/hard", "group/routine"}, Routing: provider.Ordered,
			Patience: -1, Rules: []provider.Rule{{Use: "group/routine", Tokens: 1}}}); err != nil {
			t.Fatal(err)
		}
		s := New()
		got := ""
		for i := range 4 {
			_, body := postAs(t, s, fmt.Sprintf("rot2-%d", i), `{"model":"group/outer","messages":[{"role":"user","content":"hello"}]}`)
			got += servedModel(body)
		}
		if want := "neon sonnet neon sonnet "; got != want {
			t.Fatalf("2-member rotate with shared neon: %q, want %q", got, want)
		}
	})

	t.Run("three_members_no_double_advance", func(t *testing.T) {
		fresh(t)
		rotateModelsUp(t, "po", "opus")
		rotateModelsUp(t, "pn", "neon")
		rotateModelsUp(t, "ps", "sonnet")
		rotateModelsUp(t, "ph", "haiku")
		if err := provider.SaveGroup(provider.Group{Name: "hard", Members: []string{"po/opus", "pn/neon"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{Name: "routine", Members: []string{"pn/neon", "ps/sonnet", "ph/haiku"}, Routing: provider.Rotate}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{Name: "outer", Members: []string{"group/hard", "group/routine"}, Routing: provider.Ordered,
			Patience: -1, Rules: []provider.Rule{{Use: "group/routine", Tokens: 1}}}); err != nil {
			t.Fatal(err)
		}
		s := New()
		got := ""
		for i := range 6 {
			_, body := postAs(t, s, fmt.Sprintf("rot3-%d", i), `{"model":"group/outer","messages":[{"role":"user","content":"hello"}]}`)
			got += servedModel(body)
		}
		if want := "neon sonnet haiku neon sonnet haiku "; got != want {
			t.Fatalf("3-member rotate with shared neon: %q, want %q", got, want)
		}
	})
}

// A later matching rule (Then) naming a pace group that shares a member
// with an earlier group also honors that pace group's order when the first
// rule's member is resting.
func TestRuleThenGroupSharingAMemberKeepsItsOwnRouting(t *testing.T) {
	fresh(t)
	now := time.Now()
	of := map[string]provider.Allowance{}
	keyWindows(t, of)
	of["ko"] = week(50, now.Add(24*time.Hour))
	of["kn"] = week(80, now.Add(24*time.Hour))
	of["ks"] = week(10, now.Add(24*time.Hour))

	po, pm, pn, ps := &keyed{}, &keyed{fail: map[string]int{"km": 429}}, &keyed{}, &keyed{}
	saveKeyModel(t, "po", "ko", "opus", po)
	saveKeyModel(t, "pm", "km", "mid", pm)
	saveKeyModel(t, "pn", "kn", "neon", pn)
	saveKeyModel(t, "ps", "ks", "sonnet", ps)

	if err := provider.SaveGroup(provider.Group{Name: "hard", Members: []string{"po/opus", "pn/neon"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "routine", Members: []string{"pn/neon", "ps/sonnet"}, Routing: provider.Pace}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "outer", Members: []string{"group/hard", "pm/mid", "group/routine"}, Routing: provider.Ordered,
		Patience: -1, Rules: []provider.Rule{
			{Use: "pm/mid", Tokens: 1},
			{Use: "group/routine", Tokens: 1},
		}}); err != nil {
		t.Fatal(err)
	}

	s := New()
	// First request rests pm/mid (429) and fails over to routine; second request
	// sees pm/mid resting so ruleFirst picks Then (group/routine) directly.
	for i := range 2 {
		code, body := postAs(t, s, fmt.Sprintf("then-%d", i), `{"model":"group/outer","messages":[{"role":"user","content":"hello"}]}`)
		if code != 200 || !strings.Contains(body, "from ks") {
			t.Fatalf("then round %d: %d %s (want sonnet/ks, tries=%+v)", i, code, body, lastRoute(s).Tries)
		}
	}
}

// Nested group rule: top has no rules and contains mid; mid has hard (opus,
// neon) and routine (pace: neon, sonnet) with a rule naming routine.
func TestNestedRuleNamingAPaceGroupSharingAMemberPacesAllMembers(t *testing.T) {
	fresh(t)
	now := time.Now()
	of := map[string]provider.Allowance{}
	keyWindows(t, of)
	of["ko"] = week(50, now.Add(24*time.Hour))
	of["kn"] = week(80, now.Add(24*time.Hour))
	of["ks"] = week(10, now.Add(24*time.Hour))

	po, pn, ps := &keyed{}, &keyed{}, &keyed{}
	saveKeyModel(t, "po", "ko", "opus", po)
	saveKeyModel(t, "pn", "kn", "neon", pn)
	saveKeyModel(t, "ps", "ks", "sonnet", ps)

	if err := provider.SaveGroup(provider.Group{Name: "hard", Members: []string{"po/opus", "pn/neon"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "routine", Members: []string{"pn/neon", "ps/sonnet"}, Routing: provider.Pace}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "mid", Members: []string{"group/hard", "group/routine"}, Routing: provider.Ordered,
		Patience: -1, Rules: []provider.Rule{{Use: "group/routine", Tokens: 1}}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "top", Members: []string{"group/mid"}, Routing: provider.Ordered, Patience: -1}); err != nil {
		t.Fatal(err)
	}

	s := New()
	code, body := postAs(t, s, "nested-1", `{"model":"group/top","messages":[{"role":"user","content":"hello"}]}`)
	if code != 200 || !strings.Contains(body, "from ks") {
		t.Fatalf("nested rule pace: %d %s (want sonnet/ks, tries=%+v)", code, body, lastRoute(s).Tries)
	}
}
