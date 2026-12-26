package gateway

import (
	"cmp"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// holdPeakClock holds the clock peak hours are read at.
func holdPeakClock(t *testing.T, at time.Time) {
	t.Helper()
	old := peakClock
	peakClock = func() time.Time { return at }
	t.Cleanup(func() { peakClock = old })
}

var utc8 = time.FixedZone("UTC+8", 8*3600)

// kaising00 on X: in a group whose members serve one model, a key on Z.ai's
// GLM Coding Plan, in the plan's peak hours (14:00 to 18:00 UTC+8 on
// weekdays, when a call counts 2x to 3x against the plan), goes behind
// the same model on another plan for as long as the hours last, and is
// back in its place outside them. It passes only those right after it of
// its model on an off-peak plan: never a pay-as-you-go key (money the
// plan's allowance covers), one magpie can't tell, another model, nor one
// used up; a group In turn, by weight or Manual keeps its order.
func TestPlanPeakGoesBehindTheSameModelOnAnotherPlan(t *testing.T) {
	forgetSinks(t)
	s := &Server{}
	glm := func(id string) provider.Member {
		return provider.Member{ID: id + "/glm-5.3", Path: []string{id + "/glm-5.3"}, Model: "glm-5.3",
			Provider: provider.Provider{ID: id, Preset: "zai", Chat: "https://api.z.ai/api/coding/paas/v4", Key: "k-" + id}}
	}
	other := func(id, billing, model string) provider.Member {
		return provider.Member{ID: id + "/" + model, Path: []string{id + "/" + model}, Model: model,
			Provider: provider.Provider{ID: id, Chat: "http://127.0.0.1:1/v1", Key: "k-" + id, Billing: billing}}
	}
	// OpenCode Go, a plan by its preset (no Billing of the user's)
	gop := provider.Member{ID: "go/glm-5.3", Path: []string{"go/glm-5.3"}, Model: "glm-5.3",
		Provider: provider.Provider{ID: "go", Preset: "opencode-go", Chat: "http://127.0.0.1:1/v1", Key: "k-go"}}
	if b := gop.Provider.BillingKind(); b != provider.BillingPlan {
		t.Fatalf("OpenCode Go reads as %q, not a plan", b)
	}
	if m := glm("z"); m.Provider.BillingKind() != provider.BillingPlan {
		b := m.Provider.BillingKind()
		t.Fatalf("the GLM Coding Plan reads as %q, not a plan", b)
	}
	ids := func(cs []candidate) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.p.ID)
		}
		return strings.Join(out, " ")
	}
	thu := func(h, m int) time.Time { return time.Date(2026, 12, 10, h, m, 0, 0, utc8) }
	peak, peakEnd := thu(15, 0), thu(18, 0)
	for _, c := range []struct {
		name    string
		at      time.Time
		routing string
		ms      []provider.Member
		want    string
		peaked  []string // the ones the trace says went behind for peak hours
	}{
		{"in peak hours", peak, provider.Ordered, []provider.Member{glm("z"), gop}, "go z", []string{"z"}},
		{"in peak hours, Smart", peak, "", []provider.Member{glm("z"), gop}, "go z", []string{"z"}},
		{"in peak hours, a plan the user says", peak, provider.Ordered, []provider.Member{glm("z"), other("p", provider.BillingPlan, "glm-5.3")}, "p z", []string{"z"}},
		{"at 13:59", thu(13, 59), provider.Ordered, []provider.Member{glm("z"), gop}, "z go", nil},
		{"at 18:00", peakEnd, provider.Ordered, []provider.Member{glm("z"), gop}, "z go", nil},
		{"on Saturday", time.Date(2026, 12, 12, 15, 0, 0, 0, utc8), provider.Ordered, []provider.Member{glm("z"), gop}, "z go", nil},
		{"the same instant in UTC", peak.UTC(), provider.Ordered, []provider.Member{glm("z"), gop}, "go z", []string{"z"}},
		{"already behind", peak, provider.Ordered, []provider.Member{gop, glm("z")}, "go z", nil},
		{"behind pay as you go: stays", peak, provider.Ordered, []provider.Member{glm("z"), other("d", provider.BillingPAYG, "glm-5.3")}, "z d", nil},
		{"behind one magpie can't tell: stays", peak, provider.Ordered, []provider.Member{glm("z"), other("u", "", "glm-5.3")}, "z u", nil},
		{"behind another model: stays", peak, provider.Ordered, []provider.Member{glm("z"), other("k", provider.BillingPlan, "kimi-k3")}, "z k", nil},
		{"never past pay as you go to a plan after it", peak, provider.Ordered, []provider.Member{glm("z"), other("d", provider.BillingPAYG, "glm-5.3"), gop}, "z d go", nil},
		{"never past another model", peak, provider.Ordered, []provider.Member{glm("z"), other("k", provider.BillingPlan, "kimi-k3"), gop}, "z k go", nil},
		{"behind the last plan of the run, the rest in place", peak, provider.Ordered,
			[]provider.Member{glm("z"), gop, other("p", provider.BillingPlan, "glm-5.3"), other("d", provider.BillingPAYG, "glm-5.3")}, "go p z d", []string{"z"}},
		{"two in peak hours keep their order", peak, provider.Ordered, []provider.Member{glm("z"), glm("y"), gop}, "go z y", []string{"z", "y"}},
		{"both in peak hours: stays", peak, provider.Ordered, []provider.Member{glm("z"), glm("y")}, "z y", nil},
		{"In turn", peak, provider.Rotate, []provider.Member{glm("z"), gop}, "", nil},
		{"by weight", peak, provider.Weighted, []provider.Member{glm("z"), gop}, "", nil},
		{"Manual", peak, provider.Manual, []provider.Member{glm("z"), gop}, "z go", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			holdPeakClock(t, c.at)
			g := provider.Group{ID: "g", Routing: c.routing}
			out, pl := s.planGroup(g, c.ms, provider.Chat)
			if c.want == "" {
				// a routing that goes round: whatever it puts first,
				// nothing says it went behind for peak hours
				for _, w := range pl.order {
					if w.PlanPeak != nil {
						t.Fatalf("%s: %s went behind for peak hours", c.routing, w.Provider)
					}
				}
				return
			}
			if got := ids(out); got != c.want {
				t.Fatalf("order %q, want %q", got, c.want)
			}
			var peaked []string
			for i, w := range pl.order {
				if w.Provider != out[i].p.ID {
					t.Fatalf("trace %d is %s, the plan's %s", i, w.Provider, out[i].p.ID)
				}
				if w.PlanPeak != nil {
					peaked = append(peaked, w.Provider)
					if !w.PlanPeak.Equal(peakEnd) {
						t.Fatalf("%s: peak hours till %v, want %v", w.Provider, w.PlanPeak, peakEnd)
					}
				}
			}
			if !slices.Equal(peaked, c.peaked) {
				t.Fatalf("trace says %v went behind for peak hours, want %v", peaked, c.peaked)
			}
			// the preview (PlanGroup) plans the same
			if dry, _ := planGroupAs(g, c.ms, provider.Chat, true); ids(dry) != c.want {
				t.Fatalf("preview order %q, want %q", ids(dry), c.want)
			}
		})
	}
}

