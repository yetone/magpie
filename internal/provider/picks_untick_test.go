package provider

import (
	"slices"
	"testing"
)

// goPickedBeforeZenFree stores the OpenCode Go key provider "go" as one
// whose user picked every model Go listed before 12-02, when its list
// had none of Zen's free models (d332fd416b): those picks, and that list
// kept as the one they were picked from. It answers Go's own models and
// the Zen free ones listed beside them since.
func goPickedBeforeZenFree(t *testing.T) (own, zen []string) {
	t.Helper()
	autolistHome(t)
	modelsDevZenFree(t)
	goKey := Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}
	goListed(t, "go", OpenCodeGoChat)
	for _, id := range availableIDs(goKey) {
		if goKey.ZenFreeOnGo(id) {
			zen = append(zen, id)
		} else {
			own = append(own, id)
		}
	}
	if len(zen) == 0 || len(own) == 0 {
		t.Fatalf("Go's own %v, Zen's free %v", own, zen)
	}
	goKey.Models, goKey.PickedFrom = own, own
	if err := store(file{Providers: []Provider{goKey}}); err != nil {
		t.Fatal(err)
	}
	return own, zen
}

func storedGo(t *testing.T) Provider {
	t.Helper()
	p, ok := find(All(), "go")
	if !ok {
		t.Fatal("go isn't stored")
	}
	return p
}

// Alex on Discord: "opencode go作为供应商时，没法取消选择免费模型". A Go key
// whose user picked every model Go listed is served the Zen free models
// listed beside them since 12-02 (withNewlyListed), and the editor shows
// them ticked. Unticking them all left the picks as saved, so the list
// they were picked from was kept, they were new again, and back on every
// Save. A pick made now (SetModels, and the editor's, TUI's and CLI's
// SavePicks) is made from the list as it is: what it leaves out stays out.
// A Save of the same picks for anything else serves them as before.
func TestUntickedListedSinceStaysOut(t *testing.T) {
	own, zen := goPickedBeforeZenFree(t)
	p := storedGo(t)
	for _, id := range zen {
		if !slices.Contains(p.Picks(), id) {
			t.Fatalf("%s, listed since every model was picked, isn't among the editor's picks: %v", id, p.Picks())
		}
	}

	// another setting saved: the picks and the list they came from stay
	p.Proxy = "direct"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if got := modelIDs(ptrTo(storedGo(t)).Exposed()); !slices.Contains(got, zen[0]) {
		t.Fatalf("a Save for the proxy dropped %s, listed since: %v", zen[0], got)
	}

	// every Zen free model unticked
	if err := SetModels("go", own); err != nil {
		t.Fatal(err)
	}
	got := modelIDs(ptrTo(storedGo(t)).Exposed())
	for _, id := range zen {
		if slices.Contains(got, id) {
			t.Errorf("%s unticked, still served: %v", id, got)
		}
	}
	for _, id := range own {
		if !slices.Contains(got, id) {
			t.Errorf("Go's %s, picked, isn't served: %v", id, got)
		}
	}
	if p := storedGo(t); !slices.Equal(p.Picks(), p.Models) {
		t.Errorf("the editor's picks %v, saved %v", p.Picks(), p.Models)
	}
	// and a Save of those picks for anything else keeps them out
	p = storedGo(t)
	p.Proxy = ""
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if got := modelIDs(ptrTo(storedGo(t)).Exposed()); slices.Contains(got, zen[0]) {
		t.Errorf("%s back after a Save for the proxy: %v", zen[0], got)
	}

	// one ticked again is served
	if err := SetModels("go", append(slices.Clone(own), zen[0])); err != nil {
		t.Fatal(err)
	}
	if got := modelIDs(ptrTo(storedGo(t)).Exposed()); !slices.Contains(got, zen[0]) || slices.Contains(got, zen[len(zen)-1]) {
		t.Errorf("%s ticked again: %v", zen[0], got)
	}

	// the TUI's last toggle, the CLI's models= of the picks saved
	goPickedBeforeZenFree(t)
	p = storedGo(t)
	p.Models = own
	if err := SavePicks(p); err != nil {
		t.Fatal(err)
	}
	if got := modelIDs(ptrTo(storedGo(t)).Exposed()); slices.Contains(got, zen[0]) {
		t.Errorf("%s unticked by SavePicks, still served: %v", zen[0], got)
	}
}
