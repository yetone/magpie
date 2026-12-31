package access

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A key that names accounts and no model may use only its accounts'
// providers' models (Linka on Discord); one that lists models keeps
// them, and one that lists neither uses every model. Models and accounts
// together hold each provider apart (mayne_wong on X): a picked account's
// provider is the key's unless its models narrow that provider.
func TestHeldModels(t *testing.T) {
	for _, c := range []struct {
		models, accounts, want []string
	}{
		{nil, nil, nil},
		{nil, []string{"codex/acct-1", "CODEX/acct-2", "relay/abc"}, []string{"codex/*", "relay/*"}},
		// models alone, or beside accounts kept out only: those, exactly
		{[]string{"openai/gpt-5", "group/fast"}, nil, []string{"openai/gpt-5", "group/fast"}},
		{[]string{"openai/gpt-5"}, []string{"codex/!acct-1"}, []string{"openai/gpt-5"}},
		// mayne_wong on X: a Claude account and Devin's swe-2-1 is every
		// Claude model on that account and swe-2-1
		{[]string{"devin/swe-2-1"}, []string{"claude/acct-1"}, []string{"devin/swe-2-1", "claude/*"}},
		{[]string{"openai/gpt-5"}, []string{"codex/acct-1", "Codex/acct-2", "relay/!k"}, []string{"openai/gpt-5", "codex/*"}},
		// a routing group may hold any provider's models: beside one no
		// account adds its provider (falconzyx, #12105)
		{[]string{"group/fast"}, []string{"codex/acct-1"}, []string{"group/fast"}},
		{[]string{"GROUP/fast"}, []string{"codex/acct-1"}, []string{"GROUP/fast"}},
		{[]string{"group/*"}, []string{"codex/acct-1"}, []string{"group/*"}},
		{[]string{"auto/claude-opus-5-6"}, []string{"claude/acct-1"}, []string{"auto/claude-opus-5-6"}},
		{[]string{"openai/gpt-5", "group/fast"}, []string{"codex/acct-1"}, []string{"openai/gpt-5", "group/fast"}},
		{[]string{"group/fast", "codex/*"}, []string{"codex/acct-1"}, []string{"group/fast", "codex/*"}},
		// a Remote magpie's groups are of its own providers' models
		{[]string{"office/group/fast"}, []string{"office/codex/acct-1"}, []string{"office/group/fast"}},
		{[]string{"office/auto/gpt-5"}, []string{"Office/codex/acct-1"}, []string{"office/auto/gpt-5"}},
		{[]string{"office/group/fast"}, []string{"codex/acct-1"}, []string{"office/group/fast", "codex/*"}},
		// a model of the account's provider narrows it alone
		{[]string{"claude/claude-opus-4-8", "devin/swe-2-1"}, []string{"Claude/acct-1", "zed/acct-2"}, []string{"claude/claude-opus-4-8", "devin/swe-2-1", "zed/*"}},
		{[]string{"CLAUDE/*"}, []string{"claude/acct-1"}, []string{"CLAUDE/*"}},
		// a Remote magpie's account is its provider "<remote>/<provider>"'s
		{[]string{"openai/gpt-5"}, []string{"office/codex/acct-1"}, []string{"openai/gpt-5", "office/codex/*"}},
		{[]string{"office/codex/gpt-5.5"}, []string{"office/codex/acct-1"}, []string{"office/codex/gpt-5.5"}},
		// a pattern that may name any provider's models adds none
		{[]string{"re:^gpt-"}, []string{"codex/acct-1"}, []string{"re:^gpt-"}},
		{[]string{"*/gpt-5"}, []string{"codex/acct-1"}, []string{"*/gpt-5"}},
		{[]string{"*"}, []string{"codex/acct-1"}, []string{"*"}},
		{[]string{"office/*-mini"}, []string{"office/codex/acct-1"}, []string{"office/*-mini"}},
		{[]string{"openai/*"}, []string{"codex/acct-1"}, []string{"openai/*", "codex/*"}},
		// held to no model, or an account group gone: no wider
		{[]string{NoModels}, []string{"codex/acct-1"}, []string{NoModels}},
		{[]string{"openai/gpt-5"}, []string{heldToNothing}, []string{"openai/gpt-5"}},
	} {
		if got := HeldModels(c.models, c.accounts); !slices.Equal(got, c.want) {
			t.Errorf("HeldModels(%v, %v) = %v, want %v", c.models, c.accounts, got, c.want)
		}
	}
	who := Identity{Models: HeldModels(nil, []string{"codex/acct-1"}), Accounts: []string{"codex/acct-1"}}
	if !who.Allows("codex/gpt-5.5") || who.Allows("anthropic/claude-opus-4-8") || who.Allows("group/any") {
		t.Fatal("an account-only key's models", who.Models)
	}
	// the reporter's key: Claude served, the other Devin models not,
	// and with swe-2-1 gone the key keeps Claude's
	for _, ms := range [][]string{{"devin/swe-2-1"}, {"devin/gone"}} {
		who := Identity{Models: HeldModels(ms, []string{"claude/acct-1"}), Accounts: []string{"claude/acct-1"}}
		if !who.Allows("claude/claude-opus-4-8") || who.Allows("devin/swe-1-6") || who.Allows("codex/gpt-5.5") || who.Allows("group/any") {
			t.Errorf("%v: %v", ms, who.Models)
		}
		if !who.AllowsAccount("claude", "acct-1") || who.AllowsAccount("claude", "acct-2") {
			t.Errorf("%v: the Claude account no longer holds Claude", ms)
		}
	}
}