// A plan used up with nothing to go on with is no place to go first: the
// GLM plan in its peak hours keeps its place ahead of it.
func TestPlanPeakStaysAheadOfAPlanUsedUp(t *testing.T) {
	forgetSinks(t)
	old := allowances
	defer func() { allowances = old }()
	allowances = func(string) map[string]provider.Allowance {
		return map[string]provider.Allowance{"a@x.com": {{Name: "5h", Used: 100, Span: 5 * time.Hour, Resets: time.Now().Add(time.Hour)}}}
	}
	holdPeakClock(t, time.Date(2026, 12, 10, 15, 0, 0, 0, utc8))
	s := &Server{}
	ms := []provider.Member{
		{ID: "z/glm-5.3", Path: []string{"z/glm-5.3"}, Model: "glm-5.3",
			Provider: provider.Provider{ID: "z", Preset: "zai", Chat: "https://api.z.ai/api/coding/paas/v4", Key: "k-z"}},
		{ID: "sub/glm-5.3", Path: []string{"sub/glm-5.3"}, Model: "glm-5.3",
			Provider: provider.Provider{ID: "sub", Chat: "http://127.0.0.1:1/v1", Account: &provider.Account{Agent: "workbuddy", User: "a@x.com"}}},
	}
	out, pl := s.planGroup(provider.Group{ID: "g", Routing: provider.Ordered}, ms, provider.Chat)
	if out[0].p.ID != "z" || pl.order[0].PlanPeak != nil {
		t.Fatalf("order %s %s, trace %+v: the GLM plan went behind one used up", out[0].p.ID, out[1].p.ID, pl.order)
	}
}

