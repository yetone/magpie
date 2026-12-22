package provider

import "testing"

// #10832: a smart group whose classifiers are a decision model asked on
// System One, then a chat model, with its own intent sure, is shared
// and imported with all three as they were.
func TestShareKeepsSystemOneClassifierAndSure(t *testing.T) {
	shareHome(t,
		Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}},
		Provider{ID: "ts", Name: "TypeSafe", Key: "k", Decide: "http://127.0.0.1:1/v1"},
	)
	sure := 0.25
	g := Group{ID: "smart", Name: "Smart", Members: []string{"mine/x", "mine/y"}, Routing: Ordered, IntentSure: &sure,
		Rules: []Rule{{Use: "mine/y", Intent: "a quick question"}, {Use: "mine/x", Intent: "hard work"}}}
	g.SetClassifiers([]string{"ts/jev-latest", "mine/y"})
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	saved := sharedAt(t, "smart")
	if got := saved.Classifiers(); len(got) != 2 || got[0] != "ts/jev-latest" || got[1] != "mine/y" || saved.IntentSure == nil || *saved.IntentSure != sure {
		t.Fatalf("saved %v %v", got, saved.IntentSure)
	}
	text, err := ShareGroup("smart")
	if err != nil {
		t.Fatal(err)
	}
	res, err := ImportGroup(text)
	if err != nil || res.Classifier != "" || len(res.Missing) != 0 {
		t.Fatalf("import: %+v %v", res, err)
	}
	got := sharedAt(t, res.ID)
	if cs := got.Classifiers(); len(cs) != 2 || cs[0] != "ts/jev-latest" || cs[1] != "mine/y" {
		t.Fatalf("imported classifiers %v", cs)
	}
	if got.IntentSure == nil || *got.IntentSure != sure {
		t.Fatalf("imported intent sure %v", got.IntentSure)
	}
}
