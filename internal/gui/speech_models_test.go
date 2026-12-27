package gui

import (
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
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

// A model OpenAI stops serving has its last day in its row's state: the
// one picked, before and after, named still once OpenAI's list leaves it
// out; Automatic's only while nothing takes over; Images' pick too.
func TestSpeechRowsSayTheLastDay(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	save := func(p provider.Provider) {
		t.Helper()
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	pick := func(stt, tts, img string) {
		t.Helper()
		st := settings.Load()
		st.SpeechToText, st.TextToSpeech, st.ImageGen = stt, tts, img
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
	}
	on := func(day string) {
		t.Helper()
		at, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(provider.EndClockForTest(func() time.Time { return at }))
	}
	want := func(when string, stt, tts, img *gateway.Ending) settingsJSON {
		t.Helper()
		s := settingsState()
		for _, r := range []struct {
			row       string
			got, want *gateway.Ending
		}{{"speech to text", s.SpeechToTextEnds, stt}, {"text to speech", s.TextToSpeechEnds, tts}, {"images", s.ImageGenEnds, img}} {
			if !reflect.DeepEqual(r.got, r.want) {
				t.Fatalf("%s: %s says %+v, want %+v", when, r.row, r.got, r.want)
			}
		}
		return s
	}
	oa := provider.Provider{ID: "oa", Name: "My OpenAI", Chat: "https://api.openai.com/v1", Key: "k", Models: []string{"tts-1", "whisper-1", "gpt-image-2"}}
	save(oa)
	on("2026-12-23")
	pick("", "", "")
	want("automatic, OpenAI alone", &gateway.Ending{Model: "whisper-1", Day: "2027-02-26"}, &gateway.Ending{Model: "tts-1", Day: "2027-01-06"}, nil)
	pick("oa/whisper-1", "oa/tts-1", "oa/gpt-image-2")
	want("picked", &gateway.Ending{Model: "whisper-1", Day: "2027-02-26"}, &gateway.Ending{Model: "tts-1", Day: "2027-01-06"}, &gateway.Ending{Model: "gpt-image-2", Day: "2027-02-10"})
	pick("off", "off", "off")
	want("off", nil, nil, nil)

	// another vendor takes over that day: Automatic has nothing to say
	save(provider.Provider{ID: "b", Name: "B", Chat: "https://b.example/v1", Key: "k", Models: []string{"voxtral-tts", "whisper-1"}})
	pick("", "", "")
	want("automatic, another vendor too", nil, nil, nil)
	// nor is a relay's, or Azure's, model of the same name dated
	pick("b/whisper-1", "", "")
	want("a relay's", nil, nil, nil)

	// ended, and gone from OpenAI's list: still the pick, by its name
	oa.Models = []string{"gpt-6"}
	save(oa)
	pick("oa/whisper-1", "oa/tts-1", "")
	on("2027-02-26")
	s := want("ended", &gateway.Ending{Model: "whisper-1", Day: "2027-02-26", Past: true}, &gateway.Ending{Model: "tts-1", Day: "2027-01-06", Past: true}, nil)
	if s.TextToSpeechMissing != "" || !slices.ContainsFunc(s.TextToSpeechModels, func(m modelRef) bool {
		return m.ID == "oa/tts-1" && m.PName == "My OpenAI"
	}) {
		t.Fatalf("missing %q, listed %+v", s.TextToSpeechMissing, s.TextToSpeechModels)
	}
	// the row says to pick another one while Automatic has one, else to add
	// a provider (visionpref.js), as a request that fails is answered
	if s.SpeechToTextAuto != "b/whisper-1" || s.TextToSpeechAuto != "b/voxtral-tts" {
		t.Fatalf("automatic hears with %q and speaks with %q, want B's", s.SpeechToTextAuto, s.TextToSpeechAuto)
	}
	if err := provider.Delete("b"); err != nil {
		t.Fatal(err)
	}
	if s := settingsState(); s.SpeechToTextAuto != "" || s.TextToSpeechAuto != "" {
		t.Fatalf("automatic hears with %q and speaks with %q, want nothing", s.SpeechToTextAuto, s.TextToSpeechAuto)
	}
	// and with nothing else to read aloud with, Automatic's row says why
	pick("", "", "")
	want("nothing left", nil, &gateway.Ending{Day: "2027-01-06", Past: true}, nil)
}

// DeepSeek's own speech APIs are in the rows' lists under their own names
// (#6589), and OpenAI's last day says to pick one there rather than to add
// a provider, for as long as Automatic doesn't take them by itself.
func TestSpeechRowsOfferDeepSeek(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"deepseek-v4-flash"}},
		{ID: "oa", Name: "My OpenAI", Chat: "https://api.openai.com/v1", Key: "k", Models: []string{"tts-1", "whisper-1"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		day        string
		auto, hear string
		speaks     gateway.Ending
		hears      gateway.Ending
	}{
		{"2026-12-28", "oa/tts-1", "oa/whisper-1", gateway.Ending{Model: "tts-1", Day: "2027-01-06", Other: true}, gateway.Ending{Model: "whisper-1", Day: "2027-02-26", Other: true}},
		{"2027-01-06", "", "oa/whisper-1", gateway.Ending{Day: "2027-01-06", Past: true, Other: true}, gateway.Ending{Model: "whisper-1", Day: "2027-02-26", Other: true}},
	} {
		at, err := time.Parse(time.DateOnly, c.day)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(provider.EndClockForTest(func() time.Time { return at }))
		s := settingsState()
		if s.TextToSpeechAuto != c.auto || s.SpeechToTextAuto != c.hear {
			t.Errorf("%s: automatic speaks with %q and hears with %q", c.day, s.TextToSpeechAuto, s.SpeechToTextAuto)
		}
		if s.TextToSpeechEnds == nil || *s.TextToSpeechEnds != c.speaks || s.SpeechToTextEnds == nil || *s.SpeechToTextEnds != c.hears {
			t.Errorf("%s: the rows say %+v and %+v", c.day, s.TextToSpeechEnds, s.SpeechToTextEnds)
		}
		for _, row := range []struct {
			ms       []modelRef
			id, name string
		}{{s.TextToSpeechModels, "deepseek/deepseek-tts", "DeepSeek TTS"}, {s.SpeechToTextModels, "deepseek/deepseek-transcribe", "DeepSeek ASR"}} {
			if !slices.ContainsFunc(row.ms, func(m modelRef) bool { return m.ID == row.id && m.Name == row.name && m.PName == "DeepSeek" }) {
				t.Errorf("%s: %s isn't listed: %+v", c.day, row.id, row.ms)
			}
		}
	}
}