// A group in the group is one place: a GLM plan of the outer group in its
// peak hours goes behind the whole of a group of the same model on
// another plan, and one inside goes behind only within it, by its own
// routing.
func TestPlanPeakInAGroupInTheGroup(t *testing.T) {
	forgetSinks(t)
	holdPeakClock(t, time.Date(2026, 12, 10, 15, 0, 0, 0, utc8))
	s := &Server{}
	mem := func(id string, p provider.Provider, via ...provider.Group) provider.Member {
		path := []string{}
		for _, g := range via {
			path = append(path, provider.GroupPrefix+g.ID)
		}
		path = append(path, id+"/glm-5.3")
		p.ID = id
		return provider.Member{ID: path[0], Path: path, Via: via, Provider: p, Model: "glm-5.3"}
	}
	zai := provider.Provider{Preset: "zai", Chat: "https://api.z.ai/api/coding/paas/v4", Key: "k"}
	plan := provider.Provider{Chat: "http://127.0.0.1:1/v1", Key: "k", Billing: provider.BillingPlan}
	ids := func(cs []candidate) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.p.ID)
		}
		return strings.Join(out, " ")
	}
	inner := provider.Group{ID: "inner", Routing: provider.Ordered}
	outer := provider.Group{ID: "outer", Routing: provider.Ordered}
	// the outer group's GLM plan, then a group of two plans
	out, _ := s.planGroup(outer, []provider.Member{mem("z", zai), mem("a", plan, inner), mem("b", plan, inner)}, provider.Chat)
	if got := ids(out); got != "a b z" {
		t.Fatalf("outer's GLM plan: order %q, want behind the whole inner group", got)
	}
	// an inner group of a plan and a pay-as-you-go key is one place: the
	// GLM plan doesn't go into the middle of it, nor past it
	payg := provider.Provider{Chat: "http://127.0.0.1:1/v1", Key: "k", Billing: provider.BillingPAYG}
	out, _ = s.planGroup(outer, []provider.Member{mem("z", zai), mem("a", plan, inner), mem("p", payg, inner)}, provider.Chat)
	if got := ids(out); got != "z a p" {
		t.Fatalf("outer's GLM plan before a group with pay as you go: order %q, want it kept ahead", got)
	}
	// a GLM plan in the inner group, a plan after it there, a plan in
	// outer after the inner group: it goes behind the inner one only
	out, pl := s.planGroup(outer, []provider.Member{mem("z", zai, inner), mem("a", plan, inner), mem("c", plan)}, provider.Chat)
	if got := ids(out); got != "a z c" {
		t.Fatalf("inner's GLM plan: order %q, want [a z c]", got)
	}
	if pl.order[1].PlanPeak == nil {
		t.Fatalf("trace %+v: inner's GLM plan not told", pl.order)
	}
	// the inner group In turn keeps its own order, whatever outer's
	inner.Routing = provider.Rotate
	out, pl = s.planGroup(outer, []provider.Member{mem("z", zai, inner), mem("a", plan, inner), mem("c", plan)}, provider.Chat)
	for _, w := range pl.order {
		if w.PlanPeak != nil {
			t.Fatalf("an inner group In turn: %s went behind for peak hours (%s)", w.Provider, ids(out))
		}
	}
}

