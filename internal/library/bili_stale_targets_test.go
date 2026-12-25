package library

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const biliStaleFile = `{
  "providers": {
    "magpie": { "baseUrl": "http://127.0.0.1:4567/v1", "api": "openai", "credentialRef": "magpie",
      "models": { "kept/model": {}, "off/model": { "contextWindow": 64000 }, "unpicked/model": {} } },
    "claude": { "baseUrl": "https://api.anthropic.com/v1", "api": "anthropic", "models": { "claude-haiku": {} } }
  },
  "compress": { "externalSummary": { "enabled": false,
    "targets": ["magpie/off/model", "magpie/kept/model", "magpie/unpicked/model", "gone/model", "magpie/undeclared/model", "claude/claude-haiku"] } }
}`

// biliOnlyKept has the gateway know kept/model and undeclared/model alone.
func biliOnlyKept(t *testing.T) {
	t.Helper()
	was := biliModelGone
	biliModelGone = func(m string) bool { return m != "kept/model" && m != "undeclared/model" }
	t.Cleanup(func() { biliModelGone = was })
}

// TestBiliStaleTargetsDroppedOnSwitchOn (#11221): targets left from a
// provider since switched off, a model no longer picked, or a recipe or
// model the file lost are named on read and taken out when the summary is
// switched on. No other save takes any, so the picked models survive an
// off/on cycle of their provider, and magpie's model entries stay, with a
// window set there.
func TestBiliStaleTargetsDroppedOnSwitchOn(t *testing.T) {
	h, _ := biliSandbox(t, "4567")
	write(t, biliCfgPath(h), biliStaleFile)
	biliOnlyKept(t)

	stale := []string{"magpie/off/model", "magpie/unpicked/model", "gone/model", "magpie/undeclared/model"}
	s := biliMust[*BiliSettings](t)(ReadBiliSettings())
	if !slices.Equal(s.StaleTargets, stale) {
		t.Fatalf("stale on read: %v, want %v", s.StaleTargets, stale)
	}
	off, on := false, true
	for name, c := range map[string]BiliChange{"switching off": {Summary: &off}, "another setting": {Nudge: &on}} {
		s = biliMust[*BiliSettings](t)(SetBiliSettings(c))
		if len(s.Targets) != 6 || len(s.DroppedTargets) != 0 {
			t.Fatalf("%s took targets out: %v %v", name, s.Targets, s.DroppedTargets)
		}
	}
	s = biliMust[*BiliSettings](t)(SetBiliSettings(BiliChange{Summary: &on}))
	if want := []string{"magpie/kept/model", "claude/claude-haiku"}; !slices.Equal(s.Targets, want) {
		t.Fatalf("targets after switch on: %v, want %v", s.Targets, want)
	}
	if !slices.Equal(s.DroppedTargets, stale) || len(s.StaleTargets) != 0 || !s.Summary {
		t.Fatalf("dropped %v, still stale %v, on %v", s.DroppedTargets, s.StaleTargets, s.Summary)
	}
	r := biliJSON(t, biliCfgPath(h))
	if n := r.Get(`providers.magpie.models.off\/model.contextWindow`).Int(); n != 64000 {
		t.Errorf("the window set on a dropped model is %d, want 64000", n)
	}
}

// Picking another model while the summary is on takes the stale ones out
// too, the picked one first; asking for the summary again does as well
// (the tab's Remove). With nothing left it is refused, and the file is as
// it was.
func TestBiliStaleTargetsDroppedOnPick(t *testing.T) {
	h, _ := biliSandbox(t, "4567")
	biliOnlyKept(t)
	on := true
	pick := "claude/claude-haiku"
	write(t, biliCfgPath(h), biliStaleFile)
	s := biliMust[*BiliSettings](t)(SetBiliSettings(BiliChange{Summary: &on, Target: &pick}))
	if want := []string{pick, "magpie/kept/model"}; !slices.Equal(s.Targets, want) {
		t.Fatalf("targets after the pick: %v, want %v", s.Targets, want)
	}

	lost := `{"providers":{"magpie":{"baseUrl":"http://127.0.0.1:4567/v1","api":"openai","credentialRef":"magpie","models":{"off/model":{}}}},
		"compress":{"externalSummary":{"enabled":false,"targets":["magpie/off/model"]}}}`
	write(t, biliCfgPath(h), lost)
	if _, err := SetBiliSettings(BiliChange{Summary: &on}); err == nil {
		t.Error("summary switched on with only stale targets")
	}
	if got := read(t, biliCfgPath(h)); got != lost {
		t.Errorf("a refused switch changed the file: %s", got)
	}
}

// A provider of the user's own named magpie is no gateway's: its targets
// are judged by the file alone, as any other recipe's.
func TestBiliStaleTargetsOwnMagpie(t *testing.T) {
	h, _ := biliSandbox(t, "4567")
	write(t, biliCfgPath(h), `{"providers":{"magpie":{"baseUrl":"https://example.com/v1","api":"openai","models":{"mine":{}}}},
		"compress":{"externalSummary":{"enabled":true,"targets":["magpie/mine","magpie/lost"]}}}`)
	was := biliModelGone
	biliModelGone = func(string) bool { return true }
	t.Cleanup(func() { biliModelGone = was })
	s := biliMust[*BiliSettings](t)(ReadBiliSettings())
	if want := []string{"magpie/lost"}; !slices.Equal(s.StaleTargets, want) {
		t.Fatalf("stale: %v, want %v", s.StaleTargets, want)
	}
}

// biliModelGone says gone only of what the user took away: a provider
// removed or switched off, a model switched off, or a group with neither
// itself nor its model left. What can't be told isn't gone.
func TestBiliModelGone(t *testing.T) {
	sandbox(t)
	if biliModelGone("nobody/model") {
		t.Error("gone with nothing served at all")
	}
	save := func(p provider.Provider) {
		t.Helper()
		p.Chat, p.Models = "http://127.0.0.1:1/v1", []string{"alpha-1", "beta-2"}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	save(provider.Provider{ID: "one", Name: "One", Key: "k1"})
	save(provider.Provider{ID: "two", Name: "Two", Key: "k2"})
	save(provider.Provider{ID: "bare", Name: "Bare"})
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: []string{"one/alpha-1", "two/alpha-1"}}); err != nil {
		t.Fatal(err)
	}
	check := func(when, model string, want bool) {
		t.Helper()
		if got := biliModelGone(model); got != want {
			t.Errorf("%s: %s gone = %v, want %v", when, model, got, want)
		}
	}
	for model, want := range map[string]bool{
		"one/alpha-1": false, "two/beta-2": false, "one/never-listed": false, "bare/alpha-1": false,
		"group/mine": false, "alpha-1": false, "nobody/alpha-1": true, "group/nobody": true, "group/auto-nothing-9": true,
	} {
		check("at first", model, want)
	}
	if err := provider.SetDisabledModels([]string{"one/beta-2"}); err != nil {
		t.Fatal(err)
	}
	check("switched off", "one/beta-2", true)
	check("the other provider's", "two/beta-2", false)
	if err := provider.SetOff("two", true); err != nil {
		t.Fatal(err)
	}
	check("provider off", "two/alpha-1", true)
	check("provider on", "one/alpha-1", false)
	if err := provider.SetOff("two", false); err != nil {
		t.Fatal(err)
	}
	check("provider on again", "two/alpha-1", false)
	if err := provider.DeleteGroup("mine"); err != nil {
		t.Fatal(err)
	}
	check("group removed", "group/mine", true)
	if err := provider.Delete("two"); err != nil {
		t.Fatal(err)
	}
	check("provider removed", "two/alpha-1", true)
}
