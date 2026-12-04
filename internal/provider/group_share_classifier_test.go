package provider

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// kawa_tsura on X: a group from the gallery named a classifier this magpie
// has but can't ask (its provider switched off), the import offered no way
// to change it, and it failed with "magpie knows no model ... to classify
// with". The group is imported with a classifier the user can ask: their
// own pick, the classifier of their group it replaces, or magpie's, and
// its rules by intent stay.
func classifierShared(t *testing.T, classifier string) SharedGroup {
	t.Helper()
	return SharedGroup{Magpie: ShareMark, Version: ShareVersion, Group: Group{
		ID: "smart", Name: "Smart", Members: []string{"mine/x", "mine/y"}, Routing: Ordered,
		Classifier: classifier, Effort: EffortAuto,
		Rules: []Rule{{Use: "mine/y", Intent: "a quick question"}, {Use: "mine/x", Intent: "hard work"}},
	}}
}

func classifierHome(t *testing.T) {
	t.Helper()
	shareHome(t,
		Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}},
		Provider{ID: "offp", Name: "Offp", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"judge"}, Off: true},
	)
}

func TestImportClassifierItCantAsk(t *testing.T) {
	for _, shared := range []string{"offp/judge", "gone/judge", "group/judges"} {
		t.Run(shared, func(t *testing.T) {
			classifierHome(t)
			// a group of the user's of that id, switched off
			if err := SaveGroup(Group{ID: "judges", Name: "Judges", Members: []string{"mine/y"}}); err != nil {
				t.Fatal(err)
			}
			if err := SwitchGroup("judges", false); err != nil {
				t.Fatal(err)
			}
			s := classifierShared(t, shared)
			plan := PlanImport(s, nil, false)
			if plan.Classifier != "mine/x" || !plan.ClassifierPicked || plan.ClassifierShared != shared || !plan.Asks || plan.Dropped != 0 {
				t.Fatalf("plan %+v: want magpie's pick mine/x in place of %s, no rule left out", plan, shared)
			}
			res, err := ImportShared(s, nil, false)
			if err != nil {
				t.Fatalf("import with a classifier this magpie can't ask: %v", err)
			}
			if res.Classifier != "mine/x" || res.Rules != 0 || !slices.Contains(res.Missing, shared) {
				t.Fatalf("imported %+v: want mine/x picked, %s named missing, every rule kept", res, shared)
			}
			g := sharedAt(t, res.ID)
			if g.Classifier != "mine/x" || len(g.ClassifierMore) != 0 || len(g.Rules) != 2 || g.Effort != EffortAuto {
				t.Fatalf("group %+v", g)
			}

			// the user's own pick, in place of the shared one
			use := map[string]string{UseClassifier: "mine/y"}
			if plan := PlanImport(s, use, false); plan.Classifier != "mine/y" || plan.ClassifierPicked {
				t.Fatalf("plan with the user's pick: %+v", plan)
			}
			res, err = ImportShared(s, use, false)
			if err != nil || res.Classifier != "" || sharedAt(t, res.ID).Classifier != "mine/y" {
				t.Fatalf("import with the user's pick: %+v %v", res, err)
			}
			// one it can't ask either is none, as is none
			for _, pick := range []string{"offp/judge", ""} {
				res, err = ImportShared(s, map[string]string{UseClassifier: pick}, false)
				if err != nil || res.Rules != 2 || sharedAt(t, res.ID).Classifier != "" || sharedAt(t, res.ID).Effort != "" {
					t.Fatalf("import with the classifier picked %q: %+v %v", pick, res, err)
				}
			}
		})
	}
}

// A classifier the user can ask is kept as shared, and magpie picks none.
func TestImportClassifierKept(t *testing.T) {
	classifierHome(t)
	res, err := ImportShared(classifierShared(t, "mine/y"), nil, false)
	if err != nil || res.Classifier != "" || len(res.Missing) != 0 || sharedAt(t, res.ID).Classifier != "mine/y" {
		t.Fatalf("%+v %v", res, err)
	}
	// with rules by intent and no classifier at all, magpie picks one
	s := classifierShared(t, "")
	res, err = ImportShared(s, nil, false)
	if err != nil || res.Classifier != "mine/x" || res.Rules != 0 {
		t.Fatalf("no classifier shared: %+v %v", res, err)
	}
	// with nothing that asks one, none is picked
	s.Group.Rules, s.Group.Effort = nil, ""
	res, err = ImportShared(s, nil, false)
	if err != nil || res.Classifier != "" || sharedAt(t, res.ID).Classifier != "" {
		t.Fatalf("nothing asks a classifier: %+v %v", res, err)
	}
}

// The author's newer version, over the user's group, names a classifier
// the user can't ask: the one the user's group has stays, never magpie's
// pick over it.
func TestImportClassifierOverKeepsTheUsers(t *testing.T) {
	classifierHome(t)
	s := classifierShared(t, "mine/x")
	res, err := ImportShared(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	g := sharedAt(t, res.ID)
	g.Classifier = "mine/y" // the user's own
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	newer := classifierShared(t, "offp/judge")
	newer.Group.ID = res.ID
	if plan := PlanImport(newer, nil, true); plan.Classifier != "mine/y" || plan.ClassifierPicked || plan.Replaces != res.ID {
		t.Fatalf("plan over the user's group: %+v", plan)
	}
	again, err := ImportShared(newer, nil, true)
	if err != nil || !again.Replaced || again.Classifier != "" || sharedAt(t, res.ID).Classifier != "mine/y" {
		t.Fatalf("over the user's group: %+v %v, classifier %q", again, err, sharedAt(t, res.ID).Classifier)
	}
}

// Pasted as text, or with magpie import on the command line, it is the
// same import.
func TestImportGroupTextClassifierItCantAsk(t *testing.T) {
	classifierHome(t)
	text, _ := json.Marshal(classifierShared(t, "offp/judge"))
	res, err := ImportGroup("shared:\n" + string(text))
	if err != nil || res.Classifier != "mine/x" {
		t.Fatalf("%+v %v", res, err)
	}
	// saving a group with such a classifier by hand still says why
	if err := SaveGroup(Group{ID: "by-hand", Members: []string{"mine/x"}, Classifier: "offp/judge", Rules: []Rule{{Use: "mine/x", Intent: "x"}}}); err == nil || !strings.Contains(err.Error(), "to classify with") {
		t.Fatalf("by hand: %v", err)
	}
}
