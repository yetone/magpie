package gui

import (
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Settings › Models › Speech (Hank on Discord) lists each API's models
// apart, in the order Automatic takes them, with a routing group that has
// such a member; a disabled model is left out; a pick magpie can't find
// any more is said missing, with Automatic's named.
func TestSpeechModelsListed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "a", Name: "A", Chat: "https://a.example/v1", Key: "k", Models: []string{"chat-1", "tts-1", "whisper-1"}},
		{ID: "volc", Name: "Volc", Chat: "https://volc.example/v1", Key: "k", Models: []string{"doubao-seed-asr-2.0", "doubao-seed-tts-2.0"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	// the vendor's ids say neither: the user marks them, as Hank would
	if err := provider.SetModelKind("volc/doubao-seed-asr-2.0", provider.KindTranscription); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelKind("volc/doubao-seed-tts-2.0", provider.KindSpeech); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "voices", Name: "Voices", Members: []string{"volc/doubao-seed-tts-2.0"}}); err != nil {
		t.Fatal(err)
	}
	ids := func(ms []modelRef) (out []string) {
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return
	}
	s := settingsState()
	if got := ids(s.SpeechToTextModels); !slices.Equal(got, []string{"a/whisper-1", "volc/doubao-seed-asr-2.0"}) {
		t.Fatalf("speech to text lists %v", got)
	}
	if got := ids(s.TextToSpeechModels); !slices.Equal(got, []string{"a/tts-1", "volc/doubao-seed-tts-2.0", "group/voices"}) {
		t.Fatalf("text to speech lists %v", got)
	}
	if s.SpeechToTextAuto != "a/whisper-1" || s.TextToSpeechAuto != "a/tts-1" || s.SpeechToTextMissing != "" || s.TextToSpeechMissing != "" {
		t.Fatalf("automatic %q %q, missing %q %q", s.SpeechToTextAuto, s.TextToSpeechAuto, s.SpeechToTextMissing, s.TextToSpeechMissing)
	}
	if m := s.TextToSpeechModels[1]; m.Provider != "volc" || m.PName != "Volc" {
		t.Fatalf("named %+v", m)
	}

	st := settings.Load()
	st.SpeechToText, st.TextToSpeech = "volc/doubao-seed-asr-2.0", "volc/doubao-seed-tts-2.0"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetDisabledModels([]string{"volc/doubao-seed-asr-2.0"}); err != nil {
		t.Fatal(err)
	}
	s = settingsState()
	if got := ids(s.SpeechToTextModels); !slices.Equal(got, []string{"a/whisper-1"}) {
		t.Fatalf("a disabled model is listed: %v", got)
	}
	if s.SpeechToTextMissing != "volc/doubao-seed-asr-2.0" || s.SpeechToTextAuto != "a/whisper-1" || s.TextToSpeechMissing != "" {
		t.Fatalf("missing %q (automatic %q), text to speech's %q", s.SpeechToTextMissing, s.SpeechToTextAuto, s.TextToSpeechMissing)
	}
}
