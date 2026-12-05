package gateway

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A speech or transcription model whose id doesn't say so (Hank on
// Discord: a speech model added by hand could only be said to make
// images or videos) is said so by the user: it is listed under Text to
// speech or Speech to text, taken as the first of its API's, and drawn
// and filmed with by nobody. One whose id says speech, said to draw, is
// no speech model any more; said of nothing, each goes back.
func TestCustomProviderAudioTheUserMarks(t *testing.T) {
	fresh(t)
	up := newOpenAIVideos(t)
	p := saveFetched(t, provider.Provider{ID: "studio", Name: "Studio", Chat: up.URL + "/v1", Key: "sk-studio", Models: []string{"voice-9", "ears-9", "say-tts-1"}})
	audio := func() map[string]string {
		out := map[string]string{}
		for _, m := range p.AudioModels() {
			out[m.ID] = m.Serves
		}
		return out
	}
	if got := audio(); len(got) != 1 || got["say-tts-1"] != catalog.ServesSpeech {
		t.Fatalf("before: %v", got)
	}
	for ref, kind := range map[string]string{"studio/voice-9": provider.KindSpeech, "studio/ears-9": provider.KindTranscription, "studio/say-tts-1": provider.KindImage} {
		if err := provider.SetModelKind(ref, kind); err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
	}
	if got := audio(); len(got) != 2 || got["voice-9"] != catalog.ServesSpeech || got["ears-9"] != catalog.ServesTranscription {
		t.Fatalf("marked: %v", got)
	}
	if got, want := FirstServing(catalog.ServesSpeech), "studio/voice-9"; got != want {
		t.Fatalf("first speech %q, want %q", got, want)
	}
	if got, want := FirstServing(catalog.ServesTranscription), "studio/ears-9"; got != want {
		t.Fatalf("first transcription %q, want %q", got, want)
	}
	for _, ms := range [][]catalog.Model{Drawers(p), Videomakers(p)} {
		if slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == "voice-9" || m.ID == "ears-9" }) {
			t.Fatalf("an audio model draws or films: %v", ms)
		}
	}
	if k := provider.MakesOnly(p, "voice-9", nil); k != "" {
		t.Fatalf("makes only %q", k)
	}
	for _, ref := range []string{"studio/voice-9", "studio/ears-9", "studio/say-tts-1"} {
		if err := provider.SetModelKind(ref, ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := audio(); len(got) != 1 || got["say-tts-1"] != catalog.ServesSpeech {
		t.Fatalf("unmarked: %v", got)
	}
}
