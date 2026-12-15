package gui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A routing group's account list says each account's user as its plan
// card names it (SubscriptionQuota.User), the case it was signed in with
// kept: the Routing page ties a card to the account a group is held to by
// it, and draws the group's plan bar from those alone (abcd___1 on
// Discord: a group held to one of a provider's accounts had a bar of all
// of them). A key has its name there, its card tied by its KeyID.
func TestGroupAccountsSayTheirUser(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	p := provider.Provider{ID: "zc", Name: "ZCode", Account: &provider.Account{Agent: "zc", User: "A1@Example.com", Plan: "Start Plan"}}
	refs := p.AccountIDs()
	if len(refs) != 1 {
		t.Fatalf("zc's accounts: %+v", refs)
	}
	a := groupAccount(p, refs[0])
	if a.ID != "zc/"+refs[0].ID || a.User != "A1@Example.com" || !a.Account || a.Key || a.Plan != "Start Plan" {
		t.Fatalf("zc's account: %+v", a)
	}
	b, _ := json.Marshal(a)
	if !strings.Contains(string(b), `"user":"A1@Example.com"`) {
		t.Fatalf("on the wire: %s", b)
	}

	k := provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sk-one", Keys: []provider.KeyAccount{{Key: "sk-two", Name: "Two"}}}
	if err := provider.Save(k); err != nil {
		t.Fatal(err)
	}
	got := groupAccounts(nil)["relay"]
	if len(got) != 2 || got[1].ID != "relay/"+provider.KeyID("sk-two") || got[1].User != "Two" || !got[1].Key || got[1].Account {
		t.Fatalf("relay's keys: %+v", got)
	}
}
