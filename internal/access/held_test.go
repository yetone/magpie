package access

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
)

// A request asks Named some ten times. The key store is looked at once for
// it: one another process writes is seen by the next request, magpie's own
// at once.
func TestNamedLooksOnceARequest(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const own, other = "cpa-family-key-0042", "cpa-family-key-004200"
	if _, err := Update("add-key", Change{Name: "Family", Secret: own}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	done := filememo.Hold()
	defer done()
	if !Named(own) || Named(other) {
		t.Fatal("before")
	}
	// another magpie takes the keys away
	if err := os.Rename(Path(), Path()+".away"); err != nil {
		t.Fatal(err)
	}
	if !Named(own) {
		t.Fatal("looked at the store again within the request")
	}
	next := filememo.Hold()
	defer next()
	if Named(own) {
		t.Fatal("the next request goes by the keys as they were")
	}
	// another magpie's keys, of another size at the same time, and of the
	// same size at another
	const alike = "cpa-family-key-0043"
	at := time.Now().Add(-time.Hour)
	for i, k := range []string{own, other, own, alike} {
		if err := os.WriteFile(Path(), bytes.Replace(b, []byte(own), []byte(k), 1), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(Path(), at, at.Add(time.Duration(i/3)*time.Second)); err != nil {
			t.Fatal(err)
		}
		done := filememo.Hold()
		if !Named(k) || k != own && Named(own) {
			t.Fatalf("%d: %q isn't the key named", i, k)
		}
		done()
	}
	// back, and another key added by this magpie: named at once
	if err := os.WriteFile(Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("add-key", Change{Name: "Other", Secret: other}); err != nil {
		t.Fatal(err)
	}
	if !Named(own) || !Named(other) {
		t.Fatal("magpie's own key isn't named at once")
	}
}
