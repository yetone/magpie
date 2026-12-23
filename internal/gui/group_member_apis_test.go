package gui

import (
	"encoding/json"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// 小八 on Discord: two providers that only embed, both "routing only"
// (Provider.Unlisted), were a routing group's members. POST /v1/embeddings
// to the group failed over from the first to the second, and yet the
// group's editor drew the second as unavailable: the page asked the chat
// lists, which keep an embedding model out. A member is ready by the API
// its model is made for, and says which; one that API's route wouldn't ask
// stays not ready.
func TestGroupMemberOfAnotherAPIIsReady(t *testing.T) {
	sandboxHome(t)
	const base = "http://127.0.0.1:1/v1"
	embeds := []catalog.Model{{ID: "emb-a", Serves: catalog.ServesEmbedding}}
	for _, p := range []struct {
		p    provider.Provider
		live []catalog.Model
	}{
		// embeds alone, routing only: the reporter's
		{provider.Provider{ID: "moark", Name: "Moark", Key: "k", Chat: base, Unlisted: true}, embeds},
		// a chat model picked, the other APIs' models beside it
		{provider.Provider{ID: "apis", Name: "APIs", Key: "k", Chat: base, Models: []string{"text"}}, []catalog.Model{{ID: "text"}, {ID: "other"},
			{ID: "vid-a", Films: true}, {ID: "emb-a", Serves: catalog.ServesEmbedding}, {ID: "rr-a", Serves: catalog.ServesRerank},
			{ID: "tts-a", Serves: catalog.ServesSpeech}, {ID: "stt-a", Serves: catalog.ServesTranscription}}},
		{provider.Provider{ID: "gone", Name: "Gone", Key: "k", Chat: base, Off: true}, embeds},
	} {
		if err := provider.Save(p.p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.p.ID, p.p.Chat, p.live); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "vectors", Name: "Vectors", Members: []string{"moark/emb-a", "apis/emb-a"}, Routing: provider.Ordered},
		{ID: "picked", Name: "Picked", Members: []string{"apis/text", "moark/emb-a"}, Routing: provider.Manual, Pick: "moark/emb-a"},
		{ID: "kinds", Name: "Kinds", Members: []string{"apis/text", "apis/vid-a", "apis/rr-a", "apis/tts-a", "apis/stt-a"}},
		{ID: "none", Name: "None", Members: []string{"apis/nothing-here", "apis/other", "gone/emb-a"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	type member struct {
		ID, Provider, Name, Model, Makes, Serves string
		Ready, ProviderOff                       bool
		On                                       int
	}
	// as the page reads it
	b, err := json.Marshal(groupsState())
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Groups []struct {
			ID         string
			Ready      bool
			MemberInfo []member
		}
	}
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	ready, got := map[string]bool{}, map[string]member{}
	for _, g := range state.Groups {
		ready[g.ID] = g.Ready
		for _, m := range g.MemberInfo {
			got[g.ID+" "+m.ID] = m
		}
	}
	for g, want := range map[string]bool{"vectors": true, "picked": true, "kinds": true, "none": false} {
		if ready[g] != want {
			t.Errorf("group %s ready %v, want %v", g, ready[g], want)
		}
	}
	for at, want := range map[string]member{
		"vectors moark/emb-a": {Provider: "moark", Name: "Moark", Model: "emb-a", Serves: "embedding", Ready: true, On: 1},
		"vectors apis/emb-a":  {Provider: "apis", Name: "APIs", Model: "emb-a", Serves: "embedding", Ready: true, On: 1},
		"picked moark/emb-a":  {Provider: "moark", Name: "Moark", Model: "emb-a", Serves: "embedding", Ready: true, On: 1},
		"kinds apis/text":     {Provider: "apis", Name: "APIs", Model: "text", Ready: true, On: 1},
		"kinds apis/vid-a":    {Provider: "apis", Name: "APIs", Model: "vid-a", Makes: "video", Ready: true, On: 1},
		"kinds apis/rr-a":     {Provider: "apis", Name: "APIs", Model: "rr-a", Serves: "rerank", Ready: true, On: 1},
		"kinds apis/tts-a":    {Provider: "apis", Name: "APIs", Model: "tts-a", Serves: "speech", Ready: true, On: 1},
		"kinds apis/stt-a":    {Provider: "apis", Name: "APIs", Model: "stt-a", Serves: "transcription", Ready: true, On: 1},
	} {
		m, ok := got[at]
		m.ID = ""
		if !ok || m != want {
			t.Errorf("%s: %+v (%v), want %+v", at, m, ok, want)
		}
	}
	// a model on no list, a chat model left unticked, a provider switched off
	for _, at := range []string{"none apis/nothing-here", "none apis/other", "none gone/emb-a"} {
		if m, ok := got[at]; !ok || m.Ready {
			t.Errorf("%s: %+v (%v), want it not ready", at, m, ok)
		}
	}
	if !got["none gone/emb-a"].ProviderOff {
		t.Errorf("gone/emb-a doesn't say its provider is off: %+v", got["none gone/emb-a"])
	}
}
