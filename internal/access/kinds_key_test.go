package access

import (
	"strings"
	"testing"
)

// hanzai on Discord: a key can be set to have its /v1/models list image
// and video models too (Key.Kinds), for an app that can't ask for them,
// but never the sharing key, which this computer's own agents are given.
func TestKindsKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	plainID, plain := addKey(t, "plain")
	if who, ok := Authenticate(plain); !ok || who.Kinds {
		t.Fatal("a new key lists every kind")
	}
	for _, on := range []bool{true, false, true} {
		if _, err := Update("kinds-key", Change{Key: plainID, Kinds: on}); err != nil {
			t.Fatal(on, err)
		}
		if who, _ := Authenticate(plain); who.Kinds != on {
			t.Errorf("kinds %v: Kinds %v", on, who.Kinds)
		}
	}

	if err := ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	keys, _ := List()
	for _, k := range keys {
		if k.LAN {
			if _, err := Update("kinds-key", Change{Key: k.ID, Kinds: true}); err == nil || !strings.Contains(err.Error(), "sharing key") {
				t.Errorf("the sharing key was set to list every kind: %v", err)
			}
			if _, err := Update("kinds-key", Change{Key: k.ID, Kinds: false}); err != nil {
				t.Errorf("the sharing key can't be set back to chat models: %v", err)
			}
		}
	}
	if who, _ := Authenticate(LANSecret()); who.Kinds {
		t.Error("the sharing key lists every kind")
	}
}
