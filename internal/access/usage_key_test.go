package access

import (
	"strings"
	"testing"
	"time"
)

func usageOn(t *testing.T, secret string) bool {
	t.Helper()
	who, ok := Authenticate(secret)
	if !ok {
		t.Fatal("the key isn't taken")
	}
	return who.Usage
}

// #6211: a key can be let show this computer's usage on another one, but
// only a key the user made for it, and only by the user here: never the
// sharing key, a read-only or Browser key, nor an issued one.
func TestUsageKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	plainID, plain := addKey(t, "plain")
	_, other := addKey(t, "other")
	if usageOn(t, plain) {
		t.Fatal("a new key may see the usage")
	}
	for _, on := range []bool{true, false, true} {
		if _, err := Update("usage-key", Change{Key: plainID, Usage: on}); err != nil {
			t.Fatal(on, err)
		}
		if usageOn(t, plain) != on {
			t.Errorf("usage %v isn't what the key got", on)
		}
		if usageOn(t, other) {
			t.Error("another key got it too")
		}
	}

	// read-only takes it away, and is refused it
	if _, err := Update("access-key", Change{Key: plainID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if usageOn(t, plain) {
		t.Error("a key made read-only kept it")
	}
	if _, err := Update("usage-key", Change{Key: plainID, Usage: true}); err == nil {
		t.Error("a read-only key was given it")
	}
	if _, err := Update("access-key", Change{Key: plainID}); err != nil {
		t.Fatal(err)
	}
	if usageOn(t, plain) {
		t.Error("full access again brought it back")
	}

	// the extension's key
	if _, err := Update("add-key", Change{Name: "ext", Browser: true}); err != nil {
		t.Fatal(err)
	}
	keys, _ := List()
	if _, err := Update("usage-key", Change{Key: keys[len(keys)-1].ID, Usage: true}); err == nil {
		t.Error("the extension's key was given it")
	}

	// the sharing key, given to every agent that reaches magpie
	if err := ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	keys, _ = List()
	for _, k := range keys {
		if k.LAN {
			if _, err := Update("usage-key", Change{Key: k.ID, Usage: true}); err == nil || !strings.Contains(err.Error(), "sharing key") {
				t.Errorf("the sharing key was given it: %v", err)
			}
		}
	}
	if usageOn(t, LANSecret()) {
		t.Error("the sharing key has it")
	}

	// an issued key, even when its issuer has it
	issuerID, _ := addKey(t, "issuer")
	if _, err := Update("usage-key", Change{Key: issuerID, Usage: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("issuer-key", Change{Key: issuerID, Issues: true}); err != nil {
		t.Fatal(err)
	}
	k, err := IssueKey(Issue{Name: "sandbox", TTL: time.Hour, Issuer: issuerID})
	if err != nil {
		t.Fatal(err)
	}
	if usageOn(t, k.Key) {
		t.Error("an issued key has it")
	}
	keys, _ = List()
	for _, key := range keys {
		if key.Issuer != "" {
			if _, err := Update("usage-key", Change{Key: key.ID, Usage: true}); err == nil || !strings.Contains(err.Error(), "issued") {
				t.Errorf("an issued key was given it: %v", err)
			}
		}
	}
}

// The file saying so doesn't let a key that can't hold it: usageOf.
func TestUsageOfWhateverTheFileSays(t *testing.T) {
	for name, k := range map[string]Key{
		"read-only": {ReadOnly: true}, "browser": {Browser: true}, "issued": {Issuer: "x"},
		"expiring": {Expires: time.Now().Add(time.Hour)}, "sharing": {LAN: true},
	} {
		k.Usage = true
		if usageOf(k) {
			t.Errorf("a %s key may see the usage", name)
		}
	}
	if !usageOf(Key{Usage: true}) || usageOf(Key{}) {
		t.Error("a key of the user's own has it as they set it")
	}
}

// A backup and a sync carry the keys, never which of them may show this
// computer's usage: a key that comes from elsewhere has it off, whatever
// the file it came in says, and one that has it on here keeps it, unless
// its secret is another.
func TestUsageKeyStaysHere(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	onID, on := addKey(t, "on")
	_, off := addKey(t, "off")
	changedID, _ := addKey(t, "changed")
	for _, id := range []string{onID, changedID} {
		if _, err := Update("usage-key", Change{Key: id, Usage: true}); err != nil {
			t.Fatal(err)
		}
	}
	keys, err := Export()
	if err != nil {
		t.Fatal(err)
	}
	for i := range keys {
		if keys[i].Usage {
			t.Errorf("%s went out with it on", keys[i].Name)
		}
		if keys[i].ID == changedID {
			keys[i].Secret = "mgp_" + strings.Repeat("c", 32)
		}
	}
	// as a file someone wrote, or a later magpie's, might have it
	said := append([]Key(nil), keys...)
	for i := range said {
		said[i].Usage = true
	}
	said = append(said, Key{ID: "from-elsewhere", Name: "from elsewhere", Secret: "mgp_" + strings.Repeat("e", 32), Usage: true})
	for name, in := range map[string][]Key{"as exported": keys, "saying it is on": said} {
		if err := Restore(in); err != nil {
			t.Fatal(name, err)
		}
		got, err := List()
		if err != nil || len(got) != len(in) {
			t.Fatal(name, got, err)
		}
		for _, k := range got {
			if k.Usage != (k.ID == onID) {
				t.Errorf("%s: %s has it %v", name, k.Name, k.Usage)
			}
		}
		if !usageOn(t, on) || usageOn(t, off) {
			t.Errorf("%s: what the user set here isn't what is kept", name)
		}
	}
	// another computer, which has none of them
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Restore(said); err != nil {
		t.Fatal(err)
	}
	if usageOn(t, on) {
		t.Error("a key had it on where it was only brought")
	}
}
