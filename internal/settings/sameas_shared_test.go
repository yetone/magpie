package settings

import (
	"os"
	"testing"
)

// What the user said a model is the same as is read from settings.json
// alone, once for each version of the file: the Providers page asks for
// it for every model of every provider. A change saved is seen on the
// next ask, and with no file there is none.
func TestSameAsFollowsTheFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, ok := sameAsBare("flash-x"); ok {
		t.Fatal("no settings.json, yet a same-as")
	}
	s := Load()
	s.ModelSameAs = map[string]string{"relay/Flash-X": "deepseek-v4.1-flash"}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if v, ok := sameAsBare("flash-x"); !ok || v != "deepseek-v4.1-flash" {
		t.Fatalf("saved, read %q %v", v, ok)
	}
	n := Parses()
	for range 100 {
		sameAsBare("flash-x")
		sameAsBare("other")
	}
	if got := Parses() - n; got != 0 {
		t.Fatalf("an unchanged settings.json was parsed %d more times", got)
	}
	s = Load()
	s.ModelSameAs = map[string]string{"relay/flash-x": "glm-5"}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if v, _ := sameAsBare("flash-x"); v != "glm-5" {
		t.Fatalf("after a change, %q", v)
	}
	if err := os.Remove(Path()); err != nil {
		t.Fatal(err)
	}
	if v, ok := sameAsBare("flash-x"); ok {
		t.Fatalf("file gone, still %q", v)
	}
}
