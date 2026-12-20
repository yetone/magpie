package provider

import "testing"

// A group named in Chinese has no slug, and is named by its name as
// written: ZCode lists a routing group by its name and asks for it so
// (煮酒 on Discord). Another name with no slug names nothing, and a name
// two groups share names neither.
func TestGroupNamedInChinese(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Provider{ID: "a", Name: "a", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []Group{
		{ID: "fast", Name: "快速组", Members: []string{"a/m1"}},
		{ID: "twin1", Name: "双胞胎", Members: []string{"a/m1"}},
		{ID: "twin2", Name: "双胞胎", Members: []string{"a/m2"}},
	} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	if g, ok := GroupFor("快速组"); !ok || g != "group/fast" {
		t.Errorf("快速组 names %q, %v", g, ok)
	}
	if g, ok := GroupFor(" 快速组 "); !ok || g != "group/fast" {
		t.Errorf("快速组 with spaces names %q, %v", g, ok)
	}
	for _, id := range []string{"慢速组", "双胞胎", "快速", ""} {
		if g, ok := GroupFor(id); ok {
			t.Errorf("%q names %q", id, g)
		}
	}
}