// falconzyx, #12105: a key given two of the groups magpie finds and one of
// the user's own, held to a Claude and a Codex account, was let ask for
// every Claude and Codex model by its own name, and for every group of
// them. It may use what it lists, on those accounts, and a key it issues
// gets no more.
func TestGroupsBesideAccountsWidenNoKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC))
	id, secret := "shared", Prefix+"shared-secret-0000000"
	lists := []string{"auto/claude-opus-5-6", "auto/claude-sonnet-5-6", "group/chatgpt"}
	if err := save([]Key{{ID: id, Name: "Shared", Secret: secret, Models: lists, Accounts: []string{"claude/acct-1", "codex/acct-2"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("issuer-key", Change{Key: id, Issues: true}); err != nil {
		t.Fatal(err)
	}
	issued, err := IssueKey(Issue{TTL: time.Hour, Issuer: id})
	if err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string]string{"the key": secret, "one it issued": issued.Key} {
		who, ok := Authenticate(secret)
		if !ok {
			t.Fatal(name, "is not taken")
		}
		for _, m := range lists {
			if !who.Allows(m) {
				t.Errorf("%s may not use %s, which it lists", name, m)
			}
		}
		for _, m := range []string{"auto/claude-fable-5-2", "claude/claude-opus-5-6", "codex/gpt-6.3-astra", "group/other"} {
			if who.Allows(m) {
				t.Errorf("%s may use %s, which it doesn't list: %v", name, m, who.Models)
			}
		}
		if !who.AllowsAccount("claude", "acct-1") || who.AllowsAccount("claude", "acct-9") || who.AllowsAccount("codex", "acct-1") {
			t.Errorf("%s is no longer held to its accounts", name)
		}
	}
	if _, err := IssueKey(Issue{TTL: time.Hour, Issuer: id, Models: []string{"codex/gpt-6.3-astra"}}); err == nil {
		t.Error("a key issued a model it doesn't list")
	}
}

// A provider of the user's own named "auto", saved before magpie kept that
// id for the groups it finds, is a provider like any other: its models
// name no group, so another provider's account adds that provider.
func TestProviderNamedAutoIsNoGroup(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(provider.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[{"id":"auto","name":"Auto","key":"k","chat":"http://127.0.0.1:1/v1","models":["m1"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := HeldModels([]string{"auto/m1"}, []string{"codex/acct-1"}), []string{"auto/m1", "codex/*"}; !slices.Equal(got, want) {
		t.Errorf("HeldModels = %v, want %v", got, want)
	}
	if got, want := HeldModels([]string{"auto/m1"}, []string{"auto/k"}), []string{"auto/m1"}; !slices.Equal(got, want) {
		t.Errorf("HeldModels = %v, want %v", got, want)
	}
}
