package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// new_niu_ma on X: an OpenAI key kept for its Decisions API has nothing
// ticked to chat with, and a gateway key's model picker listed none of it,
// so a key couldn't be held to gpt-6-luna. Its ticked Decisions models are
// offered, each once (one that chats too is there already); one unticked
// or disabled isn't, since no route serves it.
func TestCallerKeyModelsOfferDecisions(t *testing.T) {
	sandboxHome(t)
	for _, p := range []provider.Provider{
		{ID: "luna", Name: "OpenAI Decisions API", Key: "k", Chat: "https://api.openai.com/v1", NoModels: true,
			DecisionIDs: []string{"luna-extra", "luna-unticked", "luna-off"}, HiddenAPIModels: []string{"luna-unticked"}},
		{ID: "both", Name: "OpenAI", Key: "k", Chat: "https://api.openai.com/v1", Models: []string{"gpt-6-luna"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetDisabledModels([]string{"luna/luna-off"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.SetDisabledModels(nil) })
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/caller-keys/models", nil))
	var l struct{ Models []keyModelJSON }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil {
		t.Fatal(w.Code, w.Body)
	}
	var ids []string
	for _, m := range l.Models {
		if m.Provider == "luna" || m.Provider == "both" {
			ids = append(ids, m.ID)
		}
		if m.Unticked {
			t.Errorf("%s is marked unticked", m.ID)
		}
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"both/gpt-6-luna", "luna/gpt-6-luna", "luna/luna-extra"}) {
		t.Fatalf("offered %v", ids)
	}
}
