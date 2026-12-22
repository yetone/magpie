package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Pluviophile (Discord): a turn that began on auto-flash and stepped up
// into pro, a group of its own with effort auto, went out at the agent's
// xhigh. Pro had decided nothing for the turn, so it was taken as one
// magpie didn't see begin and waited: its classifier was never asked. A
// group the group above moves the turn into part way through decides
// then, and the turn's later requests keep it.
func TestGroupMovedIntoWithinATurnDecides(t *testing.T) {
	fresh(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.Local)
	ruleClock = func() time.Time { return now }
	t.Cleanup(func() { ruleClock = time.Now })
	top, pro := &clsUp{answer: "2"}, &clsUp{answer: "1"} // easy; pro picks low
	for _, x := range []struct {
		id string
		up *clsUp
	}{{"ct", top}, {"cp", pro}} {
		srv := httptest.NewServer(x.up)
		t.Cleanup(srv.Close)
		if err := provider.Save(provider.Provider{ID: x.id, Name: strings.ToUpper(x.id), Key: "k" + x.id, Models: []string{"cls"}, Chat: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(x.id, srv.URL+"/v1", []catalog.Model{{ID: "cls", Context: 32000}}); err != nil {
			t.Fatal(err)
		}
	}
	ups := map[string]*ruleUp{}
	for _, id := range []string{"fl", "pr"} {
		u := &ruleUp{key: "k" + id}
		srv := httptest.NewServer(u)
		t.Cleanup(srv.Close)
		ups[id] = u
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k" + id, Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(id, srv.URL+"/v1", []catalog.Model{{ID: "m", Context: 200000}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{Name: "Pro", Members: []string{"pr/m"}, Routing: provider.Ordered, Effort: provider.EffortAuto, Classifier: "cp/cls"},
		{Name: "R", Members: []string{"fl/m", "group/pro"}, Routing: provider.Ordered, Classifier: "ct/cls", Rules: []provider.Rule{
			{Use: "group/pro", Intent: provider.IntentHard},
			{Use: "fl/m", Intent: provider.IntentEasy},
		}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	words := "make the tests pass"
	fail := "--- FAIL: TestParse\npanic: runtime error: index out of range [3]\n\ngoroutine 7 [running]:\nmain.parse(/src/a.go:12)"
	post := func(rounds ...[2]string) (string, Route) {
		t.Helper()
		return postOK(t, s, "cc", strings.Replace(toolChat(words, rounds...), `{"model":"group/r",`, `{"model":"group/r","reasoning_effort":"xhigh",`, 1))
	}
	out, r := post()
	if !strings.Contains(out, "from kfl") || r.Rule == nil || r.Rule.Use != "fl/m" || pro.n() != 0 {
		t.Fatalf("turn start: %s %+v (pro asked %d)", out, r.Rule, pro.n())
	}
	rounds := [][2]string{{"go test ./...", fail}, {"cat a.go", "package main"}, {"go test ./...", strings.Replace(fail, "[3]", "[4]", 1)}}
	out, r = post(rounds...)
	if !strings.Contains(out, "from kpr") || r.Rule.Use != "group/pro" || r.Rule.Step == nil {
		t.Fatalf("stepped up: %s %+v", out, r.Rule)
	}
	if len(r.Nested) != 1 || r.Nested[0].Group != "pro" || r.Nested[0].Rule == nil {
		t.Fatalf("nested: %+v", r.Nested)
	}
	if h := r.Nested[0].Rule; h.Waits || h.Pick != "low" || pro.n() != 1 {
		t.Fatalf("pro waited for the next turn: %+v (asked %d)", h, pro.n())
	}
	if last := ups["pr"].last; !strings.Contains(last, `"reasoning_effort":"low"`) {
		t.Fatalf("pro's pick not sent: %s", last)
	}
	// the rest of the turn keeps what pro decided, asking nothing again
	out, r = post(append(rounds, [2]string{"go test ./...", "ok"})...)
	if !strings.Contains(out, "from kpr") || len(r.Nested) != 1 || r.Nested[0].Rule == nil ||
		!r.Nested[0].Rule.Held || r.Nested[0].Rule.Pick != "low" || pro.n() != 1 {
		t.Fatalf("after: %s %+v (asked %d)", out, r.Nested, pro.n())
	}
	if last := ups["pr"].last; !strings.Contains(last, `"reasoning_effort":"low"`) {
		t.Fatalf("pro's pick not kept: %s", last)
	}
}