// A conversation the GLM plan's member has cached stays on it when the
// plan's peak hours begin, in a group In order too, whose order otherwise
// gives a conversation to the first at its next turn whatever was cached
// (backToFirst): moving it would send the whole prompt again, uncached,
// to the other plan. A new conversation in the hours goes to the other
// plan. Once the hours are over, In order gives the conversation that
// began on the other plan back to the GLM plan, as it does after any
// stand-in.
func TestPlanPeakKeepsACachedConversation(t *testing.T) {
	fresh(t)
	sticks.Lock()
	sticks.m = map[string]stick{}
	sticks.Unlock()
	up := &cacheWriter{wrote: 3000}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	for _, p := range []provider.Provider{
		{ID: "glm", Name: "GLM", Key: "glm-key", Models: []string{"glm-5.3"}, Anthropic: srv.URL + "/v1", Billing: provider.BillingPlan},
		{ID: "other", Name: "Other", Key: "other-key", Models: []string{"glm-5.3"}, Anthropic: srv.URL + "/v1", Billing: provider.BillingPlan},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "glm", Name: "glm", Routing: provider.Ordered, Members: []string{"glm/glm-5.3", "other/glm-5.3"}}); err != nil {
		t.Fatal(err)
	}
	forgetRouting()
	// the test server stands in for Z.ai: the glm provider's plan is in
	// peak hours while inPeak is
	inPeak := false
	oldPeak := planPeakOf
	planPeakOf = func(p *provider.Provider, model string, at time.Time) time.Time {
		if inPeak && p.ID == "glm" {
			return at.Add(time.Hour)
		}
		return time.Time{}
	}
	t.Cleanup(func() { planPeakOf = oldPeak })
	s := New()
	t.Cleanup(s.subscription.abortAll)
	h := s.Handler()
	convs := map[string]string{}
	ask := func(session string) (string, *Affinity) {
		t.Helper()
		conv := cmp.Or(convs[session], `{"role":"user","content":"fix the bug"}`)
		body := `{"model":"group/glm","max_tokens":100,"messages":[` + conv + `]}`
		r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		r.Header.Set("x-claude-code-session-id", session)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", session, rec.Code, rec.Body)
		}
		convs[session] = conv + `,{"role":"assistant","content":"done"},{"role":"user","content":"and ` + strconv.Itoa(len(conv)) + `"}`
		who := "nobody"
		switch out := rec.Body.String(); {
		case strings.Contains(out, "from glm-key"):
			who = "glm"
		case strings.Contains(out, "from other-key"):
			who = "other"
		}
		return who, s.trace.routes[len(s.trace.routes)-1].Affinity
	}
	if who, _ := ask("s-1"); who != "glm" {
		t.Fatalf("off peak, turn 1 went to %s", who)
	}
	inPeak = true
	if who, a := ask("s-1"); who != "glm" || a == nil || a.Why == "order" {
		t.Fatalf("peak hours begun: the cached conversation went to %s (affinity %+v), want kept on glm", who, a)
	}
	if who, _ := ask("s-2"); who != "other" {
		t.Fatalf("a new conversation in peak hours went to %s, want other", who)
	}
	if who, _ := ask("s-2"); who != "other" {
		t.Fatalf("its next turn in peak hours went to %s, want other", who)
	}
	inPeak = false
	if who, a := ask("s-2"); who != "glm" || a == nil || a.Why != "order" {
		t.Fatalf("peak hours over: the conversation begun in them went to %s (affinity %+v), want back to glm, In order", who, a)
	}
}
