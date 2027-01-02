package provider

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func dynamicTestHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := Save(Provider{
		ID:     "anth",
		Name:   "Anthropic",
		Key:    "k1",
		Chat:   "http://127.0.0.1:1/v1",
		Models: []string{"claude-opus-5.5", "claude-haiku-5"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{
		ID:     "oa",
		Name:   "OpenAI",
		Key:    "k2",
		Chat:   "http://127.0.0.1:1/v1",
		Models: []string{"gpt-6.1", "gpt-6-mini"},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDynamicGroupValidationAndLive(t *testing.T) {
	dynamicTestHome(t)

	// GroupRouting accepts Dynamic, provider Save does not.
	if !GroupRouting(Dynamic) {
		t.Fatalf("GroupRouting(%q) = false, want true", Dynamic)
	}
	if err := Save(Provider{
		ID:      "p1",
		Name:    "P1",
		Key:     "k",
		Chat:    "http://127.0.0.1:1/v1",
		Models:  []string{"m"},
		Routing: Dynamic,
	}); err != nil {
		t.Fatal(err)
	}
	if p, err := Find("p1"); err != nil || p.Routing != "" {
		t.Fatalf("provider Routing = %q (%v), want empty (group-only)", p.Routing, err)
	}

	// Missing classifier is refused for Dynamic routing.
	err := SaveGroup(Group{
		ID:      "dyn-no-cl",
		Name:    "Dyn No Classifier",
		Members: []string{"anth/claude-opus-5.5", "oa/gpt-6-mini"},
		Routing: Dynamic,
	})
	if err == nil || !strings.Contains(err.Error(), "classifier") {
		t.Fatalf("expected classifier error, got %v", err)
	}

	// Invalid goal / floor are refused.
	err = SaveGroup(Group{
		ID:         "dyn-bad-goal",
		Name:       "Dyn Bad Goal",
		Members:    []string{"anth/claude-opus-5.5"},
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
		Dynamic:    &DynamicConfig{Goal: "turbo"},
	})
	if err == nil || !strings.Contains(err.Error(), "Smart routing's goal") {
		t.Fatalf("expected dynamic goal error, got %v", err)
	}
	err = SaveGroup(Group{
		ID:         "dyn-bad-floor",
		Name:       "Dyn Bad Floor",
		Members:    []string{"anth/claude-opus-5.5"},
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
		Dynamic:    &DynamicConfig{Floor: "ultra"},
	})
	if err == nil || !strings.Contains(err.Error(), "Smart routing's floor") {
		t.Fatalf("expected dynamic floor error, got %v", err)
	}

	// Valid Dynamic group saves with wildcard match, rules preserved on disk
	// while suspended by Live(), and RuleOnly ignored.
	wantRules := []Rule{{Use: "anth/claude-opus-5.5", Tokens: 100000}}
	if err := SaveGroup(Group{
		ID:         "autopilot",
		Name:       "Autopilot",
		Match:      []string{"*"},
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
		Dynamic:    &DynamicConfig{Goal: DynamicGoalQuality, Floor: DynamicTierWorkhorse, NoOffload: true},
		Rules:      wantRules,
		RuleOnly:   []string{"anth/claude-opus-5.5"},
	}); err != nil {
		t.Fatalf("save dynamic group: %v", err)
	}
	g, ms, ok := FindGroup("group/autopilot")
	if !ok {
		t.Fatal("FindGroup(group/autopilot) not found")
	}
	if g.Routing != Dynamic || g.Classifier != "oa/gpt-6-mini" {
		t.Fatalf("loaded group = %+v", g)
	}
	if g.Dynamic.EffectiveGoal() != DynamicGoalQuality || g.Dynamic.EffectiveFloor() != DynamicTierWorkhorse || !g.Dynamic.Escalates() || g.Dynamic.Offloads() {
		t.Fatalf("loaded DynamicConfig = %+v", g.Dynamic)
	}
	if len(g.Rules) != 1 {
		t.Fatalf("stored rules should be preserved on disk, got %d", len(g.Rules))
	}
	if len(g.Live().Rules) != 0 {
		t.Fatalf("Live() should suspend hand-authored rules in Dynamic mode, got %+v", g.Live().Rules)
	}
	if HasRuleOnly(g, ms) || g.IsRuleOnly("anth/claude-opus-5.5") {
		t.Fatal("Dynamic mode should ignore RuleOnly")
	}

	// Switching away from Dynamic keeps DynamicConfig for later, while clearing
	// unused Classifier when there are no intent rules or auto effort.
	g.Routing = Ordered
	if err := SaveGroup(g); err != nil {
		t.Fatalf("switch to ordered: %v", err)
	}
	g2, _, ok := FindGroup("group/autopilot")
	if !ok || g2.Routing != Ordered || g2.Dynamic == nil || g2.Dynamic.Goal != DynamicGoalQuality {
		t.Fatalf("switching away should preserve DynamicConfig, got %+v", g2)
	}
	if len(g2.Live().Rules) != 1 {
		t.Fatalf("switching back to Ordered should restore Live() rules, got %+v", g2.Live().Rules)
	}
}

func TestDynamicClassifierCycleRefused(t *testing.T) {
	dynamicTestHome(t)

	if err := SaveGroup(Group{
		ID:         "ga",
		Name:       "GA",
		Members:    []string{"anth/claude-opus-5.5"},
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
	}); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{
		ID:      "gb",
		Name:    "GB",
		Members: []string{"group/ga", "oa/gpt-6.1"},
	}); err != nil {
		t.Fatal(err)
	}
	// Pointing ga's classifier to gb creates ga -(classifier)-> gb -(member)-> ga.
	err := SaveGroup(Group{
		ID:         "ga",
		Name:       "GA",
		Members:    []string{"anth/claude-opus-5.5"},
		Routing:    Dynamic,
		Classifier: "group/gb",
	})
	if err == nil || !strings.Contains(err.Error(), "leads back") {
		t.Fatalf("expected indirect classifier cycle error, got %v", err)
	}
}

func TestDynamicDecisionGroupRefused(t *testing.T) {
	dynamicTestHome(t)
	if err := Save(Provider{
		ID:     "ja",
		Name:   "JA",
		Key:    "kt",
		Decide: "http://127.0.0.1:1/v1",
	}); err != nil {
		t.Fatal(err)
	}
	err := SaveGroup(Group{
		ID:         "dec",
		Name:       "Dec",
		Members:    []string{"ja/jev-latest"},
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
	})
	if err == nil || !strings.Contains(err.Error(), "decision models") {
		t.Fatalf("expected decision group dynamic refusal, got %v", err)
	}
}

func TestDynamicShareImportAndTemplate(t *testing.T) {
	dynamicTestHome(t)

	// TemplateDynamic creates a wildcard Dynamic group with auto-picked classifier.
	tp, err := MakeTemplate(TemplateDynamic)
	if err != nil {
		t.Fatalf("MakeTemplate(dynamic): %v", err)
	}
	if tp.Group.Routing != Dynamic || !slices.Equal(tp.Group.Match, []string{"*"}) || tp.Group.Classifier == "" {
		t.Fatalf("TemplateDynamic = %+v", tp.Group)
	}
	added, err := AddTemplate(TemplateDynamic, "")
	if err != nil {
		t.Fatalf("AddTemplate(dynamic): %v", err)
	}
	if added.Routing != Dynamic || added.Classifier == "" {
		t.Fatalf("added dynamic template = %+v", added)
	}

	// Share and re-import preserves DynamicConfig and auto-picks classifier if missing.
	g := Group{
		ID:         "dyn-share",
		Name:       "Dyn Share",
		Members:    []string{"anth/claude-opus-5.5", "oa/gpt-6-mini"},
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
		Dynamic:    &DynamicConfig{Goal: DynamicGoalSaver, Floor: DynamicTierFast, NoEscalate: true},
	}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	text, err := ShareGroup("dyn-share")
	if err != nil {
		t.Fatal(err)
	}
	// Replace classifier in shared text with a missing provider to test auto-pick on import.
	replaced := strings.ReplaceAll(text, `"classifier":"oa/gpt-6-mini"`, `"classifier":"gone/fast-model"`)
	imp, err := ImportGroup(replaced)
	if err != nil {
		t.Fatalf("ImportGroup: %v", err)
	}
	if imp.Classifier == "" {
		t.Fatalf("expected auto-picked classifier on import, got %+v", imp)
	}
	got, _, ok := FindGroup("group/" + imp.ID)
	if !ok || got.Routing != Dynamic || got.Dynamic == nil || got.Dynamic.Goal != DynamicGoalSaver || !got.Dynamic.NoEscalate {
		t.Fatalf("imported group = %+v", got)
	}

	// SuggestedClassifier excludes self and returns a valid classifier.
	if c := SuggestedClassifier("dyn-share", "anth/claude-opus-5.5", "oa/gpt-6-mini"); c == "" || c == "group/dyn-share" {
		t.Fatalf("SuggestedClassifier = %q", c)
	}
}

func TestDynamicDefaultAllModelsAndExclude(t *testing.T) {
	dynamicTestHome(t)

	// Saving a Dynamic group with no members and no patterns defaults Match to ["*"].
	if err := SaveGroup(Group{
		ID:         "auto-all",
		Name:       "Auto All",
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
		Exclude:    []string{"oa/*", "anth/claude-sonnet-5.5"},
	}); err != nil {
		t.Fatalf("SaveGroup dynamic default all: %v", err)
	}
	got, _, ok := FindGroup("group/auto-all")
	if !ok {
		t.Fatal("group/auto-all not found")
	}
	if !slices.Equal(got.Match, []string{"*"}) {
		t.Fatalf("Match = %v, want [*]", got.Match)
	}
	if !slices.Equal(got.Exclude, []string{"oa/*", "anth/claude-sonnet-5.5"}) {
		t.Fatalf("Exclude = %v", got.Exclude)
	}
	// Excluded provider wildcard and exact model must not appear in Members or routes().
	for _, id := range got.Members {
		if strings.HasPrefix(id, "oa/") || id == "anth/claude-sonnet-5.5" {
			t.Fatalf("excluded model %q leaked into Members: %v", id, got.Members)
		}
	}
	if !slices.Contains(got.Members, "anth/claude-opus-5.5") {
		t.Fatalf("non-excluded model missing from Members: %v", got.Members)
	}
	if !got.IsExcluded("oa/gpt-6-mini") || !got.IsExcluded("anth/claude-sonnet-5.5") || got.IsExcluded("anth/claude-opus-5.5") {
		t.Fatalf("IsExcluded unexpected results for Exclude=%v", got.Exclude)
	}

	// Bad regexp in Exclude is rejected.
	if err := SaveGroup(Group{
		ID:         "bad-ex",
		Name:       "Bad Ex",
		Routing:    Dynamic,
		Classifier: "oa/gpt-6-mini",
		Exclude:    []string{"re:[unclosed"},
	}); err == nil {
		t.Fatal("expected invalid exclude regexp error")
	}

	// Share and re-import preserves Exclude.
	text, err := ShareGroup("auto-all")
	if err != nil {
		t.Fatalf("ShareGroup: %v", err)
	}
	imp, err := ImportGroup(text)
	if err != nil {
		t.Fatalf("ImportGroup: %v", err)
	}
	gotImp, _, ok := FindGroup("group/" + imp.ID)
	if !ok || !slices.Equal(gotImp.Exclude, []string{"oa/*", "anth/claude-sonnet-5.5"}) {
		t.Fatalf("imported group Exclude = %v", gotImp.Exclude)
	}
}
