package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// xjdata on X: AI Studio's model list names each model as models/<id>,
// and an agent's bare gemini-3.5-flash was 404 "magpie knows no model",
// though Google answers a model by its bare id. A bare id is the model a
// Gemini API lists as models/<id>, when no provider lists the bare id
// itself; with the provider's id before it, it goes on as the model listed
// too (askedFor), so what is set for that model holds. An id none lists
// either way is still no model.
func TestGeminiBareChatID(t *testing.T) {
	arkHome(t)
	g, err := FromPreset("google")
	if err != nil {
		t.Fatal(err)
	}
	g.Key = "AIza-test"
	relay := Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example.com/v1", Key: "k"}
	for _, p := range []Provider{g, relay} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := catalog.SaveLive("google", AIStudioChat, []catalog.Model{{ID: "models/gemini-3.5-flash"}, {ID: "models/gemini-3.5-pro"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", relay.Chat, []catalog.Model{{ID: "gemini-3.5-pro"}}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"gemini-3.5-flash":        "google models/gemini-3.5-flash",
		"models/gemini-3.5-flash": "google models/gemini-3.5-flash",
		"google/gemini-3.5-flash": "google models/gemini-3.5-flash",
		"gemini-3.5-pro":          "relay gemini-3.5-pro", // listed bare by a provider: that one
	} {
		if p, m, ok := Resolve(id); !ok || p.ID+" "+m != want {
			t.Errorf("%s: %s %s %v, want %s", id, p.ID, m, ok, want)
		}
	}
	for _, id := range []string{"gemini-9-nothing", "models/gemini-9-nothing"} {
		if p, m, ok := Resolve(id); ok {
			t.Errorf("%s resolved to %s %s", id, p.ID, m)
		}
	}
}
