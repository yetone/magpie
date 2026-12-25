package provider

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// nameSub saves name as the subscription id's display name, as the
// editor's Save does: the provider it has, with that one field changed.
func nameSub(t *testing.T, id, name string) error {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	in := *p
	in.DisplayName = name
	return Save(in)
}

// shownAs is the name the lists give the provider id, and its own.
func shownAs(t *testing.T, id string) (name, vendor string) {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return p.Shown(), p.Name
}

// VIDDsys39 on X: a subscription's vendor name is long beside a model in an
// agent's list. The user's own short name for it stands for it in the lists:
// magpie's own, its models' labels, its usage card and its other accounts.
// Its Name, which what a model reads says, and its id, which routing and
// records go by, are the vendor's still.
func TestSubscriptionDisplayName(t *testing.T) {
	home := signIn(t)
	rememberLogins(true)
	codexSignIn(t, home, "work@example.com", "r-work")
	rememberLogins(true)
	if err := SetLoginOn("codex", "me@example.com", true); err != nil {
		t.Fatal(err)
	}
	vendor, was := shownAs(t, "codex")
	if vendor == "" || was != vendor {
		t.Fatalf("unnamed: %q, vendor %q", vendor, was)
	}
	entry := func() Entry {
		t.Helper()
		es, _ := CatalogFor("pi")
		for _, e := range es {
			if e.ID == "codex/gpt-5.5" {
				return e
			}
		}
		t.Fatalf("codex/gpt-5.5 isn't listed: %d entries", len(es))
		return Entry{}
	}
	if l := LabelsFor("pi", []Entry{entry()})[0]; !strings.Contains(l, vendor) {
		t.Fatalf("label %q doesn't say %q", l, vendor)
	}

	if err := nameSub(t, "codex", "  C \t X "); err != nil {
		t.Fatal(err)
	}
	if n, v := shownAs(t, "codex"); n != "C X" || v != vendor {
		t.Fatalf("shown as %q, vendor %q", n, v)
	}
	p, _ := Find("codex")
	if p.ID != "codex" {
		t.Fatalf("id is now %q", p.ID)
	}
	if l := LabelsFor("pi", []Entry{entry()})[0]; !strings.Contains(l, "C X") || strings.Contains(l, vendor) {
		t.Errorf("label %q, want C X and not %q", l, vendor)
	}
	also := p.AlsoOn()
	if len(also) != 1 || also[0].Shown() != "C X" || also[0].Name != vendor {
		t.Errorf("its other account: %d, %+v", len(also), also)
	}
	cards := withKeyNames([]SubscriptionQuota{
		{Provider: "codex", Name: vendor}, {Provider: "copilot", Name: "GitHub Copilot"},
		{Provider: "codex", Name: vendor, From: "office"},
	})
	if cards[0].Name != "C X" || cards[1].Name != "GitHub Copilot" || cards[2].Name != vendor {
		t.Errorf("usage cards named %q, %q, another computer's %q", cards[0].Name, cards[1].Name, cards[2].Name)
	}

	// a save of something else keeps it, one of the vendor's name or of
	// nothing gives the vendor's back
	for _, back := range []string{vendor, ""} {
		if err := nameSub(t, "codex", "CX"); err != nil {
			t.Fatal(err)
		}
		q, _ := Find("codex")
		in := *q
		in.Affinity = "session"
		if err := Save(in); err != nil {
			t.Fatal(err)
		}
		if n, _ := shownAs(t, "codex"); n != "CX" {
			t.Errorf("after another setting's save it's %q", n)
		}
		if err := nameSub(t, "codex", back); err != nil {
			t.Fatal(err)
		}
		if n, v := shownAs(t, "codex"); n != vendor || v != vendor || ownStored().picks["codex"].DisplayName != "" {
			t.Errorf("named %q: shown %q, vendor %q, stored %q", back, n, v, ownStored().picks["codex"].DisplayName)
		}
	}
}

// A subscription's other accounts that are made apart from the first
// (Copilot's, a plugin's) go by the display name too: on in routing, and
// in the list a test picks one from, one turned off included.
func TestDisplayNameOnOtherAccounts(t *testing.T) {
	signIn(t)
	for _, u := range []string{"hubot", "mona"} {
		if err := addCopilotLogin(u, "Pro", "gho_"+u, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetLoginOn("copilot", "mona", false); err != nil {
		t.Fatal(err)
	}
	vendor, _ := shownAs(t, "copilot")
	if err := nameSub(t, "copilot", "GH"); err != nil {
		t.Fatal(err)
	}
	p, _ := Find("copilot")
	also := p.AlsoOn()
	if len(also) != 1 || also[0].Account.User != "hubot" || also[0].Shown() != "GH" || also[0].Name != vendor {
		t.Errorf("also on: %d, %+v", len(also), also)
	}
	all := p.testAccounts()
	if len(all) != 3 {
		t.Fatalf("%d accounts to test, want 3", len(all))
	}
	for _, a := range all {
		if a.Shown() != "GH" || a.Name != vendor {
			t.Errorf("%s to test is named %q, vendor %q", a.Account.User, a.Shown(), a.Name)
		}
	}
}

// Two providers never look the same: a name another goes by, its own or
// its vendor's, is refused, and one taken later isn't shown.
func TestDisplayNameTaken(t *testing.T) {
	signIn(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example/v1"}); err != nil {
		t.Fatal(err)
	}
	copilot, _ := shownAs(t, "copilot")
	vendor, _ := shownAs(t, "codex")
	if err := nameSub(t, "copilot", "GH"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"relay", "RELAY", "gh", strings.ToUpper(copilot)} {
		if err := nameSub(t, "codex", n); !errors.Is(err, ErrDisplayNameTaken) {
			t.Errorf("%q: %v, want it refused", n, err)
		}
	}
	if n, _ := shownAs(t, "codex"); n != vendor {
		t.Fatalf("a refused name is shown: %q", n)
	}

	if err := nameSub(t, "codex", "CX"); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "other", Name: "cx", Key: "k", Chat: "https://other.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if n, v := shownAs(t, "codex"); n != vendor || v != vendor {
		t.Fatalf("beside a provider named cx it's %q (vendor %q)", n, v)
	}
	// and its other settings can be saved still
	if err := nameSub(t, "codex", "CX"); err != nil {
		t.Fatalf("a save with the name it has: %v", err)
	}
	if err := Delete("other"); err != nil {
		t.Fatal(err)
	}
	if n, _ := shownAs(t, "codex"); n != "CX" {
		t.Fatalf("free again, it's %q", n)
	}
}

// A provider of keys is named by its Name alone, and a backup carries a
// subscription's display name to another computer.
func TestDisplayNameKeptWhereItBelongs(t *testing.T) {
	signIn(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", DisplayName: "R", Key: "k", Chat: "https://relay.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("relay"); p.Shown() != "Relay" || p.DisplayName != "" {
		t.Errorf("a provider of keys: %q, display name %q", p.Shown(), p.DisplayName)
	}
	if err := nameSub(t, "codex", "CX"); err != nil {
		t.Fatal(err)
	}
	kept, err := Stored() // what a backup writes
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(kept)
	home := signIn(t)
	if n, _ := shownAs(t, "codex"); n == "CX" {
		t.Fatalf("the second computer (%s) has it already", filepath.Base(home))
	}
	var back []Provider
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Restore(back); err != nil {
		t.Fatal(err)
	}
	if n, _ := shownAs(t, "codex"); n != "CX" {
		t.Errorf("after the backup it's %q", n)
	}
}
