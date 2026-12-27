package provider

import (
	"os"
	"slices"
	"strings"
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

// DeepSeek's own speech APIs have an id each, magpie's, at DeepSeek's host
// with a key and nowhere else: not a relay that calls itself DeepSeek, a
// plugin, a sign-in or another magpie (#6589). They are read as what they
// are, and none is among the models an agent is offered or a routing group
// is made of.
func TestDeepSeekOwnAudio(t *testing.T) {
	azureHome(t)
	key := func(preset, base string) Provider {
		return Provider{ID: "deepseek", Name: "DeepSeek", Preset: preset, Chat: base, Key: "k", Models: []string{"deepseek-v4-flash"}}
	}
	pp := plugin.Provider{ID: "deepseek", Models: []plugin.Model{{ID: "deepseek-v4-flash"}}}
	account := key("", "https://api.deepseek.com/v1")
	account.Account = &Account{Agent: "deepseek", models: func() []catalog.Model { return nil }}
	noList := key("deepseek", "https://api.deepseek.com/v1")
	noList.ListOff = true
	for name, c := range map[string]struct {
		p    Provider
		want bool
	}{
		"DeepSeek":                    {key("deepseek", "https://api.deepseek.com/v1"), true},
		"without the /v1":             {key("deepseek", "https://api.deepseek.com"), true},
		"added by hand":               {key("", "https://API.DeepSeek.com/v1"), true},
		"a relay":                     {key("deepseek", "https://relay.example/v1"), false},
		"a relay's look-alike":        {key("deepseek", "https://api.deepseek.com.relay.example/v1"), false},
		"DeepSeek's name in the path": {key("deepseek", "https://relay.example/api.deepseek.com/v1"), false},
		"another magpie":              {key(RemoteMagpiePreset, "https://api.deepseek.com/v1"), false},
		"a sign-in":                   {account, false},
		"a plugin":                    {Provider{ID: "deepseek", Chat: "https://api.deepseek.com/v1", Account: &Account{Agent: "plugin", plugin: &pp, models: func() []catalog.Model { return pluginCatalog(pp) }}}, false},
		"its model list turned off":   {noList, false},
	} {
		var got []string
		for _, m := range c.p.AudioModels() {
			got = append(got, m.ID+" "+m.Name+" "+m.Serves)
		}
		slices.Sort(got)
		want := []string{"deepseek-transcribe DeepSeek ASR " + catalog.ServesTranscription, "deepseek-tts DeepSeek TTS " + catalog.ServesSpeech}
		if !c.want {
			want = nil
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q", name, got)
		}
		// what is asked for and picked is read from the plan's lists
		got = nil
		for _, m := range append(c.p.PlanTranscribers(), c.p.PlanSpeakers()...) {
			got = append(got, m.ID+" "+m.Name+" "+m.Serves)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s's plan: %q", name, got)
		}
	}
	for id, kind := range map[string]string{DeepSeekSpeaker: catalog.ServesSpeech, DeepSeekTranscriber: catalog.ServesTranscription, "deepseek-v4-flash": "", "deepseek-ocr": ""} {
		if got := catalog.ServesOf(id); got != kind {
			t.Errorf("%s is read as %q, want %q", id, got, kind)
		}
	}

	if err := Save(key("deepseek", "https://api.deepseek.com/v1")); err != nil {
		t.Fatal(err)
	}
	p, err := Find("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	l := KeptListing(*p)
	for _, m := range slices.Concat(p.Available(), p.Exposed(), l.Available, l.Exposed, l.Newest) {
		if m.ID != "deepseek-v4-flash" {
			t.Errorf("offered as a chat model: %+v", m)
		}
	}
}

// ListUnread tells a list magpie doesn't have from one that names nothing.
func TestListUnread(t *testing.T) {
	azureHome(t)
	p := Provider{ID: "v", Name: "V", Chat: "https://v.example/v1", Key: "k", Models: []string{"chat-1"}}
	if !p.ListUnread() {
		t.Error("never fetched")
	}
	if err := catalog.SaveLive("v", "https://v.example/v1", []catalog.Model{{ID: "chat-1"}}); err != nil {
		t.Fatal(err)
	}
	if p.ListUnread() {
		t.Error("fetched")
	}
	b, err := os.ReadFile(catalog.LivePath("v"))
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"broken":                         string(b[:len(b)/2]),
		"kept before lists had the rest": strings.Replace(string(b), `"kinded"`, `"other"`, 1),
	} {
		if err := os.WriteFile(catalog.LivePath("v"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if !p.ListUnread() {
			t.Error(name)
		}
	}
	if err := os.Remove(catalog.LivePath("v")); err != nil {
		t.Fatal(err)
	}
	if !p.ListUnread() {
		t.Error("lost")
	}
	account := Provider{ID: "c", Account: &Account{Agent: "claude"}}
	if account.ListUnread() {
		t.Error("a sign-in whose models are magpie's own")
	}
}
