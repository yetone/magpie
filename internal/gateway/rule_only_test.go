package gateway

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const errand = `,"reasoning_effort":"low"`

// keptRuled sets up the group of rules_test.go, a/small kept for the rules
// given, b/big for the rest (Group.RuleOnly).
func keptRuled(t *testing.T, change func(*provider.Group), rules ...provider.Rule) (*Server, *ruleUp, *ruleUp) {
	t.Helper()
	s, a, b := ruled(t, rules...)
	g := savedR(t)
	g.RuleOnly = []string{"a/small"}
	if change != nil {
		change(&g)
	}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	return s, a, b
}

// savedR is the group r as it is saved.
func savedR(t *testing.T) provider.Group {
	t.Helper()
	gs := provider.Groups()
	i := slices.IndexFunc(gs, func(g provider.Group) bool { return g.ID == "r" })
	if i < 0 {
		t.Fatalf("no group r in %+v", gs)
	}
	return gs[i]
}

func errands() provider.Rule { return provider.Rule{Use: "a/small", Effort: "low"} }

// The report (Yink88564391 on X, #2101): a cheap model a rule sends the
// errands to took everything once GPT's accounts were out, in the middle of
// a project. Kept for the rules, a conversation it answered an errand of
// leaves it as the next request is none, and with the others out that one
// ends with an error, not on it. Whatever keeps the conversation's place.
func TestRuleOnlyModelTakesNothingElse(t *testing.T) {
	for _, affinity := range []string{"", provider.AffinityTurn, provider.AffinityStrict, provider.AffinityOff} {
		t.Run("affinity "+affinity, func(t *testing.T) {
			s, a, b := keptRuled(t, func(g *provider.Group) { g.Affinity = affinity }, errands())
			// an errand, and the rounds of its turn
			for n := range 2 {
				if out, r := postOK(t, s, "s", chat("rename it", nil, n, errand)); !strings.Contains(out, "from ka") || len(r.Group.RuleOnly) != 0 {
					t.Fatalf("errand, round %d: %s %+v", n, out, r.Group)
				}
			}
			// the next request is none
			out, r := postOK(t, s, "s", chat("rename it", []string{"now fix the parser"}, 0, ""))
			if !strings.Contains(out, "from kb") {
				t.Fatalf("after the errand: %s", out)
			}
			if ro := r.Group.RuleOnly; len(ro) != 1 || ro[0].Member != "a/small" || strings.Join(r.Group.Members, ",") != "b/big" {
				t.Fatalf("trace: %+v", r.Group)
			}
			// the others out: an error that says why, a/small not asked
			b.fail = 500
			asked := a.n()
			code, body := postAs(t, s, "s", chat("rename it", []string{"now fix the parser", "go on"}, 0, ""))
			if code == 200 || a.n() != asked {
				t.Fatalf("b/big failing: %d %s, a/small asked %d more", code, body, a.n()-asked)
			}
			// an errand still goes to it; a strict conversation stays where
			// it is instead, rules or not
			if affinity == provider.AffinityStrict {
				return
			}
			if out, _ := postOK(t, s, "s", chat("rename it", []string{"now fix the parser", "go on", "rename that"}, 0, errand)); !strings.Contains(out, "from ka") {
				t.Fatalf("errand with b/big out: %s", out)
			}
		})
	}
}

// Nobody else to take it: a 400, which agents don't ask again by
// themselves, naming the model and why, in the trace too.
func TestRuleOnlyLeavesNobody(t *testing.T) {
	s, a, b := keptRuled(t, func(g *provider.Group) { g.Off = []string{"b/big"} }, errands())
	code, body := postAs(t, s, "s", chat("fix the parser", nil, 0, ""))
	if code != 400 || !strings.Contains(body, "no model of group/r can take this request. No rule sent it to a/small, which takes only what a rule sends it: add a rule that matches") {
		t.Fatalf("%d %s", code, body)
	}
	if r := lastRoute(s); r.Group == nil || len(r.Group.RuleOnly) != 1 || r.Group.RuleOnly[0].Use != "a/small" {
		t.Fatalf("trace: %+v", r.Group)
	}
	if out, _ := postOK(t, s, "s2", chat("rename it", nil, 0, errand)); !strings.Contains(out, "from ka") {
		t.Fatalf("errand: %s", out)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/embeddings", strings.NewReader(`{"model":"group/r","input":"x"}`)))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "takes only what a rule") {
		t.Fatalf("embeddings: %d %s", rec.Code, rec.Body.String())
	}
	if a.n() != 1 || b.n() != 0 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
	// every model on, and every one kept: none is asked, and all are named
	s, a, b = keptRuled(t, func(g *provider.Group) { g.RuleOnly = []string{"a/small", "b/big"} }, errands())
	code, body = postAs(t, s, "s", chat("fix the parser", nil, 0, ""))
	if code != 400 || !strings.Contains(body, "no model of group/r can take this request. No rule sent it to a/small, b/big, which take only what a rule sends them: add a rule that matches, or let a model take any request") || a.n()+b.n() != 0 {
		t.Fatalf("all kept: %d %s, a %d b %d", code, body, a.n(), b.n())
	}
}

