package catalog

import "testing"

// Chats, on models.dev's own rows (2026-12-24): a model that hears or
// speaks and answers in text is one to talk with, by whichever id a relay
// sells it; one that takes sound alone or gives it alone is not, nor one
// answering an API its id names, nor one models.dev doesn't list. Several
// providers list a model apart, and most of them decide.
func TestChats(t *testing.T) {
	writeCatalog(t, `{
	 "openai":{"id":"openai","models":{
	  "gpt-audio":{"id":"gpt-audio","modalities":{"input":["text","audio"],"output":["text","audio"]}},
	  "gpt-realtime-2":{"id":"gpt-realtime-2","modalities":{"input":["text","audio"],"output":["text","audio"]}},
	  "gpt-live-1":{"id":"gpt-live-1","modalities":{"input":["text","audio"],"output":["text","audio"]}},
	  "gpt-4o-transcribe":{"id":"gpt-4o-transcribe","modalities":{"input":["text","audio"],"output":["text"]}},
	  "gpt-6.3-sol":{"id":"gpt-6.3-sol","modalities":{"input":["text","image"],"output":["text"]}}}},
	 "alibaba":{"id":"alibaba","models":{
	  "qwen3.8-omni-flash":{"id":"qwen3.8-omni-flash","modalities":{"input":["text","image","audio","video"],"output":["text","audio"]}},
	  "qwen3-asr-flash":{"id":"qwen3-asr-flash","modalities":{"input":["audio"],"output":["text"]}}}},
	 "stepfun":{"id":"stepfun","models":{
	  "stepaudio-3-chat":{"id":"stepaudio-3-chat","modalities":{"input":["text","audio"],"output":["text"]}},
	  "says-nothing":{"id":"says-nothing"}}},
	 "xai":{"id":"xai","models":{
	  "mai-voice-2":{"id":"mai-voice-2","modalities":{"input":["text"],"output":["audio"]}},
	  "wizard-9":{"id":"wizard-9","modalities":{"input":["text"],"output":["audio"]}}}},
	 "relay-a":{"id":"relay-a","models":{"x/wizard-9":{"id":"x/wizard-9","modalities":{"input":["text"],"output":["audio"]}}}},
	 "relay-b":{"id":"relay-b","models":{"wizard-9":{"id":"wizard-9","modalities":{"input":["text"],"output":["text"]}}}}}`)
	for id, want := range map[string]bool{
		"gpt-audio":            true,
		"openai/gpt-audio":     true,
		"GPT-Audio":            true,
		"qwen3.8-omni-flash":   true,
		"qwen3-8-omni-flash":   true, // a relay's spelling
		"stepaudio-3-chat":     true,
		"gpt-6.3-sol":          true,
		"says-nothing":         true, // models.dev lists chat models
		"qwen3-asr-flash":      false,
		"mai-voice-2":          false,
		"wizard-9":             false, // two of three
		"gpt-4o-transcribe":    false,
		"gpt-realtime-2":       false,
		"gpt-live-1":           false,
		"cosyvoice-unknown":    false,
		"relay-voice-nobody-1": false,
		"":                     false,
	} {
		if got := Chats(id); got != want {
			t.Errorf("Chats(%q) = %v, want %v", id, got, want)
		}
	}
}

// A model as many providers list as one to talk with as not is one: a voice
// model's row among two is as likely to be the wrong one.
func TestChatsWhenProvidersAreEvenlySplit(t *testing.T) {
	writeCatalog(t, `{
	 "a":{"id":"a","models":{"wizard-9":{"id":"wizard-9","modalities":{"input":["text"],"output":["audio"]}}}},
	 "b":{"id":"b","models":{"wizard-9":{"id":"wizard-9","modalities":{"input":["text"],"output":["text"]}}}}}`)
	if !Chats("wizard-9") {
		t.Error("a model one of two providers gives as a voice is no model to talk with")
	}
}
