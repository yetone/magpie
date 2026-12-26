package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// Inside a request the settings are read in place, one copy for the
// request: ModelKind, Reasonless, apiSet, the user's ids and same-as each
// copied all ~330 fields twice a look, a sixth of a Providers poll's CPU
// with 40 relays (21.5 ms a poll, now 17.1). What they read is what the
// request holds: heldSettings gives the same one, so a caller that changes
// them takes its own copy first.
func TestHeldSettingsReadInPlace(t *testing.T) {
	effortHome(t)
	s := settings.Load()
	s.ModelReasonless = map[string]bool{"a/m": true}
	s.ModelKinds = map[string]string{"a/n": KindSpeech}
	s.ModelAPIs = map[string]string{"a/m": string(Responses)}
	s.ModelIDs = map[string]string{"a/m": "mine"}
	s.ModelSameAs = map[string]string{"a/m": "gpt-5"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	Changed()
	if heldSettingsRef() != nil {
		t.Fatal("outside a request the settings are held")
	}
	release := Hold()
	defer release()
	ref := heldSettingsRef()
	if ref == nil || heldSettingsRef() != ref {
		t.Fatal("a request's settings are copied again for each look")
	}
	if heldSettings() != ref || HeldSettings() != ref {
		t.Fatal("a request's settings are copied for heldSettings")
	}
	mine := *heldSettings()
	mine.ModelIDs = nil
	mine.Theme = "changed by a caller"
	if ref.ModelIDs["a/m"] != "mine" || ref.Theme == mine.Theme {
		t.Fatal("a caller's copy changed what the request holds")
	}
	p := Provider{ID: "a", Chat: "https://relay.test/v1"}
	if !Reasonless("a", "m") || Reasonless("a", "n") {
		t.Fatal("Reasonless doesn't read the held settings")
	}
	if p.ModelKind("n") != KindSpeech || p.ModelKind("m") != "" {
		t.Fatal("ModelKind doesn't read the held settings")
	}
	if got, ok := p.apiSet("m"); !ok || got != Responses {
		t.Fatalf("apiSet read %q", got)
	}
	if sharedModelIDs()["a/m"] != "mine" {
		t.Fatal("the user's ids aren't the held ones")
	}
	got, ok := catalog.UserSame("m")
	want, wok := settings.SameAsBareIn(ref.ModelSameAs, "m")
	if got != want || ok != wok {
		t.Fatalf("same-as read %q %v, the held one %q %v", got, ok, want, wok)
	}
}
