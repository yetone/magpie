package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// new_niu_ma on X: gpt-6-luna, ticked as a Decisions model of an OpenAI
// key, was in no list magpie gives. /v1/models?kind=decision lists it, as
// it lists the other kinds a client doesn't chat with, with the ones added
// by hand, and none unticked, disabled or kept from the gateway key; a GET
// by its id finds it. The plain list, an agent's, Cherry Studio's and the
// one another magpie asks for don't gain it: it would be offered to chat
// with, or read as a model that never does. One that chats too stays one
// chat row in "all", and is under decision when that is asked for.
func TestModelsListDecisionsWhenAsked(t *testing.T) {
	fresh(t)
	for _, p := range []provider.Provider{
		{ID: "luna", Name: "OpenAI Decisions API", Key: "k", Chat: "https://api.openai.com/v1", NoModels: true,
			DecisionIDs: []string{"luna-extra", "luna-unticked", "luna-off"}, HiddenAPIModels: []string{"luna-unticked"}},
		{ID: "both", Name: "OpenAI", Key: "k", Chat: "https://api.openai.com/v1", Models: []string{"gpt-6-sol", "gpt-6-luna"}},
		{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example/v1", Models: []string{"gpt-6-luna"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetDisabledModels([]string{"luna/luna-off"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.SetDisabledModels(nil) })
	h := New().Handler()
	type row struct{ ID, Kind string }
	get := func(path string, header map[string]string) (int, []byte) {
		r := httptest.NewRequest("GET", path, nil)
		for k, v := range header {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes()
	}
	list := func(path string, header map[string]string) (chat, decision []string) {
		t.Helper()
		code, body := get(path, header)
		var l struct{ Data []row }
		if err := json.Unmarshal(body, &l); err != nil || code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		for _, m := range l.Data {
			switch m.Kind {
			case "decision":
				decision = append(decision, m.ID)
			case "", "chat":
				chat = append(chat, m.ID)
			}
		}
		slices.Sort(chat)
		slices.Sort(decision)
		return
	}
	served := []string{"both/gpt-6-luna", "luna/gpt-6-luna", "luna/luna-extra"}
	if chat, dec := list("/v1/models?kind=decision", nil); len(chat) != 0 || !slices.Equal(dec, served) {
		t.Fatalf("kind=decision: chat %v, decision %v, want %v", chat, dec, served)
	}
	chat, dec := list("/v1/models?kind=all", nil)
	if !slices.Contains(chat, "both/gpt-6-luna") || !slices.Equal(dec, served[1:]) {
		t.Fatalf("kind=all: chat %v, decision %v: a model that chats too is one row, to chat with", chat, dec)
	}
	for name, header := range map[string]map[string]string{
		"plain": nil, "opencode": {"User-Agent": "opencode/1.2.3"}, "cherry": {"User-Agent": cherryUA},
		"another magpie": {provider.ServingHeader: "1", provider.DecidersHeader: "1"},
	} {
		if chat, dec := list("/v1/models", header); len(dec) != 0 || slices.Contains(chat, "luna/gpt-6-luna") || !slices.Contains(chat, "both/gpt-6-luna") {
			t.Errorf("%s's list: chat %v, decision %v", name, chat, dec)
		}
	}
	for id, want := range map[string]int{"luna/gpt-6-luna": 200, "luna/luna-extra": 200, "luna/luna-unticked": 404, "luna/luna-off": 404} {
		if code, body := get("/v1/models/"+id, nil); code != want {
			t.Errorf("GET %s: %d %s, want %d", id, code, body, want)
		}
	}
	// a gateway key held to one is told of that one alone
	keys, secrets := newCaller(t, "Router")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"luna/gpt-6-luna"}}); err != nil {
		t.Fatal(err)
	}
	if _, dec := list("/v1/models?kind=decision", map[string]string{"Authorization": "Bearer " + secrets[0]}); !slices.Equal(dec, []string{"luna/gpt-6-luna"}) {
		t.Errorf("a key held to luna/gpt-6-luna is told of %v", dec)
	}
}
