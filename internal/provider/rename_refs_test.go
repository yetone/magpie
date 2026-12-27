package provider

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// renamesTold swaps the OnRename hooks for one that records what it is
// told, for the test.
func renamesTold(t *testing.T) *[][2]string {
	t.Helper()
	old := renameHooks
	var told [][2]string
	renameHooks = []func(from, to string) error{func(from, to string) error {
		told = append(told, [2]string{from, to})
		return nil
	}}
	t.Cleanup(func() { renameHooks = old })
	return &told
}

// pickedOnRelay4 points every setting that picks or lists a provider by
// its id at relay4, beside picks of another provider's that stay.
func pickedOnRelay4(s *settings.Settings) {
	for _, p := range []*string{
		&s.Vision, &s.Translate, &s.ImageGen, &s.VideoGen, &s.SpeechToText, &s.TextToSpeech, &s.RedactRouteTo,
		&s.CodexTitles, &s.CodexDescriptions, &s.CodexPredictions, &s.CodexSuggestions, &s.CodexSmallModel,
		&s.CodexAutoReview, &s.CodexImages, &s.CodexSubagentModel, &s.CodexCompactModel,
		&s.AgySubagentModel, &s.DesktopSubagentModel, &s.DshCompactModel,
		&s.GroupDraft,
	} {
		*p = "relay4/m1"
	}
	s.CodexTitles = "magpie/relay4/m1"
	s.Searcher = "relay4"
	s.SearcherThen = []string{"relay4/m2", "other/m1"}
	s.DisabledModels = []string{"relay4/m1", "Relay4/*", "*relay4*", "other/m1"}
	s.TrayUsages = []string{"relay4", "relay4|me@example.com", "other|x"}
	s.TrayUsage = "relay4"
	s.UsageCardsHidden = []string{"relay4|plan", "relay4|me@example.com|balance"}
	s.UsageWindowsHidden = []string{"relay4|Claude & GPT"}
	s.UsageOrder = []string{"other", "relay4"}
	s.PanelUsageHidden = []string{"relay4"}
	s.TrayWindows = map[string][]string{"relay4": {"5h"}, "other": {"7d"}}
	s.AgentContexts = map[string]map[string]int{"codex": {"relay4/m1": 100000, "relay4/*": 200000, "group/fast": 50000, "*": 300000}}
	s.UsageBound = map[string]string{"relay4": "other", "quota-src": "relay4"}
	s.UsageCleared = []settings.UsageClear{{Provider: "relay4", Model: "m1", At: 1}, {Provider: "other", At: 2}}
	s.TranslateSkills = map[string]string{"relay4": settings.SkillsTranslated, "other": settings.SkillsAsWritten}
	s.RelayCheckins = map[string]bool{"relay4": true, "other": true}
	s.CheckinAtOf = map[string]string{"relay:relay4": "08:30", "relay:other": "09:00", "trae": "10:00"}
	s.ClockZones = map[string]string{"checkinAtOf/relay:relay4": "Asia/Shanghai", "checkinAtOf/trae": "UTC"}
	s.ProviderGroups = []settings.ProviderGroup{{ID: "g1", Name: "Relays", Members: []string{"other", "relay4"}, Folded: true},
		{ID: "g2", Name: "Rule", Match: "relay", Out: []string{"relay4", "x"}}}
}

