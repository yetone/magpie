package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

func TestAudioModelsIncludePluginAudioOnlyCatalog(t *testing.T) {
	azureHome(t)
	pp := plugin.Provider{ID: "audio-fixture", Models: []plugin.Model{
		{ID: "workbuddy-tts", Name: "Read aloud", OutputsSaid: true, Outputs: []string{"audio"}},
		{ID: "workbuddy-transcribe", Name: "Dictation", OutputsSaid: true},
		{ID: "audio-chat", InputsSaid: true, Inputs: []string{"text", "audio"}, OutputsSaid: true, Outputs: []string{"text", "audio"}},
	}}
	p := Provider{ID: pp.ID, Account: &Account{Agent: "plugin", plugin: &pp, models: func() []catalog.Model { return pluginCatalog(pp) }}}
	if err := settings.Save(settings.Settings{ModelIDs: map[string]string{"audio-fixture/my-voice": "workbuddy-tts"}, ModelNames: map[string]string{"audio-fixture/my-voice": "My voice"}}); err != nil {
		t.Fatal(err)
	}
	ms := p.AudioModels()
	for _, want := range []struct{ id, name, kind string }{
		{"my-voice", "My voice", catalog.ServesSpeech},
		{"workbuddy-transcribe", "Dictation", catalog.ServesTranscription},
	} {
		if !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == want.id && m.Name == want.name && m.Serves == want.kind }) {
			t.Errorf("audio-only plugin model absent or using its upstream id: want %+v in %+v", want, ms)
		}
	}
	if len(ms) != 2 {
		t.Errorf("an audio-capable chat model was classified as a speech API: %+v", ms)
	}
}

func TestAudioModelsWithAvailableReusesProviderListing(t *testing.T) {
	azureHome(t)
	p := Provider{ID: "listed", Account: &Account{models: func() []catalog.Model {
		panic("AudioModelsWithAvailable rebuilt the provider listing")
	}}}
	got := p.AudioModelsWithAvailable([]catalog.Model{{ID: "read-aloud", Serves: catalog.ServesSpeech}})
	if !slices.ContainsFunc(got, func(m catalog.Model) bool { return m.ID == "read-aloud" && m.Serves == catalog.ServesSpeech }) {
		t.Fatalf("preloaded provider listing was not used: %+v", got)
	}
}

func TestAudioModelsKeepManualAliasesAndPresetKinds(t *testing.T) {
	azureHome(t)
	if err := settings.Save(settings.Settings{ModelIDs: map[string]string{
		"manual/voice": "tts-1", "manual/dictation": "whisper-1", "manual/chat-tts": "gpt-5.5",
	}}); err != nil {
		t.Fatal(err)
	}
	p := Provider{ID: "manual", ListOff: true, Models: []string{"voice", "dictation", "chat-tts"}}
	if err := catalog.SaveLive(p.ID, "http://127.0.0.1:1/v1", []catalog.Model{{ID: "old-tts", Serves: catalog.ServesSpeech}}); err != nil {
		t.Fatal(err)
	}
	ms := p.AudioModels()
	if len(ms) != 2 || ms[0].ID != "voice" || ms[0].Serves != catalog.ServesSpeech || ms[1].ID != "dictation" || ms[1].Serves != catalog.ServesTranscription {
		t.Fatalf("manual audio ids reclassified by their aliases or old list: %+v", ms)
	}
	ms = (Provider{ID: "plan", Preset: "qwen-token-plan", Key: "fixture"}).AudioModels()
	for _, want := range []struct{ id, kind string }{{"qwen-audio-3.0-tts-plus", catalog.ServesSpeech}, {"qwen-audio-3.0-asr-flash", catalog.ServesTranscription}} {
		if !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == want.id && m.Serves == want.kind }) {
			t.Errorf("preset audio model not kept by its declared kind: %+v in %+v", want, ms)
		}
	}
}
