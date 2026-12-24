package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// `magpie group` takes a model of an API that is no chat as a member, as
// the Routing page's Add a model offers it (cheez_ai on X): it was refused
// as a model magpie doesn't know, so such a group could only be typed into
// groups.json. One with a level or :fast is refused, as it answers no chat,
// and so is one no provider serves or one disabled in Settings.
func TestGroupTakesMediaModels(t *testing.T) {
	groupsHome(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", HiddenAPIModels: []string{"tts-old"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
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
	add := func(members string) ([]string, error) {
		t.Helper()
		_ = provider.DeleteGroup("media")
		_, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "add", "media", "models=" + members}) })
		if err != nil {
			return nil, err
		}
		for _, g := range provider.Groups() {
			if g.ID == "media" {
				return g.Members, nil
			}
		}
		t.Fatalf("%s: no group", members)
		return nil, nil
	}
	for in, want := range map[string]string{
		"relay/gpt-5.5": "relay/gpt-5.5", "relay/gpt-image-2": "relay/gpt-image-2", "relay/sora-2": "relay/sora-2",
		"relay/text-embedding-3-small": "relay/text-embedding-3-small", "relay/rerank-1": "relay/rerank-1",
		"relay/tts-1": "relay/tts-1", "relay/whisper-1": "relay/whisper-1",
		"Relay/TTS-1": "relay/tts-1", "whisper-1": "relay/whisper-1", // another case, and its model alone
		"relay/tts-old": "relay/tts-old", // unticked, it still serves when named
	} {
		if got, err := add(in); err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("models=%s: %v, %v", in, got, err)
		}
	}
	for in, why := range map[string]string{
		"relay/tts-1:high": "answers no chat", "relay/tts-1:fast": "answers no chat",
		"relay/tts-2": "did you mean relay/tts-1", "relay/tts-off": "knows no model",
	} {
		if got, err := add(in); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("models=%s: %v, %v; want an error with %q", in, got, err, why)
		}
	}
}
