package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// tickRemote has the Remote magpie "office" (remoteQuotaHome's) list what
// list answers, ticked for models, then ask its cards at the fake peer
// again.
func tickRemote(t *testing.T, list string, models ...string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(list))
	}))
	defer srv.Close()
	p, err := Find("office")
	if err != nil {
		t.Fatal(err)
	}
	peerURL, anth := p.Chat, p.Anthropic
	p.Chat, p.Anthropic = srv.URL, srv.URL
	p.Models = models
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("office")
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.Chat, p.Anthropic = peerURL, anth
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	ForgetRemoteCardsForTest()
}

// remoteSubs is RemoteCards' subscription and plan cards by provider id
// here, each id's count.
func remoteSubs(t *testing.T) (map[string]int, map[string]SubscriptionQuota) {
	t.Helper()
	n, by := map[string]int{}, map[string]SubscriptionQuota{}
	for _, q := range RemoteCards(context.Background()) {
		if strings.HasSuffix(q.Provider, "/"+remoteKeyCard) {
			continue
		}
		n[q.Provider]++
		by[q.Provider] = q
	}
	return n, by
}

func groupPeer() *fakePeer {
	return &fakePeer{cards: []SubscriptionQuota{
		{Provider: "codex", Name: "Codex", Kind: "subscription", User: "a@x.com", Windows: []QuotaWindow{{Name: "5h", Used: 40}}},
		{Provider: "codex", Name: "Codex", Kind: "subscription", User: "b@x.com", Windows: []QuotaWindow{{Name: "5h", Used: 10}}},
		{Provider: "zhipu", Name: "GLM Coding", Kind: "plan", Windows: []QuotaWindow{{Name: "5h", Used: 5}}},
		{Provider: "kiro", Name: "Kiro", Kind: "subscription", User: "k@x.com", Windows: []QuotaWindow{{Name: "credits", Used: 1}}},
		{Provider: "home/claude", Name: "Claude · Home", Kind: "subscription", From: "Home", User: "c@x.com", Via: []string{"home-self", "office-self"}, Windows: []QuotaWindow{{Name: "5h", Used: 2}}},
	}}
}

// huige545 on X (0.1.5561 here, a Remote magpie there): ticked for the
// Remote's group/astra and its zhipu models, the Usage page showed the
// Remote's Zhipu and none of the 11 Codex accounts astra routes to, while
// the Remote's own quotas/cards told them to the same key. A group's
// members' providers, as the Remote's list tells them (magpie_cards),
// want their cards, a member it has from a magpie behind it too, and a
// provider no ticked model reaches still wants none.
func TestRemoteGroupTickedShowsItsMembersCards(t *testing.T) {
	remoteQuotaHome(t, groupPeer())
	tickRemote(t, `{"object":"list","data":[
		{"id":"group/astra","object":"model","owned_by":"office","magpie_by":"routing group","magpie_via":["b"],"magpie_cards":["codex","home/claude"]},
		{"id":"zhipu/glm-5","object":"model","owned_by":"zhipu","magpie_via":["b"]},
		{"id":"kiro/claude-x","object":"model","owned_by":"kiro","magpie_via":["b"]}]}`,
		"group/astra", "zhipu/glm-5")
	n, by := remoteSubs(t)
	if n["office/codex"] != 2 || n["office/zhipu"] != 1 || n["office/home/claude"] != 1 {
		t.Fatalf("astra's Codex accounts, its member behind Home, and Zhipu: %v", n)
	}
	if n["office/kiro"] != 0 {
		t.Errorf("Kiro, which no ticked model reaches, is shown: %v", n)
	}
	if _, ok := by["office/"+remoteGroupsCard]; ok {
		t.Errorf("a group whose providers are told says they aren't: %+v", by["office/"+remoteGroupsCard])
	}
	// passed on down a chain the same way
	var passed []string
	for _, q := range passedOnCards() {
		passed = append(passed, q.Provider)
	}
	if !slices.Contains(passed, "office/codex") || slices.Contains(passed, "office/kiro") {
		t.Errorf("passed on: %v", passed)
	}
}