// wantOnRelay5 checks every setting pickedOnRelay4 wrote names relay5 now,
// and the other provider's are as they were.
func wantOnRelay5(t *testing.T, s settings.Settings) {
	t.Helper()
	for name, got := range map[string]string{
		"Vision": s.Vision, "Translate": s.Translate, "ImageGen": s.ImageGen, "VideoGen": s.VideoGen,
		"SpeechToText": s.SpeechToText, "TextToSpeech": s.TextToSpeech,
		"RedactRouteTo": s.RedactRouteTo, "CodexDescriptions": s.CodexDescriptions,
		"CodexPredictions": s.CodexPredictions, "CodexSuggestions": s.CodexSuggestions, "CodexSmallModel": s.CodexSmallModel,
		"CodexAutoReview": s.CodexAutoReview, "CodexImages": s.CodexImages, "CodexSubagentModel": s.CodexSubagentModel,
		"CodexCompactModel": s.CodexCompactModel, "AgySubagentModel": s.AgySubagentModel,
		"DesktopSubagentModel": s.DesktopSubagentModel, "DshCompactModel": s.DshCompactModel,
		"GroupDraft": s.GroupDraft,
	} {
		if got != "relay5/m1" {
			t.Errorf("%s = %q, want relay5/m1", name, got)
		}
	}
	check := func(name string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	check("CodexTitles", s.CodexTitles, "magpie/relay5/m1")
	check("Searcher", s.Searcher, "relay5")
	check("SearcherThen", s.SearcherThen, []string{"relay5/m2", "other/m1"})
	// a glob is the user's own; a provider's prefix is the provider's
	check("DisabledModels", s.DisabledModels, []string{"relay5/m1", "relay5/*", "*relay4*", "other/m1"})
	check("TrayUsages", s.TrayUsages, []string{"relay5", "relay5|me@example.com", "other|x"})
	check("TrayUsage", s.TrayUsage, "relay5")
	check("UsageCardsHidden", s.UsageCardsHidden, []string{"relay5|plan", "relay5|me@example.com|balance"})
	check("UsageWindowsHidden", s.UsageWindowsHidden, []string{"relay5|Claude & GPT"})
	check("UsageOrder", s.UsageOrder, []string{"other", "relay5"})
	check("PanelUsageHidden", s.PanelUsageHidden, []string{"relay5"})
	check("TrayWindows", s.TrayWindows, map[string][]string{"relay5": {"5h"}, "other": {"7d"}})
	check("AgentContexts", s.AgentContexts, map[string]map[string]int{"codex": {"relay5/m1": 100000, "relay5/*": 200000, "group/fast": 50000, "*": 300000}})
	check("UsageBound", s.UsageBound, map[string]string{"relay5": "other", "quota-src": "relay5"})
	check("UsageCleared", s.UsageCleared, []settings.UsageClear{{Provider: "relay5", Model: "m1", At: 1}, {Provider: "other", At: 2}})
	check("TranslateSkills", s.TranslateSkills, map[string]string{"relay5": settings.SkillsTranslated, "other": settings.SkillsAsWritten})
	check("RelayCheckins", s.RelayCheckins, map[string]bool{"relay5": true, "other": true})
	check("CheckinAtOf", s.CheckinAtOf, map[string]string{"relay:relay5": "08:30", "relay:other": "09:00", "trae": "10:00"})
	check("ClockZones", s.ClockZones, map[string]string{"checkinAtOf/relay:relay5": "Asia/Shanghai", "checkinAtOf/trae": "UTC"})
	// taken out of a rule's group by hand, it stays out under its new id
	check("ProviderGroups", s.ProviderGroups, []settings.ProviderGroup{{ID: "g1", Name: "Relays", Members: []string{"other", "relay5"}, Folded: true},
		{ID: "g2", Name: "Rule", Match: "relay", Out: []string{"relay5", "x"}}})
}

// A provider renamed is named by its new id in every setting that picked
// or listed it (#8934): a job's model, the searchers, the models turned
// off, the tray's and Usage page's cards, an agent's windows, a relay's
// check-in. And the stores outside the settings (gateway keys, the
// memory reader, the automatic picks) are told.
func TestRenameMovesEveryProviderRef(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	told := renamesTold(t)
	if err := Save(Provider{ID: "relay4", Name: "Relay 4", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	pickedOnRelay4(&s)
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := Rename("relay4", "relay5"); err != nil {
		t.Fatal(err)
	}
	wantOnRelay5(t, settings.Load())
	if want := [][2]string{{"relay4", "relay5"}}; !slices.Equal(*told, want) {
		t.Errorf("hooks told %v, want %v", *told, want)
	}
}

// What a rename before #8934 left on the old id is healed at start: the
// provider's Was says what it was, and every setting picked by it names
// the id it has now. A key under the new id set since is the one kept.
// Nothing stale, nothing is written.
func TestHealRenamedMovesWhatARenameLeft(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := Save(Provider{ID: "relay4", Name: "Relay 4", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	if err := Rename("relay4", "relay5"); err != nil {
		t.Fatal(err)
	}
	if got := Renamed(); !maps.Equal(got, map[string]string{"relay4": "relay5"}) {
		t.Fatalf("Renamed = %v", got)
	}
	// the settings as a magpie before this left them
	s := settings.Load()
	pickedOnRelay4(&s)
	s.TrayWindows["relay5"] = []string{"7d"} // set since, under the new id
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	told := renamesTold(t)
	if err := HealRenamed(); err != nil {
		t.Fatal(err)
	}
	got := settings.Load()
	if w := got.TrayWindows["relay5"]; !slices.Equal(w, []string{"7d"}) {
		t.Errorf("the new id's own windows were written over: %v", w)
	}
	got.TrayWindows["relay5"] = []string{"5h"}
	wantOnRelay5(t, got)
	if want := [][2]string{{"relay4", "relay5"}}; !slices.Equal(*told, want) {
		t.Errorf("hooks told %v, want %v", *told, want)
	}

	fi, err := os.Stat(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := HealRenamed(); err != nil {
		t.Fatal(err)
	}
	if again, err := os.Stat(settings.Path()); err != nil || !again.ModTime().Equal(fi.ModTime()) {
		t.Errorf("settings written with nothing to move: %v", err)
	}
}

// A copy folded into another is named by that one's id where it was
// picked (the fold's side of #8934).
func TestFoldMovesProviderRefs(t *testing.T) {
	foldHome(t)
	told := renamesTold(t)
	saveAll(t, nvidiaCopy("nvidia", "NVIDIA #001", "nvapi-1"), nvidiaCopy("nvidia-2", "NVIDIA #002", "nvapi-2"))
	if err := SaveGroup(Group{ID: "fold-acct", Name: "Fold Acct", Members: []string{"nvidia/z-ai/glm-5.3", "nvidia-2/z-ai/glm-5.3"}}); err != nil {
		t.Fatal(err)
	}
	if err := FirstInGroup("fold-acct", "nvidia-2/"+KeyID("nvapi-2")); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "fold-mem", Name: "Fold Mem", Members: []string{"nvidia/z-ai/glm-5.3", "nvidia-2/z-ai/glm-5.3"}}); err != nil {
		t.Fatal(err)
	}
	if err := FirstInGroup("fold-mem", FirstMemberPrefix+"nvidia-2/z-ai/glm-5.3:high"); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.Vision = "nvidia-2/z-ai/glm-5.3"
	s.DisabledModels = []string{"nvidia-2/deepseek-ai/deepseek-v4"}
	s.TrayUsages = []string{"nvidia-2", "nvidia"}
	// the copy's group on the Providers page is left: the one kept is in a
	// group of its own already, and a provider is in one at most (#7230)
	s.ProviderGroups = []settings.ProviderGroup{{ID: "a", Name: "A", Members: []string{"nvidia"}}, {ID: "b", Name: "B", Members: []string{"x", "nvidia-2"}}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if n, err := FoldCopies(); err != nil || n != 1 {
		t.Fatalf("folded %d: %v", n, err)
	}
	got := settings.Load()
	if got.Vision != "nvidia/z-ai/glm-5.3" {
		t.Errorf("Vision = %q", got.Vision)
	}
	if !slices.Equal(got.DisabledModels, []string{"nvidia/deepseek-ai/deepseek-v4"}) {
		t.Errorf("DisabledModels = %v", got.DisabledModels)
	}
	if !slices.Equal(got.TrayUsages, []string{"nvidia"}) {
		t.Errorf("TrayUsages = %v", got.TrayUsages)
	}
	if want := []settings.ProviderGroup{{ID: "a", Name: "A", Members: []string{"nvidia"}}, {ID: "b", Name: "B", Members: []string{"x"}}}; !reflect.DeepEqual(got.ProviderGroups, want) {
		t.Errorf("ProviderGroups = %+v", got.ProviderGroups)
	}
	if want := [][2]string{{"nvidia-2", "nvidia"}}; !slices.Equal(*told, want) {
		t.Errorf("hooks told %v, want %v", *told, want)
	}
	if g, _, _ := FindGroup("group/fold-acct"); g.First != "nvidia/"+KeyID("nvapi-2") {
		t.Errorf("Fold account pin = %q, want %q", g.First, "nvidia/"+KeyID("nvapi-2"))
	}
	if g, _, _ := FindGroup("group/fold-mem"); g.First != FirstMemberPrefix+"nvidia/z-ai/glm-5.3:high" {
		t.Errorf("Fold member pin = %q, want %q", g.First, FirstMemberPrefix+"nvidia/z-ai/glm-5.3:high")
	}
}
