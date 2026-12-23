package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// `magpie settings set redactNewGroups on` has `magpie group add` make a
// group Always masked (bxgz233 on X); adding over a group there is, and one
// added with it off again, follow their providers.
func TestGroupAddStartsMasked(t *testing.T) {
	groupsHome(t)
	redact := func(name string) string {
		t.Helper()
		g, err := addGroup(name, []string{"models=a/m"})
		if err != nil {
			t.Fatal(err)
		}
		saved, _, ok := provider.FindGroup(provider.GroupPrefix + g.ID)
		if !ok || saved.Redact != g.Redact {
			t.Fatalf("%s: saved %q, returned %q", name, saved.Redact, g.Redact)
		}
		return saved.Redact
	}
	if got := redact("Before"); got != "" {
		t.Errorf("with the setting never set, a new group's masking = %q", got)
	}
	if _, err := runOut(t, "settings", "set", "redactNewGroups", "on"); err != nil {
		t.Fatal(err)
	}
	if got := redact("Fresh"); got != provider.RedactOn {
		t.Errorf("a new group's masking = %q, want %q", got, provider.RedactOn)
	}
	if got := redact("Before"); got != "" {
		t.Errorf("adding over a group there was changed its masking to %q", got)
	}
	if _, err := runOut(t, "settings", "set", "redactNewGroups", "off"); err != nil {
		t.Fatal(err)
	}
	if got := redact("After"); got != "" {
		t.Errorf("with the setting off again, a new group's masking = %q", got)
	}
}
