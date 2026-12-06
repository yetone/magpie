package cli

import "testing"

// review= names the member that reviews the others' answers, by its id or
// a bare model id; none turns it off, and a model not in the group is
// refused.
func TestGroupReviewField(t *testing.T) {
	groupsHome(t)
	if _, err := addGroup("Two", []string{"models=a/m,b/vendor/m"}); err != nil {
		t.Fatal(err)
	}
	g, err := setGroup("two", []string{"review=vendor/m"}) // a bare model id one member has
	if err != nil || g.Review != "b/vendor/m" {
		t.Fatalf("%q %v", g.Review, err)
	}
	if g, err = setGroup("two", []string{"note=weak models"}); err != nil || g.Review != "b/vendor/m" {
		t.Fatalf("another field's change kept it: %q %v", g.Review, err)
	}
	if _, err := setGroup("two", []string{"review=other/x"}); err == nil {
		t.Fatal("a model not in the group")
	}
	if g, err = setGroup("two", []string{"review=none"}); err != nil || g.Review != "" {
		t.Fatalf("%q %v", g.Review, err)
	}
}
