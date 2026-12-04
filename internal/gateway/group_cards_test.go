package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// huige545 on X: another magpie with this one as its Remote, ticked for a
// routing group here, showed none of the quotas of the providers the
// group routes to, as nothing told it which they are. Another magpie's
// list now tells each group's members' providers as this magpie's quota
// cards go by (magpie_cards): a provider's id, a Remote magpie's member
// under its id and the provider path there, and a Remote magpie's own
// group by what its list told. A Remote's group whose list told nothing
// adds none, and a group made only of such is not told at all, so the
// magpie asking doesn't take "none" for known. An agent's list has no
// magpie_cards.
func TestMagpieListTellsGroupCards(t *testing.T) {
	fresh(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"relaya/deepseek-chat","object":"model","owned_by":"relaya","magpie_by":"Relay A","native_endpoints":["/v1/chat/completions"]},`+
			`{"id":"group/fast","object":"model","owned_by":"office","magpie_by":"routing group","magpie_cards":["kiro","home/claude"]},`+
			`{"id":"group/old","object":"model","owned_by":"office","magpie_by":"routing group"}]}`)
	}))
	t.Cleanup(remote.Close)
	if _, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Key: "magpie", Preset: provider.RemoteMagpiePreset, Chat: remote.URL}); err != nil {
		t.Fatal(err)
	}
	p, _ := provider.Find("office")
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{"fake/m1", "office/relaya/deepseek-chat", "office/group/fast", "office/group/old"}}); err != nil {
		t.Fatal(err)
	}
	list := func(asMagpie bool) map[string]json.RawMessage {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/v1/models", nil)
		if asMagpie {
			req.Header.Set(provider.DrawersHeader, "1")
		}
		New().Handler().ServeHTTP(rec, req)
		var out struct {
			Data []struct {
				ID    string          `json:"id"`
				Cards json.RawMessage `json:"magpie_cards"`
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got := map[string]json.RawMessage{}
		for _, m := range out.Data {
			got[m.ID] = m.Cards
		}
		return got
	}
	got := list(true)
	cards := func(id string) []string {
		t.Helper()
		raw, ok := got[id]
		if !ok {
			t.Fatalf("%s isn't listed: %v", id, got)
		}
		var cs []string
		if raw != nil {
			if err := json.Unmarshal(raw, &cs); err != nil {
				t.Fatal(err)
			}
		}
		return cs
	}
	if c := cards("group/pool"); !slices.Equal(c, []string{"fake", "office/relaya", "office/kiro", "office/home/claude"}) {
		t.Errorf("group/pool's cards: %q", c)
	}
	if c := cards("office/group/fast"); !slices.Equal(c, []string{"office/kiro", "office/home/claude"}) {
		t.Errorf("a Remote's group, passed on: %q", c)
	}
	if raw := got["office/group/old"]; raw != nil {
		t.Errorf("a Remote's group it told nothing of is told %s", raw)
	}
	if raw := got["fake/m1"]; raw != nil {
		t.Errorf("a model that is no group is told cards %s", raw)
	}
	for id, raw := range list(false) {
		if raw != nil {
			t.Errorf("an agent's list tells %s magpie_cards %s", id, raw)
		}
	}
}
