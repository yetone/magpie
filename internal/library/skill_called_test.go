package library

import (
	"reflect"
	"testing"
)

// A skill is called by the library's name of it; one taken from a Claude
// plugin also by the plugin's, with the name its SKILL.md had there.
func TestSkillsCalled(t *testing.T) {
	sandbox(t)
	l := &Library{Skills: []*Skill{
		{Name: "pdf"},
		{Name: "tdd", Bundle: "superpowers"},
		{Name: "debug-superpowers", Called: "debug", Bundle: "superpowers"},
	}}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	got, err := SkillsCalled()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"pdf":               {"pdf"},
		"tdd":               {"tdd", "superpowers:tdd"},
		"debug-superpowers": {"debug-superpowers", "superpowers:debug"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
