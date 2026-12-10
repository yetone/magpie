package plugin

import (
	"context"
	"strings"
	"testing"
)

// A withdrawn package (Antigravity's, owner 11-15) is given to nobody new:
// Add turns it away before anything is installed, however its package is
// written, and says what to use instead: agy-tui, the only plugin magpie
// suggests for Antigravity (the owner, 12-11), not agy-cli, which npm
// doesn't have. A user who has it listed
// keeps it (an update, or an add over it), a move of the user's own
// accounts may install it, and WithdrawnKept names it for the page's
// notice only while it is listed.
func TestWithdrawnGivenToNobodyNew(t *testing.T) {
	storeSandbox(t)
	const pkg = "@magpie-community/opencode-antigravity-auth"
	ctx := context.Background()
	for _, spec := range []string{pkg, pkg + "@0.1.18", "npm:" + pkg} {
		_, err := Add(ctx, spec)
		if err == nil || !strings.Contains(err.Error(), "@magpie-community/opencode-agy-tui-auth") || strings.Contains(err.Error(), "agy-cli") {
			t.Fatalf("Add(%q) = %v, want it turned away pointing to agy-tui", spec, err)
		}
	}
	if len(Load().Plugins) != 0 {
		t.Fatalf("a turned-away add listed %v", Load().Plugins)
	}
	if got := WithdrawnKept(); len(got) != 0 {
		t.Fatalf("WithdrawnKept with nothing listed = %v", got)
	}
	if err := RefuseWithdrawn(KeepWithdrawn(ctx), pkg); err != nil {
		t.Fatalf("a move of the user's own accounts was turned away: %v", err)
	}
	if err := RefuseWithdrawn(ctx, "@magpie-community/opencode-agy-tui-auth"); err != nil {
		t.Fatalf("agy-tui was turned away: %v", err)
	}

	writeList(t, `{"plugins":[{"spec":"`+pkg+`@latest","off":true}]}`)
	if err := RefuseWithdrawn(ctx, pkg); err != nil {
		t.Fatalf("a user who has it (turned off) was turned away: %v", err)
	}
	got := WithdrawnKept()
	if len(got) != 1 || got[0].ID != "antigravity" || got[0].Instead != "Antigravity (agy TUI)" || got[0].InsteadID != "agy-tui" {
		t.Fatalf("WithdrawnKept = %+v", got)
	}
}

// agy-cli, which npm doesn't have, is held back: Discover leaves it out
// and Add turns it away pointing to agy-tui, whose install from Discover
// failed with npm's 404 (iGuangAI on X), while a user who has it listed,
// on or off, sees it, keeps it and updates it. agy-tui is offered to
// everyone.
func TestHeldBackOfferedToItsUsersOnly(t *testing.T) {
	storeSandbox(t)
	const cli, tui = "@magpie-community/opencode-agy-cli-auth", "@magpie-community/opencode-agy-tui-auth"
	ctx := context.Background()
	ls := []Listing{{Package: cli, Name: "Antigravity (local agy CLI)"}, {Package: tui, Name: "Antigravity (agy TUI)"}}
	if got := Offered(ls); len(got) != 1 || got[0].Package != tui {
		t.Fatalf("Offered to a magpie without agy-cli = %+v", got)
	}
	for _, spec := range []string{cli, cli + "@0.1.246", "npm:" + cli} {
		_, err := Add(ctx, spec)
		if err == nil || !strings.Contains(err.Error(), tui) {
			t.Fatalf("Add(%q) = %v, want it turned away pointing to agy-tui", spec, err)
		}
	}
	if err := RefuseWithdrawn(KeepWithdrawn(ctx), cli); err == nil {
		t.Fatal("a move installed agy-cli for a magpie without it")
	}
	if len(Load().Plugins) != 0 {
		t.Fatalf("a turned-away add listed %v", Load().Plugins)
	}
	if err := RefuseWithdrawn(ctx, tui); err != nil {
		t.Fatalf("agy-tui was turned away: %v", err)
	}
	if _, ok := HeldBack(cli); !ok {
		t.Fatal("agy-cli isn't held back")
	}
	if got := WithdrawnKept(); len(got) != 0 {
		t.Fatalf("WithdrawnKept = %+v", got)
	}

	writeList(t, `{"plugins":[{"spec":"`+cli+`@0.1.224","off":true}]}`)
	if err := RefuseWithdrawn(ctx, cli+"@0.1.246"); err != nil {
		t.Fatalf("a user who has agy-cli (turned off) was turned away: %v", err)
	}
	if got := Offered(ls); len(got) != 2 {
		t.Fatalf("Offered to a user of agy-cli = %+v", got)
	}
	// its users are told no risk: held back isn't withdrawn
	if got := WithdrawnKept(); len(got) != 0 {
		t.Fatalf("WithdrawnKept with agy-cli listed = %+v", got)
	}
}
