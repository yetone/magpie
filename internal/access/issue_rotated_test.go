package access

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A key is rotated because its old value got out. Whoever had it could
// have issued keys under it, good for up to 30 days: they end with it,
// and say why; the key itself, and what its new value issues, go on.
func TestIssuedKeysEndWhenTheirIssuerIsRotated(t *testing.T) {
	rotate := func(c Change) func(*testing.T, string) string {
		return func(t *testing.T, id string) string {
			t.Helper()
			c.Key = id
			secret, err := Update("rotate-key", c)
			if err != nil {
				t.Fatal(err)
			}
			return secret
		}
	}
	for _, c := range []struct {
		name    string
		sharing bool // the sharing key, which the user let issue
		older   bool // issued by a magpie that didn't write down the value
		rotate  func(*testing.T, string) string
	}{
		{name: "a new value", rotate: rotate(Change{})},
		{name: "a value of one's own", rotate: rotate(Change{Secret: "chosen-by-the-owner-1234"})},
		{name: "issued by an older magpie", older: true, rotate: rotate(Change{})},
		{name: "the sharing key's new key", sharing: true, rotate: func(t *testing.T, id string) string {
			t.Helper()
			if err := ConfigureLAN(true, true); err != nil {
				t.Fatal(err)
			}
			secret, err := Update("copy-key", Change{Key: id})
			if err != nil {
				t.Fatal(err)
			}
			return secret
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			clockAt(t, time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC))
			if c.sharing {
				if err := ConfigureLAN(true, false); err != nil {
					t.Fatal(err)
				}
			} else {
				addKey(t, "Orchestrator")
			}
			other, _ := addKey(t, "Another orchestrator")
			keys, err := List()
			if err != nil {
				t.Fatal(err)
			}
			id := keys[0].ID
			for _, k := range []string{id, other} {
				if _, err := Update("issuer-key", Change{Key: k, Issues: true}); err != nil {
					t.Fatal(err)
				}
			}
			issue := func(by string) Issued {
				t.Helper()
				k, err := IssueKey(Issue{TTL: MaxTTL, Issuer: by})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := Check(k.Key); err != nil {
					t.Fatal("a key just issued is refused:", err)
				}
				return k
			}
			old, theirs, mine := issue(id), issue(other), issue("")
			if c.older {
				mu.Lock()
				keys, err := load()
				for i := range keys {
					keys[i].IssuerSum = ""
				}
				if err == nil {
					err = save(keys)
				}
				mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := Check(old.Key); err != nil {
					t.Fatal("an older magpie's issued key is refused before its issuer was rotated:", err)
				}
			}
			// what doesn't change the value ends nothing
			if _, err := Update("rename-key", Change{Key: id, Name: "Renamed"}); err != nil {
				t.Fatal(err)
			}
			if _, err := Check(old.Key); err != nil {
				t.Fatal("renaming the issuer ended the key it issued:", err)
			}

			secret := c.rotate(t, id)

			_, err = Check(old.Key)
			var why *Refused
			if !errors.As(err, &why) || !strings.Contains(why.Why, "rotated") {
				t.Fatalf("a key issued under the old value still works after it was rotated: %v", err)
			}
			if On(old.ID) {
				t.Fatal("the key it issued still reads as on")
			}
			if who, err := Check(secret); err != nil || who.KeyID != id {
				t.Fatal("the new value is refused:", err)
			}
			for _, k := range []Issued{theirs, mine, issue(id)} {
				if _, err := Check(k.Key); err != nil {
					t.Fatalf("%s, not issued under the old value, is refused: %v", k.Name, err)
				}
			}
			// told to nobody: no page or command shows it
			keys, err = List()
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range keys {
				if k.IssuerSum != "" || k.Secret != "" {
					t.Fatal("a list of the keys tells their secret's sum:", k.Name)
				}
			}
		})
	}
}
