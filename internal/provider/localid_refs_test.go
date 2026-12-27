package provider

import (
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

func TestModelIDMovesJobReferences(t *testing.T) {
	localIDHome(t)
	fields := []string{
		"Vision", "Translate", "ImageGen", "VideoGen", "SpeechToText", "TextToSpeech", "RedactRouteTo",
		"CodexTitles", "CodexDescriptions", "CodexPredictions", "CodexSuggestions", "CodexSmallModel", "CodexAutoReview", "CodexImages",
		"CodexSubagentModel", "CodexCompactModel", "AgySubagentModel", "DesktopSubagentModel", "DshCompactModel", "GroupDraft",
	}
	s := settings.Load()
	for _, name := range fields {
		reflect.ValueOf(&s).Elem().FieldByName(name).SetString("relay-a/grok-4.6")
	}
	s.CodexTitles = "magpie/relay-a/grok-4.6"
	s.CodexDescriptions = "relay-b/grok-4.6"
	s.Searcher = "magpie/relay-a/grok-4.6"
	s.SearcherThen = []string{"relay-a/grok-4.6", "relay-a/renamed", "magpie/relay-a/grok-4.6", "relay-a", "relay-b/grok-4.6"}
	s.DisabledModels = []string{"relay-a/grok-4.6", "magpie/relay-a/grok-4.6", "relay-a/*", "grok-4.6", "relay-a/grok-4.6-extra"}
	s.AgentContexts = map[string]map[string]int{
		"codex":  {"relay-a/grok-4.6": 64000, "relay-a/renamed": 128000, "relay-a/*": 32000},
		"claude": {"magpie/relay-a/grok-4.6": 96000, "relay-b/grok-4.6": 16000},
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	setID(t, "relay-a/grok-4.6", "renamed")
	s = settings.Load()
	for _, name := range fields {
		want := "relay-a/renamed"
		switch name {
		case "CodexTitles":
			want = "magpie/relay-a/renamed"
		case "CodexDescriptions":
			want = "relay-b/grok-4.6"
		}
		if got := reflect.ValueOf(s).FieldByName(name).String(); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if s.Searcher != "magpie/relay-a/renamed" {
		t.Errorf("Searcher = %q", s.Searcher)
	}
	if want := []string{"relay-a/renamed", "relay-a", "relay-b/grok-4.6"}; !slices.Equal(s.SearcherThen, want) {
		t.Errorf("SearcherThen = %v, want %v", s.SearcherThen, want)
	}
	if want := []string{"relay-a/renamed", "magpie/relay-a/renamed", "relay-a/*", "grok-4.6", "relay-a/grok-4.6-extra"}; !slices.Equal(s.DisabledModels, want) {
		t.Errorf("DisabledModels = %v, want %v", s.DisabledModels, want)
	}
	if want := map[string]map[string]int{
		"codex":  {"relay-a/renamed": 128000, "relay-a/*": 32000},
		"claude": {"magpie/relay-a/renamed": 96000, "relay-b/grok-4.6": 16000},
	}; !reflect.DeepEqual(s.AgentContexts, want) {
		t.Errorf("AgentContexts = %v, want %v", s.AgentContexts, want)
	}
	setID(t, "relay-a/renamed", "second")
	setID(t, "relay-a/second", "")
	s = settings.Load()
	if s.Vision != "relay-a/grok-4.6" || s.CodexTitles != "magpie/relay-a/grok-4.6" || s.AgentContexts["codex"]["relay-a/grok-4.6"] != 128000 {
		t.Errorf("reset lost the job references: Vision=%q CodexTitles=%q AgentContexts=%v", s.Vision, s.CodexTitles, s.AgentContexts)
	}
}
