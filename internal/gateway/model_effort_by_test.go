package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// plainChat is chat's conversation asked of one model, not a group.
func plainChat(model, first string, turns []string, toolsAfter int, extra string) string {
	return strings.Replace(chat(first, turns, toolsAfter, extra), `"group/r"`, quote(model), 1)
}

// A model whose reasoning the user had a decision model pick
// (GoldenLoaf12h on X) is decided as a group of it alone whose effort is
// picked per turn: the decision model is asked as the turn begins, the
// model is sent the level it picked, and the model stays the one asked
// for. Its tool rounds keep the pick without asking again, a request
// without reasoning isn't asked about, and neither a model without a
// decision model nor a group that has the model is changed.
func TestModelEffortPickedPerTurn(t *testing.T) {
	s, a, b, j := jevved(t, "")
	if err := provider.SetModelEffortBy("a/small", "ts/jev-latest"); err != nil {
		t.Fatal(err)
	}
	j.score = 2.4 // high
	_, r := postOK(t, s, "s1", plainChat("a/small", "redesign the scheduler", nil, 0, `,"reasoning_effort":"low"`))
	if r.Rule == nil || r.Rule.Pick != "high" || r.Rule.Classified == nil || r.Rule.Classified.Effort != "high" || r.Group != nil {
		t.Fatalf("rule %+v, group %+v", r.Rule, r.Group)
	}
	if !strings.Contains(a.last, `"reasoning_effort":"high"`) || !strings.Contains(a.last, `"model":"small"`) {
		t.Fatalf("sent %s", a.last)
	}
	if r.Effort != "low" || len(r.Tries) != 1 || r.Tries[0].Effort != "high" || !r.Tries[0].Picked {
		t.Fatalf("traced at %q: %+v", r.Effort, r.Tries)
	}
	if qs := j.turns()[0]["questions"].(map[string]any); qs["intent"] != nil || qs["effort"] == nil {
		t.Fatalf("questions %v", qs)
	}
	// the turn's tool rounds keep it, without asking again
	_, r = postOK(t, s, "s1", plainChat("a/small", "redesign the scheduler", nil, 2, `,"reasoning_effort":"low"`))
	if r.Rule == nil || r.Rule.Pick != "high" || j.n() != 1 || !strings.Contains(a.last, `"reasoning_effort":"high"`) {
		t.Fatalf("tool round: %+v %d %s", r.Rule, j.n(), a.last)
	}
	// the next turn is asked about again
	j.score = 0.31 // low
	_, r = postOK(t, s, "s2", plainChat("a/small", "rename the helper", nil, 0, `,"reasoning_effort":"medium"`))
	if r.Rule == nil || r.Rule.Pick != "low" || j.n() != 2 || !strings.Contains(a.last, `"reasoning_effort":"low"`) {
		t.Fatalf("next turn: %+v %d %s", r.Rule, j.n(), a.last)
	}
	// a request without reasoning (a title) isn't asked about, nor given any
	_, r = postOK(t, s, "s3", plainChat("a/small", "title this", nil, 0, ""))
	if j.n() != 2 || strings.Contains(a.last, "reasoning_effort") || len(r.Tries) != 1 || r.Tries[0].Picked {
		t.Fatalf("no reasoning: %+v %d %s", r.Rule, j.n(), a.last)
	}
	// a model the user gave no decision model goes as the agent asked
	_, r = postOK(t, s, "s4", plainChat("b/big", "redesign the scheduler", nil, 0, `,"reasoning_effort":"low"`))
	if r.Rule != nil || j.n() != 2 || !strings.Contains(b.last, `"reasoning_effort":"low"`) {
		t.Fatalf("b/big: %+v %d %s", r.Rule, j.n(), b.last)
	}
	// a group that has the model goes by the group's own effort, the agent's
	_, r = postOK(t, s, "s5", chat("redesign the scheduler", nil, 0, `,"reasoning_effort":"low"`))
	if j.n() != 2 || !strings.Contains(a.last, `"reasoning_effort":"low"`) || r.Tries[0].Picked {
		t.Fatalf("group/r: %+v %d %s", r.Rule, j.n(), a.last)
	}
	// left to the agent again: not asked
	if err := provider.SetModelEffortBy("a/small", ""); err != nil {
		t.Fatal(err)
	}
	_, r = postOK(t, s, "s6", plainChat("a/small", "redesign the scheduler", nil, 0, `,"reasoning_effort":"low"`))
	if r.Rule != nil || j.n() != 2 || !strings.Contains(a.last, `"reasoning_effort":"low"`) {
		t.Fatalf("unset: %+v %d %s", r.Rule, j.n(), a.last)
	}
}