// Everyone else busy or resting, the kept model takes none of it: not in
// the rounds a group asks its models again in (Group.Patience), not as the
// next in line of a rule that names another, not in a group in the group,
// and not as the model the conversation was on.
func TestRuleOnlyIsNotAskedAgainInTheRounds(t *testing.T) {
	pause := retryPause
	retryPause = 20 * time.Millisecond
	t.Cleanup(func() { retryPause = pause })
	lengthy := provider.Rule{Use: "b/big", Tokens: 1}
	for _, x := range []struct {
		name, affinity string
		nested, behind bool // in a group in it; that group after b/big
		rules          []provider.Rule
	}{
		{name: "no rule matches", rules: []provider.Rule{errands()}},
		{name: "strict", affinity: provider.AffinityStrict, rules: []provider.Rule{errands()}},
		{name: "kept for a turn", affinity: provider.AffinityTurn, rules: []provider.Rule{errands()}},
		{name: "a rule names the other", rules: []provider.Rule{errands(), lengthy}},
		{name: "in a group in it", nested: true, rules: []provider.Rule{errands()}},
		{name: "in a group in it, a rule names the other", nested: true, rules: []provider.Rule{errands(), lengthy}},
		{name: "in a group after the other", nested: true, behind: true, rules: []provider.Rule{errands()}},
	} {
		for _, status := range []int{503, 429} {
			t.Run(fmt.Sprintf("%s, %d", x.name, status), func(t *testing.T) {
				s, a, b := keptRuled(t, func(g *provider.Group) {
					g.Affinity, g.Patience = x.affinity, 1
					if x.nested {
						g.ID, g.Name = "in", "In"
					}
					if x.behind {
						g.Members = []string{"a/small"}
					}
				}, x.rules...)
				if x.nested {
					in := []string{"group/in"}
					if x.behind {
						in = []string{"b/big", "group/in"}
					}
					if err := provider.SaveGroup(provider.Group{ID: "r", Name: "R", Members: in, Routing: provider.Ordered, Affinity: x.affinity, Patience: 1}); err != nil {
						t.Fatal(err)
					}
				}
				// the conversation is on the kept model, sent there by its rule
				if out, _ := postOK(t, s, "s", chat("rename it", nil, 0, errand)); !x.behind && !strings.Contains(out, "from ka") {
					t.Fatalf("errand: %s", out)
				}
				b.fail = status
				asked := a.n()
				code, body := postAs(t, s, "s", chat("rename it", []string{"now fix the parser"}, 0, ""))
				if code == 200 || b.n() < 2 {
					t.Fatalf("busy: %d %s, b/big asked %d times", code, body, b.n())
				}
				// and again, with b/big resting from it, in this conversation
				// and in a new one
				for _, session := range []string{"s", "s2"} {
					if code, body := postAs(t, s, session, chat("rename it", []string{"now fix the parser", "go on"}, 0, "")); code == 200 {
						t.Fatalf("resting, %s: %d %s", session, code, body)
					}
				}
				if a.n() != asked {
					t.Fatalf("a/small asked %d times, last with %s", a.n()-asked, a.last)
				}
			})
		}
	}
}

// The other way round stays: the kept model failing its own rule's request,
// the group's others take it, and those the rule names after it (More) or a
// later rule that matches too (Then) are named as well.
func TestRuleOnlyModelFailsOverToTheRest(t *testing.T) {
	s, a, _ := keptRuled(t, nil, errands())
	a.fail = 500
	out, r := postOK(t, s, "s", chat("rename it", nil, 0, errand))
	if !strings.Contains(out, "from kb") || len(r.Tries) != 2 {
		t.Fatalf("%s %d tries", out, len(r.Tries))
	}
	for name, rules := range map[string][]provider.Rule{
		"more": {{Use: "b/big", More: []string{"a/small"}, Effort: "low"}},
		"then": {{Use: "b/big", Effort: "low"}, errands()},
	} {
		s, _, b := keptRuled(t, nil, rules...)
		b.fail = 500
		if out, _ := postOK(t, s, "s", chat("rename it", nil, 0, errand)); !strings.Contains(out, "from ka") {
			t.Fatalf("%s: %s", name, out)
		}
	}
}

