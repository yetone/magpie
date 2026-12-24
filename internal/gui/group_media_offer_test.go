package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// cheez_ai on X: a group's "Add a model" offers the models of every API a
// group can be asked at, not the image models alone: video, embedding,
// rerank, speech and transcription models, each saying what it is for.
// One unticked in its provider's editor or disabled in Settings › Models
// isn't offered, but an unticked one a group names is there for its card.
// The chat models, the found groups and what agents are offered stay as
// they are without them.
func TestGroupEditorOffersMediaModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	live := func(p provider.Provider, media bool) {
		t.Helper()
		ms := []catalog.Model{{ID: "gpt-5.5"}, {ID: "gpt-5.5-mini"}}
		if media {
			ms = append(ms, []catalog.Model{{ID: "gpt-image-2", Draws: true}, {ID: "gpt-image-off", Draws: true},
				{ID: "sora-2", Films: true}, {ID: "sora-off", Films: true},
				{ID: "text-embedding-3-small", Serves: catalog.ServesEmbedding}, {ID: "bge-m3", Serves: catalog.ServesEmbedding},
				{ID: "rerank-1", Serves: catalog.ServesRerank}, {ID: "tts-1", Serves: catalog.ServesSpeech},
				{ID: "whisper-1", Serves: catalog.ServesTranscription}, {ID: "whisper-off", Serves: catalog.ServesTranscription}}...)
		}
		if err := catalog.SaveLive(p.ID, p.Chat, ms); err != nil {
			t.Fatal(err)
		}
	}
	ps := []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1"},
		{ID: "pix", Name: "Pix", Key: "k", Chat: "http://127.0.0.1:2/v1", HiddenAPIModels: []string{"bge-m3"}},
	}
	for _, p := range ps {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		live(p, false)
	}
	type said struct{ makes, serves string }
	kinds := func(ms []modelRef) map[string]said {
		out := map[string]said{}
		for _, m := range ms {
			out[m.ID] = said{m.Makes, m.Serves}
		}
		return out
	}
	ids := func(ms []modelRef) (out []string) {
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return out
	}
	agents := func() (out []string) {
		for _, e := range provider.Catalog() {
			out = append(out, e.ID)
		}
		return out
	}
	was, wasAgents := groupsState(), agents()

	for _, p := range ps {
		live(p, true)
	}
	if err := provider.SetDisabledModels([]string{"relay/*-off"}); err != nil {
		t.Fatal(err)
	}
	st := groupsState()
	got := kinds(st.Media)
	want := map[string]said{}
	for _, p := range []string{"relay", "pix"} {
		want[p+"/sora-2"] = said{makes: "video"}
		want[p+"/text-embedding-3-small"] = said{serves: catalog.ServesEmbedding}
		want[p+"/rerank-1"] = said{serves: catalog.ServesRerank}
		want[p+"/tts-1"] = said{serves: catalog.ServesSpeech}
		want[p+"/whisper-1"] = said{serves: catalog.ServesTranscription}
	}
	want["relay/bge-m3"] = said{serves: catalog.ServesEmbedding}
	want["pix/sora-off"] = said{makes: "video"}
	want["pix/whisper-off"] = said{serves: catalog.ServesTranscription}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("offered %v\nwant %v", got, want)
	}
	if d := ids(st.Drawers); !slices.Contains(d, "relay/gpt-image-2") || !slices.Contains(d, "pix/gpt-image-off") || slices.Contains(d, "relay/gpt-image-off") {
		t.Errorf("image models offered: %v", d)
	}
	for _, m := range st.Media {
		if m.Name == "" || m.PName == "" || m.Provider == "" {
			t.Errorf("%+v", m)
		}
	}
	if a, b := ids(was.Models), ids(st.Models); !slices.Equal(a, b) {
		t.Errorf("the chat models offered went from %v to %v", a, b)
	}
	if a, b := was.Groups, st.Groups; len(a) != len(b) {
		t.Errorf("the groups went from %d to %d: %+v", len(a), len(b), b)
	}
	if got := agents(); !slices.Equal(got, wasAgents) {
		t.Errorf("agents are offered %v, before %v", got, wasAgents)
	}

	if err := provider.SaveGroup(provider.Group{ID: "vectors", Name: "Vectors", Members: []string{"relay/bge-m3", "pix/bge-m3"}}); err != nil {
		t.Fatal(err)
	}
	st = groupsState()
	if got := kinds(st.Media); got["pix/bge-m3"].serves != catalog.ServesEmbedding {
		t.Errorf("an unticked model a group names isn't there for its card: %v", got)
	}
	i := slices.IndexFunc(st.Groups, func(g groupJSON) bool { return g.ID == "vectors" })
	if i < 0 || !st.Groups[i].Ready || slices.ContainsFunc(st.Groups[i].Info, func(m memberJSON) bool { return !m.Ready }) {
		t.Errorf("the group of them isn't ready: %+v", st.Groups)
	}
}

// A model listed to chat with that the user marked a Speech or
// Transcription one says so in the picker, as a chat to the group goes
// past it (provider.ServesOnly), but not one models.dev knows to chat too.
func TestGroupEditorSaysAMarkedModelsKind(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","models":{
	 "gpt-audio":{"id":"gpt-audio","modalities":{"input":["text","audio"],"output":["text","audio"]}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"talker", "gpt-audio", "voice-9", "ears-9"}}); err != nil {
		t.Fatal(err)
	}
	for m, k := range map[string]string{"gpt-audio": provider.KindSpeech, "voice-9": provider.KindSpeech, "ears-9": provider.KindTranscription} {
		if err := provider.SetModelKind("relay/"+m, k); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]string{}
	for _, m := range groupsState().Models {
		got[m.ID] = m.Serves
	}
	want := map[string]string{"relay/talker": "", "relay/gpt-audio": "", "relay/voice-9": catalog.ServesSpeech, "relay/ears-9": catalog.ServesTranscription}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the chat models' kinds are %v, want %v", got, want)
	}
}
