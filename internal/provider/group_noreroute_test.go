package provider

import "testing"

// Group.NoReroute, refusing a strict conversation whose key or account is
// gone (Anifalak on Discord), is Strict's alone: saved under Strict, and
// cleared under any other Stays, where nothing would read it, so a group
// set back to Strict later doesn't refuse by a setting the user no longer
// sees.
func TestGroupNoRerouteIsStrictsOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Provider{ID: "a", Name: "a", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		affinity string
		want     bool
	}{
		{AffinityStrict, true},
		{AffinitySession, false},
		{"", false},
		{"bogus", false},
	} {
		if err := SaveGroup(Group{ID: "g", Name: "G", Members: []string{"a/m"}, Affinity: c.affinity, NoReroute: true}); err != nil {
			t.Fatal(err)
		}
		var g Group
		ok := false
		for _, x := range Groups() {
			if x.ID == "g" {
				g, ok = x, true
			}
		}
		if !ok || g.NoReroute != c.want {
			t.Fatalf("Stays %q: saved NoReroute %v (%v), want %v", c.affinity, g.NoReroute, ok, c.want)
		}
	}
}
