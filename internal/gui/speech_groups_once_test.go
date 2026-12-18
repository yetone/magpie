package gui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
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
