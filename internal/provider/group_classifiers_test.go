package provider

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// A group asks its classifiers in order (qinzhidaoa on X). One classifier
// is saved as it always was, with no classifierMore; several keep their
// order, each checked as the one is, and follow a rename or a removal.
func TestSaveGroupClassifiers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "big"}}); err != nil {
			t.Fatal(err)
		}
	}
	intent := []Rule{{Use: "b/big", Intent: "planning"}}
	if err := SaveGroup(Group{Name: "R", Members: []string{"a/m", "b/big"}, Rules: intent, Classifier: "a/m"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "classifierMore") || !strings.Contains(string(raw), `"classifier": "a/m"`) {
		t.Fatalf("one classifier saved as %s", raw)
	}
	g, _, _ := FindGroup(GroupPrefix + "r")
	if got := g.Classifiers(); !slices.Equal(got, []string{"a/m"}) {
		t.Fatalf("one: %q", got)
	}
	// several, a repeat and a blank among them
	g.SetClassifiers([]string{" magpie/b/m", "a/m", "b/m", ""})
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g, _, _ = FindGroup(GroupPrefix + "r")
	if got := g.Classifiers(); !slices.Equal(got, []string{"b/m", "a/m"}) {
		t.Fatalf("several: %q", got)
	}
	// each is checked: a second that magpie knows nothing of is refused
	bad := g
	bad.SetClassifiers([]string{"b/m", "z/nothing"})
	if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "knows no model") {
		t.Fatalf("an unknown second: %v", err)
	}
	// a second that is a group: its rename is followed, and it can't be
	// removed while it classifies
	if err := SaveGroup(Group{Name: "Fast", Members: []string{"a/m", "b/m"}}); err != nil {
		t.Fatal(err)
	}
	g.SetClassifiers([]string{"b/m", "group/fast"})
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("fast", "quick"); err != nil {
		t.Fatal(err)
	}
	g, _, _ = FindGroup(GroupPrefix + "r")
	if got := g.Classifiers(); !slices.Equal(got, []string{"b/m", "group/quick"}) {
		t.Fatalf("after the rename: %q", got)
	}
	if err := DeleteGroup("quick"); err == nil || !strings.Contains(err.Error(), "classifier") {
		t.Fatalf("removing a second classifier: %v", err)
	}
	// its own id among them is refused
	g.SetClassifiers([]string{"b/m", "group/r"})
	if err := SaveGroup(g); err == nil || !strings.Contains(err.Error(), "its own classifier") {
		t.Fatalf("itself second: %v", err)
	}
	// no intents left: no classifiers kept
	g, _, _ = FindGroup(GroupPrefix + "r")
	g.Rules = nil
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := FindGroup(GroupPrefix + "r"); g.Classifier != "" || g.ClassifierMore != nil {
		t.Fatalf("kept %q %q", g.Classifier, g.ClassifierMore)
	}
}

