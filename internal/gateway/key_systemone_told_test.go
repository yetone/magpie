package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// TestKeyGroupWithNothingLeaksNothing's sibling on System One: a gateway
// key held to some models asking /v1/systemone (or /v1/decisions, which
// a System One model answers through it) for a routing group or a Jev
// model it wasn't given was told the group's name (switched off, a group
// of chat models), the Jev providers that list the model (ambiguous) and
// one Jev provider's id and model ("name the provider before it, like
// …"). It is told what a model magpie knows nothing of is told.
func TestKeySystemOneRefusalsLeakNothing(t *testing.T) {
	fresh(t)
	plan := &fake{t: t, ctype: "application/json", reply: `{}`}
	spare := &fake{t: t, ctype: "application/json", reply: `{}`}
	twoProviders(t, plan, spare)
	f := &decideFleet{status: map[string]int{}}
	jev := f.serve()
	defer jev.Close()
	for _, p := range []provider.Provider{
		{ID: "hiddenjev", Name: "Hidden Jev", Key: "k-hj", Decide: jev.URL + "/v1"},
		{ID: "twinjev", Name: "Twin Jev", Key: "k-tj", Decide: jev.URL + "/v1"},
		{ID: "offjev", Name: "Off Jev", Key: "k-oj", Decide: jev.URL + "/v1", Off: true},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "deciders", Name: "Secret Deciders", Members: []string{"hiddenjev/jev-latest"}, Routing: provider.Ordered},
		{ID: "shutjev", Name: "Shut Jev Group", Members: []string{"hiddenjev/jev-latest"}, Routing: provider.Ordered, Disabled: true},
		{ID: "chatty", Name: "Chatty Group", Members: []string{"spare/m2"}, Routing: provider.Ordered},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Held to plan")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"plan/*"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	for _, path := range []string{"/v1/systemone", "/v1/decisions"} {
		for _, model := range []string{"group/deciders", "group/shutjev", "group/chatty", "Chatty Group", "group/nothing", "jev-latest", "hiddenjev/nope", "offjev/jev-latest", "nothing-at-all"} {
			body := `{"model":"` + model + `","state":{"message":"hi"},"questions":{"intent":{"type":"choice"}}}`
			if path == "/v1/decisions" {
				body = `{"model":"` + model + `","input":"hi","questions":{"intent":{"type":"choice"}}}`
			}
			r := httptest.NewRequest("POST", path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+secrets[0])
			r.RemoteAddr = "192.168.1.20:5555"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code == http.StatusOK {
				t.Errorf("%s %s served: %s", path, model, w.Body)
			}
			said := strings.ReplaceAll(w.Body.String(), model, "")
			for _, s := range []string{"hiddenjev", "Hidden Jev", "twinjev", "Twin Jev", "offjev", "Off Jev", "Secret Deciders", "Shut Jev Group", "Chatty Group", "deciders", "shutjev", "chatty", "spare"} {
				if strings.Contains(said, s) {
					t.Errorf("%s %s told it %q: %d %s", path, model, s, w.Code, w.Body)
					break
				}
			}
		}
	}
	if got := f.took(); len(got) != 0 {
		t.Errorf("a Jev provider was asked: %v", got)
	}
}