// By hand, the group sends to the model picked and its rules wait: the mark
// does nothing. A group with none kept is as it was.
func TestRuleOnlyWaitsByHand(t *testing.T) {
	s, _, _ := keptRuled(t, func(g *provider.Group) { g.Routing, g.Pick = provider.Manual, "a/small" }, errands())
	if out, r := postOK(t, s, "s", chat("fix the parser", nil, 0, "")); !strings.Contains(out, "from ka") || len(r.Group.RuleOnly) != 0 {
		t.Fatalf("by hand: %s %+v", out, r.Group)
	}
	s, _, b := ruled(t, errands())
	b.fail = 500
	if out, _ := postOK(t, s, "s", chat("fix the parser", nil, 0, "")); !strings.Contains(out, "from ka") {
		t.Fatalf("not kept: %s", out)
	}
}

// A group in the group keeps its model for its own rules: they are looked
// at once a request goes there, and a conversation on it leaves it as the
// next request isn't theirs, in this magpie and after a restart. A rule of
// the outer group naming the inner one opens nothing; the model being the
// outer group's own as well, its rule sends it there.
func TestRuleOnlyInAGroupInTheGroup(t *testing.T) {
	nest := func(t *testing.T, outer ...provider.Rule) (*Server, *ruleUp, *ruleUp) {
		s, a, b := keptRuled(t, func(g *provider.Group) { g.ID, g.Name = "in", "In" }, errands())
		if err := provider.SaveGroup(provider.Group{ID: "r", Name: "R", Members: []string{"group/in"}, Routing: provider.Ordered, Rules: outer}); err != nil {
			t.Fatal(err)
		}
		return s, a, b
	}
	for _, restart := range []bool{false, true} {
		s, a, b := nest(t)
		if out, _ := postOK(t, s, "s", chat("rename it", nil, 0, errand)); !strings.Contains(out, "from ka") {
			t.Fatalf("errand: %s", out)
		}
		if restart {
			s = New()
		}
		out, r := postOK(t, s, "s", chat("rename it", []string{"now fix the parser"}, 0, ""))
		if ro := r.Group.RuleOnly; !strings.Contains(out, "from kb") || len(ro) != 1 || ro[0].Group != "in" {
			t.Fatalf("restart %v, after the errand: %s %+v", restart, out, r.Group)
		}
		b.fail = 500
		asked := a.n()
		if code, body := postAs(t, s, "s", chat("rename it", []string{"now fix the parser", "go on"}, 0, "")); code == 200 || a.n() != asked {
			t.Fatalf("restart %v, b/big failing: %d %s", restart, code, body)
		}
	}
	// a rule's effort is "at least": the outer rule goes by length, which the
	// inner one's low doesn't match
	s, a, b := nest(t, provider.Rule{Use: "group/in", Tokens: 1})
	out, r := postOK(t, s, "s", chat("fix it", nil, 0, ""))
	if !strings.Contains(out, "from kb") || r.Rule == nil || r.Rule.N != 1 {
		t.Fatalf("a rule for the inner group: %s %+v", out, r.Group)
	}
	b.fail = 500
	if code, body := postAs(t, s, "s2", chat("fix it", nil, 0, "")); code == 200 || a.n() != 0 {
		t.Fatalf("a rule for the inner group opened its kept model: %d %s", code, body)
	}
	s, _, _ = nest(t)
	if err := provider.SaveGroup(provider.Group{ID: "r", Name: "R", Members: []string{"group/in", "a/small"}, Routing: provider.Ordered, Rules: []provider.Rule{{Use: "a/small", Tokens: 1}}}); err != nil {
		t.Fatal(err)
	}
	if out, r := postOK(t, s, "s", chat("fix it", nil, 0, "")); !strings.Contains(out, "from ka") {
		t.Fatalf("a rule for the model itself: %s %+v", out, r.Group)
	}
}

// One model at two levels, one of them kept: only that one is left out.
func TestRuleOnlyIsTheMembersNotTheProviders(t *testing.T) {
	s, a, b := ruled(t)
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"a/small:low", "a/small:high", "b/big"}, RuleOnly: []string{"a/small:low"}, Routing: provider.Ordered,
		Rules: []provider.Rule{{Use: "a/small:low", Agents: []string{"ruletester"}}}}); err != nil {
		t.Fatal(err)
	}
	if out, r := postOK(t, s, "s", chat("fix the parser", nil, 0, "")); !strings.Contains(out, "from ka") || !strings.Contains(a.last, `"high"`) || len(r.Group.RuleOnly) != 1 {
		t.Fatalf("%s %s %+v", out, a.last, r.Group)
	}
	if b.n() != 0 {
		t.Fatal("b/big asked")
	}
}

