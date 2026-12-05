package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// quentin_hsu on X: the account lists of magpie provider account-* name
// an account by the name the user gave it, the vendor's beside it, and
// the commands still take either.
func TestAccountLabelsNameARenamedAccount(t *testing.T) {
	p := pluginAccountSettingsFixture(t, "")
	accounts := p.AccountIDs()
	if err := provider.SetAccountName(p.ID, accounts[1].User, "Team spare"); err != nil {
		t.Fatal(err)
	}
	q, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	label := accountLabels(*q)
	if l := label[accounts[1].User]; !strings.HasPrefix(l, "Team spare ") || !strings.Contains(l, accounts[1].User) {
		t.Fatalf("named account labelled %q", l)
	}
	if l := label[accounts[0].User]; strings.Contains(l, "Team spare") {
		t.Fatalf("the other account labelled %q", l)
	}
	if got := shownAccount(p.ID, accounts[1].User); got != "Team spare ("+accounts[1].User+")" {
		t.Fatalf("shownAccount %q", got)
	}
	if got := shownAccount(p.ID, accounts[0].User); strings.Contains(got, "Team spare") {
		t.Fatalf("an unnamed account shown as %q", got)
	}
	// a key by its name, its mask and fingerprint beside it
	k := provider.KeyInfo{ID: "0123456789", Name: "team", Masked: "sk-…7890"}
	if l := keyLabel(k); !strings.HasPrefix(l, "team ") || !strings.Contains(l, "sk-…7890") {
		t.Fatalf("named key labelled %q", l)
	}
	k.Name = ""
	if l := keyLabel(k); !strings.HasPrefix(l, "sk-…7890 ") {
		t.Fatalf("unnamed key labelled %q", l)
	}
}
