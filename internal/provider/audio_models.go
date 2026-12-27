package provider

import (
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// CodexTranscriber is the speech-to-text model a ChatGPT (Codex) account
// serves through its dictation endpoint (POST /backend-api/transcribe,
// codex-rs/backend-client/src/client.rs transcribe_audio). ChatGPT picks
// the transcription model itself and takes no model field, so one id
// stands for it, just as GPT Image does for ChatGPT image generation.
const CodexTranscriber = "codex-transcribe"

// TranscribesCodex reports whether p is a ChatGPT (Codex) account whose
// backend serves dictation at /backend-api/transcribe.
func (p *Provider) TranscribesCodex() bool {
	return p.Account != nil && p.Account.Agent == "codex" && p.Base(Responses) != ""
}

// DeepSeekTranscriber and DeepSeekSpeaker are DeepSeek's own speech-to-text
// and text-to-speech APIs (POST /v1/tools/asr and /v1/tools/tts, #6589).
// They take no model field and no list of DeepSeek's names them, so
// magpie gives each an id, as it does ChatGPT's dictation: no name of a
// DeepSeek model, and one catalog.ServesOf reads the kind from.
const (
	DeepSeekTranscriber = "deepseek-transcribe"
	DeepSeekSpeaker     = "deepseek-tts"
)

// DeepSeekOwnAudio reports whether p is asked at DeepSeek's own API with a
// key, where its speech APIs are: by the host, so a DeepSeek provider
// pointed at a relay has none, and a custom provider at DeepSeek's has.
func (p *Provider) DeepSeekOwnAudio() bool {
	return p.Account == nil && !p.IsPlugin() && !p.IsRemoteMagpie() && HostOf(p.OpenAIBase()) == DeepSeekHost
}

// deepSeekAudio is the model of DeepSeek's own speech API of kind, for a
// provider that has it and whose list isn't off.
func (p *Provider) deepSeekAudio(id, name, kind string) []catalog.Model {
	if p.ListsOff() || !p.DeepSeekOwnAudio() {
		return nil
	}
	return []catalog.Model{{ID: id, Name: name, Provider: p.ID, Serves: kind}}
}

// DeepSeekSpeech reports whether p's model (its local id) is one of
// DeepSeek's own speech APIs, here or at another magpie: the models
// Settings › Models › Speech's Automatic takes only when no other vendor's
// is there, since they came after the choice was made.
func (p *Provider) DeepSeekSpeech(model string) bool {
	own := p.OwnModelID(model)
	if p.IsRemoteMagpie() {
		own = own[strings.LastIndex(own, "/")+1:]
	} else if !p.DeepSeekOwnAudio() {
		return false
	}
	return own == DeepSeekTranscriber || own == DeepSeekSpeaker
}

// AudioModels are p's models made for /v1/audio/transcriptions and
// /v1/audio/speech (#8073), apart from chat models that take or give
// audio, by their local ids and names. A provider that is off keeps
// them, as Available does; a caller that offers them to be used leaves
// out what is off.
func (p *Provider) AudioModels() []catalog.Model {
	var available []catalog.Model
	if !p.ListsOff() {
		available = p.Available()
	}
	return p.AudioModelsWithAvailable(available)
}

// AudioModelsWithAvailable is AudioModels with p's Available already read,
// so the editor, which has its listing, doesn't build it twice. The
// user's own models go first, as gateway.FirstServing takes them, then
// the plugin's, the vendor's list and the preset's. A model is judged by
// the vendor's id a local one stands for, and listed by the local one.
func (p *Provider) AudioModelsWithAvailable(available []catalog.Model) []catalog.Model {
	var out []catalog.Model
	seen, names := map[string]bool{}, p.ModelNames()
	kindOf := p.modelKinds()
	add := func(m catalog.Model) {
		own := p.OwnModelID(m.ID)
		// what the user said of it first, by the id it is listed by
		// (ModelKind), then what its list or id says
		switch k := kindOf(p.ListedModelID(own)); {
		case k == KindSpeech || k == KindTranscription:
			m.Serves = k
		case k != "":
			return
		case p.IsPlugin() || m.Serves == "":
			// a plugin's word on what its model gives stands over its
			// id (PluginServing, #8663)
			m.Serves = p.servesOfKind(kindOf(own), own)
		}
		if m.Serves != catalog.ServesSpeech && m.Serves != catalog.ServesTranscription {
			return
		}
		m.ID = p.ListedModelID(own)
		if seen[m.ID] {
			return
		}
		seen[m.ID] = true
		if name := names[m.ID]; name != "" {
			m.Name = name
		} else if m.Name == "" || m.Name == own {
			m.Name = m.ID
		}
		out = append(out, m)
	}
	for _, id := range p.Models {
		add(catalog.Model{ID: id})
	}
	if p.ListsOff() {
		return out
	}
	// a plugin's chat list leaves out the models that give audio alone or
	// nothing (WorkBuddy's TTS and transcription, #7969), so its own list
	// is read too
	if p.IsPlugin() {
		for _, m := range p.Account.plugin.Models {
			add(catalog.Model{ID: m.ID, Name: m.Name})
		}
	}
	for _, m := range catalog.LiveServing(p.ID, "") {
		add(m)
	}
	for _, m := range available {
		add(m)
	}
	for _, kind := range []string{catalog.ServesTranscription, catalog.ServesSpeech} {
		for _, m := range p.PlanRetrieval(kind) {
			add(m)
		}
	}
	if p.TranscribesCodex() {
		add(catalog.Model{ID: CodexTranscriber, Name: "Dictation", Serves: catalog.ServesTranscription})
	}
	return out
}
