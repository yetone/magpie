package gui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// manyRelays saves n relays that each list the same chat models and one
// text-to-speech model, as a user with many relays of one vendor's
// models has: magpie finds a group for each model they share, and the
// group of the speech model serves Settings › Models › Speech.
func manyRelays(t testing.TB, n, chat int) {
	var models []string
	for m := range chat {
		models = append(models, fmt.Sprintf("model-%d", m))
	}
	for i := range n {
		id := fmt.Sprintf("relay%d", i)
		if err := provider.Save(provider.Provider{ID: id, Name: fmt.Sprintf("Relay %d", i), Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(id, "http://127.0.0.1:1/v1", []catalog.Model{{ID: "tts-1", Serves: catalog.ServesSpeech}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "voices", Name: "Voices", Members: []string{"relay0/tts-1", "relay1/tts-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "chat", Name: "Chat", Members: []string{"relay0/model-0", "relay1/model-0"}}); err != nil {
		t.Fatal(err)
	}
}

// chen on Discord (12-18): the Routing savings panel's Hide said so
// seconds late. Its write answers with settingsState, and Settings ›
// Models › Speech's choices (audioRefs) judged each routing group with
// gateway.AudioGroup, which went through every provider's models again
// for each group: with 30 relays of 200 models and the groups magpie
// finds among them, that was ~70% of the 4 to 5 seconds. They are now
// gone through once a kind, and the choices are what they were.
//
// Counted, not timed (gateway.ServingLists): a bar on the time fails on a
// loaded machine. BenchmarkSettingsStateManyGroups times it.
func TestSpeechChoicesListServingOnce(t *testing.T) {
	sandboxHome(t)
	manyRelays(t, 8, 30)
	defer provider.Hold()()
	defer filememo.Hold()()
	groups := len(provider.Groups())
	if groups < 30 {
		t.Fatalf("%d groups: the fixture should have magpie find one a shared model", groups)
	}
	for _, kind := range []string{catalog.ServesSpeech, catalog.ServesTranscription} {
		before := gateway.ServingLists()
		refs := audioRefs(kind, "")
		n := gateway.ServingLists() - before
		t.Logf("%s: %d groups, every provider's models gone through %d times", kind, groups, n)
		if n > 2 {
			t.Errorf("%s: every provider's models gone through %d times for %d groups: once a group, not once", kind, n, groups)
		}
		var ids []string
		for _, r := range refs {
			ids = append(ids, r.ID)
		}
		voices, chat := slices.Contains(ids, "group/voices"), slices.Contains(ids, "group/chat")
		if kind == catalog.ServesSpeech && (!voices || chat || !slices.Contains(ids, "relay0/tts-1")) {
			t.Errorf("speech's choices %v: want relay0/tts-1 and group/voices, not group/chat", ids)
		}
		if kind == catalog.ServesTranscription && (voices || chat) {
			t.Errorf("transcription's choices %v: no group serves it", ids)
		}
	}
}

// BenchmarkSettingsStateManyGroups is a settings write's answer with 30
// relays of 200 models. On mote (M5 Pro, 18 cores, load 100 to 170 from
// other suites), 12-18: 3.10s an answer with audioRefs listing what serves
// each API once a group, 0.75s to 1.20s with it listed once a kind.
func BenchmarkSettingsStateManyGroups(b *testing.B) {
	h := b.TempDir()
	b.Setenv("HOME", h)
	b.Setenv("USERPROFILE", h)
	b.Setenv("XDG_CONFIG_HOME", h+"/.config")
	b.Setenv("XDG_CACHE_HOME", h+"/.cache")
	manyRelays(b, 30, 200)
	defer provider.Hold()()
	defer filememo.Hold()()
	for b.Loop() {
		// as a write leaves it: the catalog built again
		provider.Changed()
		settingsState()
	}
}

// TestSettingsStateScansServingOncePerKind checks that settingsState scans
// serving audio models once per kind (transcription + speech = 2, not 4+ for
// FirstServing + AudioMissing + audioRefs), lists drawing groups via
// GroupDrawsIn without dropping groups whose image model is off the chat list,
// and observes a freshly saved settings.json (theme + ModelSameAs) inside the
// same provider.Hold.
func TestSettingsStateScansServingOncePerKind(t *testing.T) {
	sandboxHome(t)
	manyRelays(t, 6, 20)
	if err := catalog.SaveLive("relay0", "http://127.0.0.1:1/v1", []catalog.Model{
		{ID: "tts-1", Serves: catalog.ServesSpeech},
		{ID: "gpt-image-2", Draws: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "drawers", Name: "Drawers", Members: []string{"relay0/gpt-image-2"}}); err != nil {
		t.Fatal(err)
	}
	defer provider.Hold()()
	defer filememo.Hold()()

	// Warm heldSettings before a save so we also verify Forget invalidates it.
	_ = settingsState()

	s := settings.Load()
	s.Theme = "dark"
	s.TextToSpeech = "group/voices"
	s.ModelSameAs = map[string]string{"relay0/model-0": "claude-sonnet-4-6"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}

	before := gateway.ServingLists()
	st := settingsState()
	gotScans := gateway.ServingLists() - before
	if gotScans != 2 {
		t.Fatalf("settingsState scanned serving models %d times, want 2 (once for STT, once for TTS)", gotScans)
	}
	if st.Theme != "dark" {
		t.Fatalf("Theme = %q, want dark", st.Theme)
	}
	if st.TextToSpeechAuto != "relay0/tts-1" || st.TextToSpeechMissing != "" {
		t.Fatalf("TextToSpeech auto=%q missing=%q, want relay0/tts-1 and empty", st.TextToSpeechAuto, st.TextToSpeechMissing)
	}
	if !slices.ContainsFunc(st.TextToSpeechModels, func(m modelRef) bool { return m.ID == "group/voices" }) {
		t.Fatalf("TextToSpeechModels missing group/voices: %+v", st.TextToSpeechModels)
	}
	if slices.ContainsFunc(st.TextToSpeechModels, func(m modelRef) bool { return m.ID == "group/chat" }) {
		t.Fatalf("TextToSpeechModels unexpectedly contains group/chat: %+v", st.TextToSpeechModels)
	}
	if !slices.ContainsFunc(st.ImageGenModels, func(m modelRef) bool { return m.ID == "group/drawers" }) {
		t.Fatalf("ImageGenModels missing group/drawers: %+v", st.ImageGenModels)
	}
	if slices.ContainsFunc(st.ImageGenModels, func(m modelRef) bool { return m.ID == "group/chat" }) {
		t.Fatalf("ImageGenModels unexpectedly contains group/chat: %+v", st.ImageGenModels)
	}
	if same, ok := catalog.UserSame("model-0"); !ok || same != "claude-sonnet-4-6" {
		t.Fatalf("catalog.UserSame(model-0) = (%q, %v), want (claude-sonnet-4-6, true)", same, ok)
	}
}

// BenchmarkSettingsStateAfterSave measures POST /api/settings (saving a theme
// change, leaving settings.json unsettled, followed by settingsState) with 30
// relays of 200 models.
func BenchmarkSettingsStateAfterSave(b *testing.B) {
	h := b.TempDir()
	b.Setenv("HOME", h)
	b.Setenv("USERPROFILE", h)
	b.Setenv("XDG_CONFIG_HOME", h+"/.config")
	b.Setenv("XDG_CACHE_HOME", h+"/.cache")
	manyRelays(b, 30, 200)
	{
		h1, h2 := provider.Hold(), filememo.Hold()
		_ = settingsState()
		h2()
		h1()
	}
	b.ResetTimer()
	i := 0
	for b.Loop() {
		h1, h2 := provider.Hold(), filememo.Hold()
		s := settings.Load()
		if i%2 == 0 {
			s.Theme = "dark"
		} else {
			s.Theme = "light"
		}
		i++
		if err := settings.Save(s); err != nil {
			b.Fatal(err)
		}
		_ = settingsState()
		h2()
		h1()
	}
}
