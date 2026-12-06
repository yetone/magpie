package access

import (
	"slices"
	"strings"
	"testing"
)

// A key with an account of a provider picked beside other providers'
// models reaches that provider (mayne_wong on X), so its editor shows the
// key ticked, and unticking it there takes the provider's picked
// accounts off with its models: kept, they would give the key the
// provider again. One the key picks through an account group can't be
// taken off alone, so the untick is refused and nothing changes.
func TestProviderKeysMixedAccounts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := saveGroups([]AccountGroup{{ID: "g1", Name: "team", Accounts: []string{"kimi/a1", "zed/z1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := save([]Key{
		{ID: "mixed", Name: "mixed", Secret: Prefix + "mixed-secret-00000000", Models: []string{"devin/swe-2-1"}, Accounts: []string{"claude/acct", "zed/!z2"}},
		{ID: "grouped", Name: "grouped", Secret: Prefix + "grouped-secret-000000", Models: []string{"devin/swe-2-1"}, Accounts: []string{"@g1"}},
	}); err != nil {
		t.Fatal(err)
	}
	if k := reachMap(t, "claude")["mixed"]; k.Reach != ReachWhole || k.Only {
		t.Fatalf("an account's provider beside another's model: %+v", k)
	}
	if who, ok := Authenticate(Prefix + "mixed-secret-00000000"); !ok || !who.Allows("claude/claude-opus-4-8") || !who.Allows("devin/swe-2-1") || who.Allows("devin/swe-1-6") {
		t.Fatalf("mixed key: %+v", who.Models)
	}
	if err := SetProviderKeys("claude", nil, []string{"mixed"}, provs, testGroups); err != nil {
		t.Fatal(err)
	}
	k := keyByID(t, "mixed")
	if !slices.Equal(k.Models, []string{"devin/swe-2-1"}) || !slices.Equal(k.Accounts, []string{"zed/!z2"}) {
		t.Errorf("unticked: models %v, accounts %v", k.Models, k.Accounts)
	}
	if who, ok := Authenticate(Prefix + "mixed-secret-00000000"); !ok || who.Allows("claude/claude-opus-4-8") || !who.Allows("devin/swe-2-1") {
		t.Errorf("unticked key still reaches claude: %+v", who.Models)
	}
	if k := reachMap(t, "claude")["mixed"]; k.Reach != ReachNone {
		t.Errorf("unticked key reads as reaching claude: %+v", k)
	}

	// through a group: refused, nothing written
	if k := reachMap(t, "kimi")["grouped"]; k.Reach != ReachWhole {
		t.Fatalf("a group's account's provider: %+v", k)
	}
	err := SetProviderKeys("kimi", nil, []string{"grouped"}, provs, testGroups)
	if err == nil || !strings.Contains(err.Error(), "account group") {
		t.Fatalf("untick through a group: %v", err)
	}
	if k := keyByID(t, "grouped"); !slices.Equal(k.Models, []string{"devin/swe-2-1"}) || !slices.Equal(k.Accounts, []string{"@g1"}) {
		t.Errorf("a refused untick changed the key: %+v", k)
	}
}

// A key's model names are checked against what a request reads: the
// models its account groups' providers give it beside its own models,
// and nothing past them.
func TestAliasesReadAccountGroups(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := saveGroups([]AccountGroup{{ID: "g1", Name: "team", Accounts: []string{"claude/a1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := save([]Key{{ID: "k", Name: "k", Secret: Prefix + "k-secret-000000000000", Models: []string{"devin/swe-2-1"}, Accounts: []string{"@g1"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("aliases-key", Change{Key: "k", Aliases: map[string]string{"opus": "claude/claude-opus-4-8", "swe": "devin/swe-2-1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("aliases-key", Change{Key: "k", Aliases: map[string]string{"gpt": "codex/gpt-5.5"}}); err == nil {
		t.Error("a name for a model the key may not use was kept")
	}
}
