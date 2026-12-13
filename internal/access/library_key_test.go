package access

import (
	"strings"
	"testing"
	"time"
)

// new_niu_ma on X: a key can be let write the Library through the
// management API, apart from managing magpie, and only a key the user made
// for it, by the user.
func TestLibraryKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	plainID, plain := addKey(t, "plain")
	if who, ok := Authenticate(plain); !ok || who.Library != "" {
		t.Fatalf("a new key has Library %q", who.Library)
	}
	if _, err := Update("library-key", Change{Key: plainID, Library: "sometimes"}); err == nil {
		t.Fatal("an unknown level was taken")
	}
	// in this order, so the key ends with none
	for _, c := range []struct{ in, want string }{{"local", AdminLocal}, {"any", AdminAny}, {"off", ""}} {
		if _, err := Update("library-key", Change{Key: plainID, Library: c.in}); err != nil {
			t.Fatal(c.in, err)
		}
		if who, _ := Authenticate(plain); who.Library != c.want || who.Admin != "" {
			t.Errorf("library %s: Library %q Admin %q, want %q and none", c.in, who.Library, who.Admin, c.want)
		}
	}
	// managing magpie doesn't give it
	if _, err := Update("admin-key", Change{Key: plainID, Admin: "any"}); err != nil {
		t.Fatal(err)
	}
	if who, _ := Authenticate(plain); who.Library != "" {
		t.Errorf("Admin gave Library %q", who.Library)
	}

	// read-only: refused, and read-only takes the level away
	if _, err := Update("library-key", Change{Key: plainID, Library: "any"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("access-key", Change{Key: plainID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if who, _ := Authenticate(plain); who.Library != "" {
		t.Error("a key made read-only kept Library")
	}
	if _, err := Update("library-key", Change{Key: plainID, Library: "local"}); err == nil {
		t.Error("a read-only key was given Library")
	}

	// the extension's key
	if _, err := Update("add-key", Change{Name: "ext", Browser: true}); err != nil {
		t.Fatal(err)
	}
	keys, _ := List()
	if _, err := Update("library-key", Change{Key: keys[len(keys)-1].ID, Library: "local"}); err == nil {
		t.Error("the extension's key was given Library")
	}

	// the sharing key, given to every agent that reaches magpie
	if err := ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	keys, _ = List()
	for _, k := range keys {
		if k.LAN {
			if _, err := Update("library-key", Change{Key: k.ID, Library: "any"}); err == nil || !strings.Contains(err.Error(), "sharing key") {
				t.Errorf("the sharing key was given Library: %v", err)
			}
		}
	}
	if who, _ := Authenticate(LANSecret()); who.Library != "" {
		t.Error("the sharing key has Library")
	}

	// an issued key, even when the file says otherwise
	issuerID, _ := addKey(t, "issuer")
	if _, err := Update("library-key", Change{Key: issuerID, Library: "any"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("issuer-key", Change{Key: issuerID, Issues: true}); err != nil {
		t.Fatal(err)
	}
	k, err := IssueKey(Issue{Name: "sandbox", TTL: time.Hour, Issuer: issuerID})
	if err != nil {
		t.Fatal(err)
	}
	if who, ok := Authenticate(k.Key); !ok || who.Library != "" {
		t.Errorf("an issued key has Library %q", who.Library)
	}
	keys, _ = List()
	for _, key := range keys {
		if key.Issuer != "" {
			if _, err := Update("library-key", Change{Key: key.ID, Library: "any"}); err == nil || !strings.Contains(err.Error(), "issued") {
				t.Errorf("an issued key was given Library: %v", err)
			}
		}
	}

	// what the file says is read through libraryOf: a read-only or an
	// expiring key written with it, by hand or by an older magpie, has none
	roID, ro := addKey(t, "ro")
	expID, exp := addKey(t, "expiring")
	keys, err = load()
	if err != nil {
		t.Fatal(err)
	}
	for i := range keys {
		switch keys[i].ID {
		case roID:
			keys[i].ReadOnly, keys[i].Library = true, AdminAny
		case expID:
			keys[i].Expires, keys[i].Library = time.Now().Add(time.Hour), AdminAny
		}
	}
	if err := save(keys); err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string]string{"read-only": ro, "expiring": exp} {
		if who, ok := Authenticate(secret); !ok || who.Library != "" {
			t.Errorf("a %s key written with Library has %q (%v)", name, who.Library, ok)
		}
	}
}