// A decision model that doesn't answer never holds the request back: the
// agent's effort goes, as a group's turn goes when its classifier fails.
func TestModelEffortDeciderDown(t *testing.T) {
	s, a, _, j := jevved(t, "")
	gone := httptest.NewServer(j)
	if err := provider.Save(provider.Provider{ID: "tz", Name: "Gone", Key: "ktz", Decide: gone.URL + "/nowhere"}); err != nil {
		t.Fatal(err)
	}
	gone.Close()
	if err := provider.SetModelEffortBy("a/small", "tz/jev-latest"); err != nil {
		t.Fatal(err)
	}
	_, r := postOK(t, s, "s1", plainChat("a/small", "redesign the scheduler", nil, 0, `,"reasoning_effort":"low"`))
	if !strings.Contains(a.last, `"reasoning_effort":"low"`) || r.Tries[0].Picked || (r.Rule != nil && r.Rule.Pick != "") {
		t.Fatalf("down: %+v %s", r.Rule, a.last)
	}
}

// What the user can name to pick a model's reasoning is what a group's
// classifier can be: a model magpie knows, or a group; and only for a
// model magpie has.
func TestSetModelEffortByChecks(t *testing.T) {
	jevved(t, "")
	for _, c := range []struct {
		ref, by string
		ok      bool
	}{
		{"a/small", "ts/jev-latest", true},
		{"a/small", "magpie/ts/jev-latest", true},
		{"a/small", "group/r", true},
		{"a/small", "nope/model", false},
		{"a/small", "group/none", false},
		{"zz/none", "ts/jev-latest", false},
		{"a/small", "", true},
	} {
		err := provider.SetModelEffortBy(c.ref, c.by)
		if (err == nil) != c.ok {
			t.Errorf("%s by %q: %v", c.ref, c.by, err)
		}
	}
	if by := provider.ModelEffortBy("a", "small"); by != "" {
		t.Fatalf("left %q", by)
	}
	if err := provider.SetModelEffortBy("a/small", "magpie/ts/jev-latest"); err != nil {
		t.Fatal(err)
	}
	if by := provider.ModelEffortBy("a", "small"); by != "ts/jev-latest" {
		t.Fatalf("saved %q", by)
	}
}

// Codex on Responses (GoldenLoaf12h's case): the picked level is the
// reasoning.effort sent, and a turn the decision model takes to be easier
// keeps the higher level while the vendor's cache of the thread is warm,
// as a group's does.
func TestModelEffortPickedOnResponses(t *testing.T) {
	f := &fake{t: t, ctype: "none", reply: effortReply}
	effortCodexAccount(t, f)
	j := &jevUp{choice: noIntent, sure: 0.9}
	srv := httptest.NewServer(j)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "ts", Name: "TypeSafe", Key: "kts", Decide: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("codex/gpt-6-luna", []string{"low", "medium", "high", "xhigh"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEffortBy("codex/gpt-6-luna", "ts/jev-latest"); err != nil {
		t.Fatal(err)
	}
	s := New()
	var said []string
	for i, c := range []struct {
		score      float64
		words      string
		wantEffort string
		wantPick   string
		wantWanted string
	}{
		{3, "find the deadlock", "xhigh", "xhigh", ""},
		{2, "rename the helper", "xhigh", "xhigh", "high"},
	} {
		j.score = c.score
		said = append(said, c.words)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(effortTurn("pi", "medium", said...))))
		if rec.Code != 200 {
			t.Fatalf("turn %d: %d %s", i, rec.Code, rec.Body)
		}
		effort, _, _ := sentShape(t, f.got)
		r := lastRoute(s)
		if effort != c.wantEffort || r.Rule == nil || r.Rule.Pick != c.wantPick || r.Rule.Wanted != c.wantWanted || r.Model != "codex/gpt-6-luna" {
			t.Fatalf("turn %d: sent %q, model %q, rule %+v", i, effort, r.Model, r.Rule)
		}
	}
	if n := len(j.turns()); n != 2 {
		t.Fatalf("asked %d times", n)
	}
}
