package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// tickedOf is JackyFill's case (on X): a provider whose list has six
// models, four of them ticked, and a provider with no picks whose list
// has the same fifth model.
func tickedOf(t *testing.T) (a, b *keyed) {
	t.Helper()
	fresh(t)
	a, b = &keyed{}, &keyed{}
	for _, s := range []struct {
		id, key string
		picks   []string
		list    []string
		v       *keyed
	}{
		{"a", "ka", []string{"m1", "m2", "m3", "m4"}, []string{"m1", "m2", "m3", "m4", "m5", "m6"}, a},
		{"b", "kb", nil, []string{"n1", "m6"}, b},
	} {
		up := httptest.NewServer(s.v)
		t.Cleanup(up.Close)
		ms := make([]catalog.Model, 0, len(s.list))
		for _, id := range s.list {
			ms = append(ms, catalog.Model{ID: id, Context: 128000})
		}
		if err := catalog.SaveLive(s.id, up.URL+"/v1", ms); err != nil {
			t.Fatal(err)
		}
		if err := provider.Save(provider.Provider{ID: s.id, Name: strings.ToUpper(s.id), Key: s.key, Models: s.picks, Chat: up.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
	}
	return a, b
}

func askAt(t *testing.T, path, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	New().Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// A model its provider lists and the user left unticked is not sent
// there, asked for by name on any route that holds a conversation: the
// remote magpie shown the four ticked models had a fifth served all the
// same (JackyFill on X).
func TestUntickedModelNotServed(t *testing.T) {
	for _, c := range []struct{ name, path, body string }{
		{"chat", "/v1/chat/completions", `{"model":"a/m5","messages":[{"role":"user","content":"hi"}]}`},
		{"chat [1m]", "/v1/chat/completions", `{"model":"a/m5[1m]","messages":[{"role":"user","content":"hi"}]}`},
		{"bare id", "/v1/chat/completions", `{"model":"m5","messages":[{"role":"user","content":"hi"}]}`},
		{"messages", "/v1/messages", `{"model":"a/m5","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`},
		{"responses", "/v1/responses", `{"model":"a/m5","input":"hi"}`},
		{"count_tokens", "/v1/messages/count_tokens", `{"model":"a/m5","messages":[{"role":"user","content":"hi"}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, b := tickedOf(t)
			code, body := askAt(t, c.path, c.body)
			if code != 403 || !strings.Contains(body, "ticked") || len(a.tried) != 0 || len(b.tried) != 0 {
				t.Fatalf("%s: %d %s, a tried %v, b tried %v", c.name, code, body, a.tried, b.tried)
			}
		})
	}
}

// What the check leaves alone: a ticked model; a provider with no picks
// (its list is the vendor's), the same model there too; and a model the
// provider's list doesn't have, which the user had no box for (#2642).
func TestUntickedLeavesTheRest(t *testing.T) {
	for _, c := range []struct{ name, model, from string }{
		{"ticked", "a/m1", "a"},
		{"no picks", "b/m6", "b"},
		{"not listed", "a/m9", "a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, b := tickedOf(t)
			code, body := postAs(t, New(), "", `{"model":"`+c.model+`","messages":[{"role":"user","content":"hi"}]}`)
			got := a
			if c.from == "b" {
				got = b
			}
			if code != 200 || len(got.tried) != 1 {
				t.Fatalf("%s: %d %s, a tried %v, b tried %v", c.model, code, body, a.tried, b.tried)
			}
		})
	}
}

// Ticked again, it is served again.
func TestUntickedServedOnceTicked(t *testing.T) {
	a, _ := tickedOf(t)
	if err := provider.SetModels("a", []string{"m1", "m2", "m3", "m4", "m5"}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"a/m5","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || len(a.tried) != 1 {
		t.Fatalf("a/m5 ticked: %d %s, a tried %v", code, body, a.tried)
	}
}

// provider.Unticked itself: the provider and the model as its list
// spells it, and nothing for a group.
func TestUntickedResolves(t *testing.T) {
	tickedOf(t)
	if p, m, ok := provider.Unticked("a/m5"); !ok || p.ID != "a" || m != "m5" {
		t.Fatalf("a/m5: %v %q %v", p.ID, m, ok)
	}
	for _, id := range []string{"a/m1", "b/m6", "a/m9", "", "group/none"} {
		if p, m, ok := provider.Unticked(id); ok {
			t.Errorf("%q unticked: %v %q", id, p.ID, m)
		}
	}
}

// A model the user set for the request is theirs, ticked or not: Claude
// Code's full id moved onto its tier's model (claudeTierStandIn) goes
// there, and is counted there, while the same model asked by name is not.
func TestUntickedTierStandInServed(t *testing.T) {
	a, _ := tickedOf(t)
	StandIn = func(agent, model string) string {
		if agent == "claude" {
			return "a/m5"
		}
		return ""
	}
	t.Cleanup(func() { StandIn = nil })
	ask := func(path, model string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"`+model+`","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+TokenFor("claude"))
		New().Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := ask("/v1/messages", "claude-opus-4-8"); code != 200 || len(a.tried) != 1 {
		t.Fatalf("Claude Code's tier on a/m5: %d %s, a tried %v", code, body, a.tried)
	}
	if code, body := ask("/v1/messages/count_tokens", "claude-opus-4-8"); code == 403 {
		t.Fatalf("Claude Code's tier on a/m5 counted: %d %s", code, body)
	}
	if code, body := ask("/v1/messages", "a/m5"); code != 403 || len(a.tried) != 1 {
		t.Fatalf("a/m5 by name from Claude Code: %d %s, a tried %v", code, body, a.tried)
	}
}
