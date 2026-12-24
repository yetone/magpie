package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// What says a model is for the embeddings, rerank, speech or transcriptions
// API and no chat (ServesOnly), and what leaves it a chat model: a list
// that has it among the chats, unless its id says embeddings or rerank, and
// another magpie's id, which may be a group's name there (#10826). One the
// user marked Speech or Transcription still chats when models.dev, or the
// provider's own list, knows it as one to talk with.
func TestServesOnly(t *testing.T) {
	unservedHome(t, "deepseek-agents/deepseek-v4-pro")
	audioCatalog(t)
	relay := Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://relay.invalid/v1"}
	other := Provider{ID: "other", Name: "Other", Key: "k", Preset: RemoteMagpiePreset, Chat: "http://other.invalid/v1"}
	for _, p := range []Provider{relay, other} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "talker"}, {ID: "vendor/qwen3.8-omni-flash"}, {ID: "reader", Serves: catalog.ServesSpeech},
			{ID: "voice-9"}, {ID: "tts-drawer"}, {ID: "gpt-audio"}, {ID: "whisper-1"}, {ID: "gpt-4o-transcribe-2"},
			{ID: "house-omni", InputModalities: []string{"text", "audio"}, OutputModalities: []string{"text", "audio"}},
			{ID: "house-voice", InputModalities: []string{"text"}, OutputModalities: []string{"text"}},
			{ID: "house-ears", InputModalities: []string{"audio"}, OutputModalities: []string{"text"}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := SetModelID("relay/vendor/qwen3.8-omni-flash", "our-omni"); err != nil {
		t.Fatal(err)
	}
	for ref, kind := range map[string]string{"voice-9": KindSpeech, "tts-drawer": KindImage,
		"gpt-audio": KindSpeech, "our-omni": KindTranscription, "whisper-1": KindTranscription, "gpt-4o-transcribe-2": KindTranscription,
		"house-omni": KindSpeech, "house-voice": KindSpeech, "house-ears": KindTranscription} {
		if err := SetModelKind("relay/"+ref, kind); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		p      Provider
		model  string
		listed bool
		want   string
	}{
		{relay, "talker", true, ""},
		{relay, "talker", false, ""},
		{relay, "reader", false, catalog.ServesSpeech},
		{relay, "whisper-1", false, catalog.ServesTranscription},
		{relay, "bge-reranker-v2-m3", false, catalog.ServesRerank},
		{relay, "mimo-v2-tts", true, ""},
		{relay, "gpt-4o-transcribe", true, ""},
		{relay, "text-embedding-3-small", true, catalog.ServesEmbedding},
		{relay, "voice-9", true, catalog.ServesSpeech},
		{relay, "tts-drawer", false, ""}, // MakesOnly's
		// marked, and models.dev knows it chats, by its own id or the
		// one the user gave it here
		{relay, "gpt-audio", true, ""},
		{relay, "gpt-audio", false, ""},
		{relay, "our-omni", true, ""},
		{relay, "whisper-1", true, catalog.ServesTranscription},
		{relay, "gpt-4o-transcribe-2", true, catalog.ServesTranscription},
		// marked, and the relay's own list says what it takes and gives;
		// text both ways alone, which some give every model, says nothing
		{relay, "house-omni", true, ""},
		{relay, "house-voice", true, catalog.ServesSpeech},
		{relay, "house-ears", true, catalog.ServesTranscription},
		{other, "reader", false, catalog.ServesSpeech},
		{other, "tts-1", false, ""},
		{other, "embed-all", true, ""},
	} {
		if got := ServesOnly(c.p, c.model, c.listed); got != c.want {
			t.Errorf("ServesOnly(%s, %s, listed %v) = %q, want %q", c.p.ID, c.model, c.listed, got, c.want)
		}
	}
}

// audioCatalog has models.dev list gpt-audio and an Omni model, which hear,
// speak and chat, and whisper-1, which only transcribes.
func audioCatalog(t *testing.T) {
	t.Helper()
	body := `{"openai":{"id":"openai","models":{
	 "gpt-audio":{"id":"gpt-audio","modalities":{"input":["text","audio"],"output":["text","audio"]}},
	 "whisper-1":{"id":"whisper-1","modalities":{"input":["audio"],"output":["text"]}},
	 "gpt-4o-transcribe-2":{"id":"gpt-4o-transcribe-2","modalities":{"input":["text","audio"],"output":["text"]}}}},
	 "alibaba":{"id":"alibaba","models":{
	 "qwen3.8-omni-flash":{"id":"qwen3.8-omni-flash","modalities":{"input":["text","audio"],"output":["text","audio"]}}}}}`
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}
