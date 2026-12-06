package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// baranwang on X: a routing group showed each member's subscription
// quota, but none for a member another computer's magpie serves (a
// Remote magpie provider). Each such member now names the cards it is
// served by there (memberJSON.Cards): the remote's id, a slash and the
// provider path of the model as the remote lists it, which is the id the
// remote's cards have here (/api/usage/quotas, through RemoteCards). The
// Routing page draws a bar from them as it does from a provider's own
// (routing-group-remote-plans.test.cjs). Both magpies are fakes: this
// one's in a sandbox home, the remote an httptest server.
func TestGroupMemberOnARemoteNamesItsCards(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var asked atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-magpie-office" && r.Header.Get("X-Api-Key") != "sk-magpie-office" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != provider.RemoteCardsPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		asked.Add(1)
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []provider.SubscriptionQuota{
			{Provider: "codex", Name: "ChatGPT", Kind: "subscription", User: "a@remote.example", Windows: []provider.QuotaWindow{{Name: "7 days", Used: 38}}},
			{Provider: "claude", Name: "Claude", Kind: "subscription", User: "b@remote.example", Windows: []provider.QuotaWindow{{Name: "7 days", Used: 10}}},
			{Provider: "claude", Name: "Claude", Kind: "subscription", User: "c@remote.example", Windows: []provider.QuotaWindow{{Name: "7 days", Used: 30}}},
			// a relay's key, its plan told at the relay's own id there
			{Provider: "relay", Name: "Relay", Kind: "plan", Windows: []provider.QuotaWindow{{Name: "Month", Used: 50}}},
		}})
	}))
	t.Cleanup(remote.Close)
	t.Cleanup(provider.ForgetRemoteCardsForTest)
	provider.ForgetRemoteCardsForTest()
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-office", Chat: remote.URL}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "ka", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6"}}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("office")
	if err != nil {
		t.Fatal(err)
	}
	// the remote's list, as it names its models: provider/model
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "codex/gpt-6"}, {ID: "claude/opus-5"}, {ID: "relay/strata/m"}, {ID: "solo"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(
		`{"id":"mix","name":"Mix","routing":"order","members":["office/codex/gpt-6","office/claude/opus-5","office/relay/strata/m","office/solo","a/gpt-6"]}`)))
	if w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	var g *groupJSON
	st := groupsState()
	for i := range st.Groups {
		if st.Groups[i].ID == "mix" {
			g = &st.Groups[i]
		}
	}
	if g == nil {
		t.Fatalf("no group mix: %+v", st.Groups)
	}
	want := map[string]string{
		"office/codex/gpt-6":    "office/codex",
		"office/claude/opus-5":  "office/claude",
		"office/relay/strata/m": "office/relay/strata",
		"office/solo":           "", // no provider before its name there
		"a/gpt-6":               "", // this computer's own provider
	}
	got := map[string]string{}
	for _, m := range g.Info {
		got[m.ID] = m.Cards
		if m.ID != "a/gpt-6" && (m.Provider != "office" || !m.Ready) {
			t.Errorf("%s: served by %q, ready %v", m.ID, m.Provider, m.Ready)
		}
	}
	for id, c := range want {
		if got[id] != c {
			t.Errorf("%s: cards %q, want %q", id, got[id], c)
		}
	}
	// the ids are the cards' as this computer has them from the remote
	cards := map[string]int{}
	for _, q := range provider.RemoteCards(context.Background()) {
		if q.From == "Office" && len(q.Windows) > 0 {
			cards[q.Provider]++
		}
	}
	if cards["office/codex"] != 1 || cards["office/claude"] != 2 || cards["office/relay"] != 1 {
		t.Fatalf("the remote's cards here: %v", cards)
	}
	// a member's cards, or the nearest parent's (the relay's plan), are there
	for id, c := range want {
		if c == "" {
			continue
		}
		found := false
		for k := c; strings.Contains(k, "/"); k = k[:strings.LastIndex(k, "/")] {
			if cards[k] > 0 {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: no card at %s or a parent of it", id, c)
		}
	}
	if asked.Load() != 1 {
		t.Errorf("the remote asked %d times, want 1", asked.Load())
	}
	// a routing group of the remote's has members on several of its
	// providers, and another provider has no remote cards
	if c := provider.RemoteCardOf(*p, "group/auto-x"); c != "" {
		t.Errorf("a remote's group: %q", c)
	}
	if a, _ := provider.Find("a"); provider.RemoteCardOf(*a, "x/y") != "" {
		t.Error("a provider that is no Remote magpie named cards")
	}
}