// A Remote magpie before magpie_cards (huige545's runs 0.1.4626) doesn't
// say which providers its group reaches. Unknown is unknown: none of the
// cards no ticked model accounts for is shown (one might be a provider the
// key never reaches), and one card says why, naming the group, rather than
// the cards going missing with no word. With nothing left out, no such
// card.
func TestRemoteGroupUntoldSaysSo(t *testing.T) {
	remoteQuotaHome(t, groupPeer())
	tickRemote(t, `{"object":"list","data":[
		{"id":"group/astra","object":"model","owned_by":"office","magpie_by":"routing group","magpie_via":["b"]},
		{"id":"zhipu/glm-5","object":"model","owned_by":"zhipu","magpie_via":["b"]}]}`,
		"group/astra", "zhipu/glm-5")
	n, by := remoteSubs(t)
	if n["office/codex"] != 0 || n["office/kiro"] != 0 || n["office/home/claude"] != 0 || n["office/zhipu"] != 1 {
		t.Fatalf("an untold group's providers are unknown: Zhipu alone: %v", n)
	}
	g, ok := by["office/"+remoteGroupsCard]
	if !ok || !strings.HasPrefix(g.Error, errRemoteGroupsUntold) || !strings.Contains(g.Error, "group/astra") || g.From != "Office" {
		t.Fatalf("the cards left out are said, naming the group: %+v", g)
	}
	// a remote from before magpie_by: the id says it is a group
	tickRemote(t, `{"object":"list","data":[{"id":"group/astra","object":"model","owned_by":"office"},{"id":"zhipu/glm-5","object":"model","owned_by":"zhipu"}]}`,
		"group/astra", "zhipu/glm-5")
	if n, by := remoteSubs(t); n["office/codex"] != 0 || by["office/"+remoteGroupsCard].Error == "" {
		t.Errorf("a magpie before magpie_by: %v", n)
	}
	// every card accounted for: nothing to say
	peer := &fakePeer{cards: []SubscriptionQuota{{Provider: "zhipu", Name: "GLM Coding", Kind: "plan", Windows: []QuotaWindow{{Name: "5h", Used: 5}}}}}
	remoteQuotaHome(t, peer)
	tickRemote(t, `{"object":"list","data":[{"id":"group/astra","object":"model","owned_by":"office","magpie_by":"routing group"},{"id":"zhipu/glm-5","object":"model","owned_by":"zhipu"}]}`,
		"group/astra", "zhipu/glm-5")
	if n, _ := remoteSubs(t); n["office/"+remoteGroupsCard] != 0 || n["office/zhipu"] != 1 {
		t.Errorf("nothing was left out, yet: %v", n)
	}
}

// A group told with no member found there (its providers all off) wants
// no card and isn't "untold": the magpie there said.
func TestRemoteGroupToldEmpty(t *testing.T) {
	remoteQuotaHome(t, groupPeer())
	tickRemote(t, `{"object":"list","data":[{"id":"group/astra","object":"model","owned_by":"office","magpie_by":"routing group","magpie_cards":[]},{"id":"zhipu/glm-5","object":"model","owned_by":"zhipu"}]}`,
		"group/astra", "zhipu/glm-5")
	n, _ := remoteSubs(t)
	if n["office/codex"] != 0 || n["office/"+remoteGroupsCard] != 0 || n["office/zhipu"] != 1 {
		t.Errorf("told empty: %v", n)
	}
}

func TestCardWantedForGroupPaths(t *testing.T) {
	w := cardWantedFor([]string{"zhipu/glm-5"}, "codex", "home/claude")
	for _, id := range []string{"zhipu", "codex", "home/claude", "home"} {
		if !w(id) {
			t.Errorf("%q not wanted", id)
		}
	}
	for _, id := range []string{"kiro", "home/codex", "codex/x", "group"} {
		if w(id) {
			t.Errorf("%q wanted", id)
		}
	}
}