// #8894: a group saved while its classifier could be asked keeps that
// classifier after the classifier's provider or group is switched off, so
// saving other changes (routing, manual pick, note, rules) still works;
// naming a new or changed unavailable classifier is still refused.
func TestSaveGroupKeepsSwitchedOffClassifier(t *testing.T) {
	t.Run("provider switched off", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("USERPROFILE", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		for _, p := range []Provider{
			{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "big"}},
			{ID: "b", Name: "B", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "big"}},
			{ID: "cls", Name: "Cls", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"judge", "judge2"}},
		} {
			if err := Save(p); err != nil {
				t.Fatal(err)
			}
		}
		intent := []Rule{{Use: "b/big", Intent: "planning"}}
		if err := SaveGroup(Group{ID: "r", Name: "R", Members: []string{"a/m", "b/big"}, Routing: Ordered, Rules: intent, Classifier: "cls/judge"}); err != nil {
			t.Fatal(err)
		}
		if err := SetOff("cls", true); err != nil {
			t.Fatal(err)
		}

		// saving a routing / manual pick change without touching the classifier succeeds
		g, _, ok := FindGroup(GroupPrefix + "r")
		if !ok {
			t.Fatal("group r missing")
		}
		g.Routing, g.Pick = Manual, "a/m"
		if err := SaveGroup(g); err != nil {
			t.Fatalf("save routing change with kept switched-off classifier: %v", err)
		}
		g, _, _ = FindGroup(GroupPrefix + "r")
		if g.Routing != Manual || g.Pick != "a/m" || g.Classifier != "cls/judge" {
			t.Fatalf("after save: routing=%q pick=%q classifier=%q", g.Routing, g.Pick, g.Classifier)
		}

		// keeping the same classifier with magpie/ prefix and adding a live fallback succeeds
		g.Routing, g.Note = Ordered, "updated"
		g.SetClassifiers([]string{"a/m", " magpie/cls/judge "})
		if err := SaveGroup(g); err != nil {
			t.Fatalf("save with kept classifier + live fallback: %v", err)
		}
		g, _, _ = FindGroup(GroupPrefix + "r")
		if got := g.Classifiers(); g.Note != "updated" || !slices.Equal(got, []string{"a/m", "cls/judge"}) {
			t.Fatalf("after fallback save: note=%q classifiers=%q", g.Note, got)
		}

		// changing to a different unavailable model is still refused
		bad := g
		bad.SetClassifiers([]string{"cls/judge2"})
		if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "knows no model") {
			t.Fatalf("changed to another switched-off model: %v", err)
		}
		// adding an unknown second alongside the kept one is still refused
		bad = g
		bad.SetClassifiers([]string{"cls/judge", "z/nothing"})
		if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "knows no model") {
			t.Fatalf("added unknown second classifier: %v", err)
		}
		// a brand-new group naming the switched-off model is still refused
		if err := SaveGroup(Group{ID: "fresh", Name: "Fresh", Members: []string{"a/m", "b/big"}, Rules: intent, Classifier: "cls/judge"}); err == nil || !strings.Contains(err.Error(), "knows no model") {
			t.Fatalf("new group with switched-off classifier: %v", err)
		}
		// once replaced by a live classifier, switching back to the off one is refused
		g.SetClassifiers([]string{"a/m"})
		if err := SaveGroup(g); err != nil {
			t.Fatalf("replace with live classifier: %v", err)
		}
		g.SetClassifiers([]string{"cls/judge"})
		if err := SaveGroup(g); err == nil || !strings.Contains(err.Error(), "knows no model") {
			t.Fatalf("re-selecting switched-off classifier after replacement: %v", err)
		}
	})

	t.Run("classifier group switched off", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("USERPROFILE", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		for _, p := range []Provider{
			{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "big"}},
			{ID: "cls", Name: "Cls", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"judge"}},
		} {
			if err := Save(p); err != nil {
				t.Fatal(err)
			}
		}
		if err := SaveGroup(Group{ID: "judges", Name: "Judges", Members: []string{"a/m"}}); err != nil {
			t.Fatal(err)
		}
		if err := SaveGroup(Group{ID: "otherjudges", Name: "Other Judges", Members: []string{"a/m"}}); err != nil {
			t.Fatal(err)
		}
		if err := SaveGroup(Group{
			ID: "r", Name: "R", Members: []string{"a/m", "a/big"}, Routing: Ordered,
			Effort: EffortAuto, Classifier: "group/judges", ClassifierMore: []string{"cls/judge"},
		}); err != nil {
			t.Fatal(err)
		}
		// switch R off so judges can be switched off, turn cls and otherjudges off too, then turn R back on
		if err := SwitchGroup("r", false); err != nil {
			t.Fatal(err)
		}
		if err := SwitchGroup("judges", false); err != nil {
			t.Fatal(err)
		}
		if err := SwitchGroup("otherjudges", false); err != nil {
			t.Fatal(err)
		}
		if err := SetOff("cls", true); err != nil {
			t.Fatal(err)
		}
		if err := SwitchGroup("r", true); err != nil {
			t.Fatal(err)
		}

		// saving a routing change keeps both already-saved switched-off classifiers
		g, _, ok := FindGroup(GroupPrefix + "r")
		if !ok {
			t.Fatal("group r missing")
		}
		g.Routing, g.Pick = Manual, "a/big"
		if err := SaveGroup(g); err != nil {
			t.Fatalf("save routing change with kept switched-off group classifier: %v", err)
		}
		g, _, _ = FindGroup(GroupPrefix + "r")
		if got := g.Classifiers(); g.Routing != Manual || g.Pick != "a/big" || !slices.Equal(got, []string{"group/judges", "cls/judge"}) {
			t.Fatalf("after save: routing=%q pick=%q classifiers=%q", g.Routing, g.Pick, got)
		}

		// changing to another switched-off group is still refused
		bad := g
		bad.SetClassifiers([]string{"group/otherjudges"})
		if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "switched off") {
			t.Fatalf("changed to another switched-off group: %v", err)
		}
		// adding another switched-off group alongside kept ones is still refused
		bad = g
		bad.SetClassifiers([]string{"group/judges", "group/otherjudges"})
		if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "switched off") {
			t.Fatalf("added another switched-off group: %v", err)
		}
		// self-classifier is still refused
		bad = g
		bad.SetClassifiers([]string{"group/judges", "group/r"})
		if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "its own classifier") {
			t.Fatalf("self classifier: %v", err)
		}
		// a new group naming the switched-off classifier group is still refused
		if err := SaveGroup(Group{ID: "fresh", Name: "Fresh", Members: []string{"a/m"}, Effort: EffortAuto, Classifier: "group/judges"}); err == nil || !strings.Contains(err.Error(), "switched off") {
			t.Fatalf("new group with switched-off group classifier: %v", err)
		}
	})
}
