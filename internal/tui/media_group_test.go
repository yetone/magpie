package tui

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// The member picker offers the models of the APIs that are no chat, each
// saying what it is for, as the Routing page's does (cheez_ai on X). One
// unticked in its provider's editor or disabled is left out, one the group
// has is too, and a group of decision models is offered none.
func TestMemberOptionsOfferMediaModels(t *testing.T) {
	home(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", HiddenAPIModels: []string{"tts-old"}}
	for _, p := range []provider.Provider{p, {ID: "ja", Name: "JA", Key: "k1", Decide: "http://127.0.0.1:1/v1"}} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "gpt-5.5"}, {ID: "gpt-image-2", Draws: true}, {ID: "sora-2", Films: true},
		{ID: "text-embedding-3-small", Serves: catalog.ServesEmbedding}, {ID: "rerank-1", Serves: catalog.ServesRerank},
		{ID: "tts-1", Serves: catalog.ServesSpeech}, {ID: "tts-old", Serves: catalog.ServesSpeech}, {ID: "tts-off", Serves: catalog.ServesSpeech},
		{ID: "whisper-1", Serves: catalog.ServesTranscription}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetDisabledModels([]string{"relay/tts-off"}); err != nil {
		t.Fatal(err)
	}
	notes := func(skip []string, self string) map[string]string {
		out := map[string]string{}
		for _, o := range memberOptions(skip, self) {
			if _, twice := out[o.Value]; twice {
				t.Errorf("%s is offered twice", o.Value)
			}
			out[o.Value] = o.Note
		}
		return out
	}
	got := notes([]string{"relay/whisper-1"}, "")
	for id, kind := range map[string]string{"relay/gpt-image-2": "image model", "relay/sora-2": "video model", "relay/text-embedding-3-small": "embedding model",
		"relay/rerank-1": "rerank model", "relay/tts-1": "speech model"} {
		if note, ok := got[id]; !ok || !strings.HasSuffix(note, tr(kind)) {
			t.Errorf("%s: offered %v, its note %q", id, ok, note)
		}
	}
	for _, id := range []string{"relay/tts-old", "relay/tts-off", "relay/whisper-1"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s is offered", id)
		}
	}
	if note, ok := got["relay/gpt-5.5"]; !ok || strings.Contains(note, "model") {
		t.Errorf("the chat model: offered %v, its note %q", ok, note)
	}
	if err := provider.SaveGroup(provider.Group{ID: "jevs", Name: "Jevs", Members: []string{"ja/jev-latest"}}); err != nil {
		t.Fatal(err)
	}
	for id := range notes(nil, "jevs") {
		if !provider.IsDecider(id) {
			t.Errorf("a group of decision models is offered %s", id)
		}
	}
}
