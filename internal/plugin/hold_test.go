package plugin

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// The plugin check's hold (WithHold, gandli on X): an add of a plugin not
// installed before asks it about the folder it got, after the fetch and
// before the plugin is listed or loaded. Held, it is not listed, Add says
// so with a *CheckHeld, and a folder of the user's own is left as it is.
// Another add of one installed already isn't asked.
func TestAddHeld(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	var asked []string
	why := errors.New("it warns")
	hold := func(target string) error { asked = append(asked, target); return why }
	_, err := Add(WithHold(ctx, hold), abs)
	var h *CheckHeld
	if !errors.As(err, &h) || !errors.Is(err, why) {
		t.Fatalf("Add = %v, want held", err)
	}
	if len(asked) != 1 || asked[0] != Target(abs) {
		t.Fatalf("asked about %q, want %q", asked, Target(abs))
	}
	if l := Load().Plugins; len(l) != 0 {
		t.Fatalf("listed though held: %+v", l)
	}
	if _, err := statAt(abs, abs); err != nil {
		t.Fatalf("the user's folder: %v", err)
	}

	// let through, it is listed; added again, it isn't asked
	if _, err := Add(WithHold(ctx, func(string) error { return nil }), abs); err != nil {
		t.Fatal(err)
	}
	if l := Load().Plugins; len(l) != 1 || l[0].Spec != abs {
		t.Fatalf("listed: %+v", l)
	}
	asked = nil
	if _, err := Add(WithHold(ctx, hold), abs); err != nil || len(asked) != 0 {
		t.Fatalf("again: %v, asked %q", err, asked)
	}
}