// The preview says it takes only what a rule sends it, and whose turn it
// isn't.
func TestPlanGroupSaysRuleOnly(t *testing.T) {
	keptRuled(t, nil, errands())
	// with no rule left to name it too
	for _, rules := range [][]provider.Rule{{errands()}, nil} {
		g := savedR(t)
		g.Rules = rules
		p := PlanGroup(g)
		if len(p.Rows) != 1 || p.Rows[0].Provider != "b" || len(p.Out) != 1 || p.Out[0].Provider != "a" || !p.Out[0].RuleOnly || p.Out[0].Paused {
			t.Fatalf("%d rules: rows %+v out %+v", len(rules), p.Rows, p.Out)
		}
	}
}

// Two keys of one model, each a member of its own: the one kept for the
// rules is left out alone, in the group and in one in it, where the keys are
// planned before that group's rules are looked at. A conversation on it is
// moved to the other as its next request is none of the rule's, in a strict
// group too that refuses one whose account is gone (Group.NoReroute): it
// isn't gone.
func TestRuleOnlyIsOneAccounts(t *testing.T) {
	kept, other := "relay/m#"+provider.KeyID("k-kept"), "relay/m#"+provider.KeyID("k-other")
	for _, nested := range []bool{false, true} {
		for _, affinity := range []string{"", provider.AffinityStrict} {
			t.Run(fmt.Sprintf("nested %v, affinity %q", nested, affinity), func(t *testing.T) {
				fresh(t)
				v := newGoneVendor(t)
				if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k-kept", Keys: []provider.KeyAccount{{Key: "k-other"}}, Models: []string{"m"}, Chat: v.srv.URL}); err != nil {
					t.Fatal(err)
				}
				gs := []provider.Group{{ID: "r", Name: "R", Members: []string{kept, other}, RuleOnly: []string{kept}, Rules: []provider.Rule{{Use: kept, Effort: "low"}}}}
				if nested {
					gs[0].ID, gs[0].Name = "in", "In"
					gs = append(gs, provider.Group{ID: "r", Name: "R", Members: []string{"group/in"}})
				}
				for _, g := range gs {
					g.Routing, g.Affinity, g.NoReroute = provider.Ordered, affinity, affinity != ""
					if err := provider.SaveGroup(g); err != nil {
						t.Fatal(err)
					}
				}
				s := New()
				if out, _ := postOK(t, s, "s", chat("rename it", nil, 0, errand)); !strings.Contains(out, "from k-kept") {
					t.Fatalf("errand: %s", out)
				}
				if out, r := postOK(t, s, "s", chat("rename it", []string{"now fix the parser"}, 0, "")); !strings.Contains(out, "from k-other") || len(r.Group.RuleOnly) != 1 {
					t.Fatalf("after it: %s %+v", out, r.Group)
				}
			})
		}
	}
}

// Where no rule is looked at, a kept model takes nothing: a group a provider
// falls back to, and drawing, whose requests a group's rules don't decide. A
// group of decision models has no rules at all, so none can be kept.
func TestRuleOnlyWhereNoRuleIsLookedAt(t *testing.T) {
	t.Run("fallback", func(t *testing.T) {
		_, a, b := fallbackToGroup(t, provider.Group{Members: []string{"a/x", "b/x"}, Routing: provider.Ordered,
			Rules: []provider.Rule{{Use: "a/x", Effort: "low"}}, RuleOnly: []string{"a/x"}})
		code, body := postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 0 || len(b.tried) != 1 {
			t.Fatalf("%d %s, a %v, b %v", code, body, a.tried, b.tried)
		}
	})
	t.Run("drawing", func(t *testing.T) {
		s, e := easeled(t)
		g := provider.Group{ID: "draws", Name: "Draws", Members: []string{"art/gpt-image-1"},
			Rules: []provider.Rule{{Use: "art/gpt-image-1", Effort: "low"}}, RuleOnly: []string{"art/gpt-image-1"}}
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
		code, _, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"group/draws","prompt":"a magpie"}`)
		if code != 400 || !strings.Contains(raw, "gpt-image-1") || len(e.got("/v1/images/generations")) != 0 {
			t.Fatalf("%d %s", code, raw)
		}
	})
	t.Run("decision", func(t *testing.T) {
		fresh(t)
		f := &decideFleet{status: map[string]int{}}
		up := f.serve()
		defer up.Close()
		if err := provider.Save(provider.Provider{ID: "ja", Name: "JA", Key: "ka", Decide: up.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		// it has no rules, so none of its models can be kept for them
		err := provider.SaveGroup(provider.Group{ID: "jevs", Name: "Jevs", Members: []string{"ja/jev-latest"}, RuleOnly: []string{"ja/jev-latest"}})
		if err == nil || !strings.Contains(err.Error(), "no conversation for rules") {
			t.Fatalf("saved: %v", err)
		}
	})
}
