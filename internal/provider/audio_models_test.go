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

func TestAudioModelsUsePluginSpeechCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    plugin.Model
		want string
	}{
		{"audio only without tts", plugin.Model{ID: "eleven_multilingual_v2", OutputsSaid: true, Outputs: []string{"audio"}}, catalog.ServesSpeech},
		{"audio and text with tts", plugin.Model{ID: "chat-tts", OutputsSaid: true, Outputs: []string{"text", "audio"}}, ""},
		{"audio and image with tts", plugin.Model{ID: "image-tts", OutputsSaid: true, Outputs: []string{"audio", "image"}}, ""},
		{"audio and video with tts", plugin.Model{ID: "video-tts", OutputsSaid: true, Outputs: []string{"audio", "video"}}, ""},
		{"audio and pdf with tts", plugin.Model{ID: "pdf-tts", OutputsSaid: true, Outputs: []string{"audio", "pdf"}}, ""},
		{"text only with tts", plugin.Model{ID: "text-tts", OutputsSaid: true, Outputs: []string{"text"}}, ""},
		{"no output with tts", plugin.Model{ID: "silent-tts", OutputsSaid: true}, ""},
		{"undeclared output keeps tts id", plugin.Model{ID: "workbuddy-tts"}, catalog.ServesSpeech},
		{"undeclared output without tts", plugin.Model{ID: "eleven_v3"}, ""},
		{"transcription keeps its id", plugin.Model{ID: "workbuddy-transcribe", OutputsSaid: true}, catalog.ServesTranscription},
	} {
		t.Run(tc.name, func(t *testing.T) {
			azureHome(t)
			pp := plugin.Provider{ID: "speech-capabilities", Models: []plugin.Model{tc.m}}
			p := Provider{ID: pp.ID, Models: []string{"chosen"}, Account: &Account{Agent: "plugin", plugin: &pp, models: func() []catalog.Model { return pluginCatalog(pp) }}}
			if err := settings.Save(settings.Settings{
				ModelIDs: map[string]string{p.ID + "/chosen": tc.m.ID}, ModelNames: map[string]string{p.ID + "/chosen": "Chosen voice"},
			}); err != nil {
				t.Fatal(err)
			}
			ms := p.AudioModels()
			if tc.want == "" {
				if len(ms) != 0 {
					t.Fatalf("a model not made for an audio API was offered: %+v", ms)
				}
			} else if len(ms) != 1 || ms[0].ID != "chosen" || ms[0].Name != "Chosen voice" || ms[0].Serves != tc.want {
				t.Fatalf("AudioModels() = %+v, want chosen (%s) with its local name", ms, tc.want)
			}
		})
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
	ms = (&Provider{ID: "plan", Preset: "qwen-token-plan", Key: "fixture"}).AudioModels()
	for _, want := range []struct{ id, kind string }{{"qwen-audio-3.0-tts-plus", catalog.ServesSpeech}, {"qwen-audio-3.0-asr-flash", catalog.ServesTranscription}} {
		if !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == want.id && m.Serves == want.kind }) {
			t.Errorf("preset audio model not kept by its declared kind: %+v in %+v", want, ms)
		}
	}
}

func TestAudioModelsIncludeCodexDictation(t *testing.T) {
	azureHome(t)
	p := Provider{
		ID:        "codex",
		Responses: CodexBase,
		Account:   &Account{Agent: "codex", User: "me@example.com"},
		AccountModels: map[string][]string{
			"me@example.com": {"gpt-6.3-astra"},
		},
	}
	ms := p.AudioModels()
	if len(ms) != 1 || ms[0].ID != CodexTranscriber || ms[0].Name != "Dictation" || ms[0].Serves != catalog.ServesTranscription {
		t.Fatalf("AudioModels() = %+v, want codex-transcribe (Dictation)", ms)
	}
	// per-account chat model restriction never bars Codex dictation
	if !p.AccountServes("me@example.com", CodexTranscriber) {
		t.Fatal("AccountServes barred codex-transcribe on a Codex account restricted to chat models")
	}
	// a fetched chat-only /codex/models cache never makes Account.Lists drop codex-transcribe
	if err := catalog.SaveLive(accountModels("codex", "me@example.com"), CodexBase, []catalog.Model{{ID: "gpt-6.3-astra"}}); err != nil {
		t.Fatal(err)
	}
	if !p.Account.Lists(CodexTranscriber) {
		t.Fatal("Account.Lists(codex-transcribe) = false after chat-only model list cache")
	}
	// local alias and display name are respected
	if err := settings.Save(settings.Settings{
		ModelIDs:   map[string]string{"codex/my-stt": CodexTranscriber},
		ModelNames: map[string]string{"codex/my-stt": "My Dictation"},
	}); err != nil {
		t.Fatal(err)
	}
	ms = p.AudioModels()
	if len(ms) != 1 || ms[0].ID != "my-stt" || ms[0].Name != "My Dictation" || ms[0].Serves != catalog.ServesTranscription {
		t.Fatalf("aliased AudioModels() = %+v, want my-stt (My Dictation)", ms)
	}
	if !p.AccountServes("me@example.com", "my-stt") {
		t.Fatal("AccountServes barred aliased codex-transcribe")
	}
}
