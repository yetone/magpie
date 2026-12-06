package access

import (
	"slices"
	"testing"
)

// equinox0253 on Discord: B holds a gateway key to one of A's own
// accounts, "office/codex/x" (office is B's Remote magpie for A). On B
// the entry names no provider of B's, so B's keys for A stay the key's,
// and B's own Codex accounts are not held by it; the key may use the
// remote's Codex models; the hold B passes on to A is "codex/x".
func TestRemoteAccountEntry(t *testing.T) {
	who := Identity{Accounts: []string{"office/codex/x"}}
	if !who.AllowsAccount("office", "fp1") {
		t.Fatal("an entry for the remote's own account held B's key for the remote")
	}
	if !who.AllowsAccount("codex", "y") {
		t.Fatal("an entry for the remote's Codex account held B's own Codex")
	}
	if who.NamesProvider("office") || !who.NamesProvider("office/codex") {
		t.Fatal("NamesProvider read the entry at its first slash")
	}
	if got := HeldModels(nil, who.Accounts); !slices.Equal(got, []string{"office/codex/*"}) {
		t.Fatalf("held models %v", got)
	}
	if !ModelAllowed(HeldModels(nil, who.Accounts), "office/codex/gpt-5.5") || ModelAllowed(HeldModels(nil, who.Accounts), "office/claude/opus") {
		t.Fatal("held models don't hold to the remote's Codex")
	}
	got, ok := who.RemoteHeld("office")
	if !ok || !slices.Equal(got, []string{"codex/x"}) {
		t.Fatalf("remote held %v %v", got, ok)
	}
	if _, ok := who.RemoteHeld("cloud"); ok {
		t.Fatal("held for another remote")
	}
	// B's own key for the remote, "office/<fingerprint>", is no hold for A
	if _, ok := (Identity{Accounts: []string{"office/fp1"}}).RemoteHeld("office"); ok {
		t.Fatal("B's key for the remote was passed on as A's account")
	}
	// kept out: passed on as kept out, and no model held by it
	out := Identity{Accounts: []string{"office/codex/!x"}}
	if got, _ := out.RemoteHeld("office"); !slices.Equal(got, []string{"codex/!x"}) {
		t.Fatalf("kept out passed on as %v", got)
	}
	if got := HeldModels(nil, out.Accounts); len(got) != 0 {
		t.Fatalf("a kept-out remote account held the models: %v", got)
	}
	if !Excluded("office/codex/!x") {
		t.Fatal("a kept-out remote account is not read as kept out")
	}
}

// A holds a request B sends to the accounts B names, only within what
// A's key for B allows there: it narrows, never widens.
func TestHeldByRemoteNarrowsOnly(t *testing.T) {
	// an unheld key: held to x
	free := Identity{}.HeldByRemote([]string{"codex/x"})
	if !free.AllowsAccount("codex", "x") || free.AllowsAccount("codex", "y") {
		t.Fatalf("free key not held to x: %v", free.Accounts)
	}
	if !free.AllowsAccount("claude", "z") {
		t.Fatal("a provider B named none of was held")
	}
	// A's key held to y: B naming x gets none of codex, never x
	held := Identity{Accounts: []string{"codex/y"}}
	got := held.HeldByRemote([]string{"codex/x"})
	if got.AllowsAccount("codex", "x") || got.AllowsAccount("codex", "y") {
		t.Fatalf("B widened A's key: %v", got.Accounts)
	}
	// naming y as well keeps y
	if got := held.HeldByRemote([]string{"codex/x", "codex/y"}); !got.AllowsAccount("codex", "y") || got.AllowsAccount("codex", "x") {
		t.Fatalf("both named: %v", got.Accounts)
	}
	// B naming another provider leaves A's codex hold as it was
	if got := held.HeldByRemote([]string{"claude/z"}); !got.AllowsAccount("codex", "y") || got.AllowsAccount("codex", "x") || !got.AllowsAccount("claude", "z") || got.AllowsAccount("claude", "w") {
		t.Fatalf("another provider: %v", got.Accounts)
	}
	// kept out on top of A's own
	if got := held.HeldByRemote([]string{"codex/!y"}); got.AllowsAccount("codex", "y") {
		t.Fatalf("kept out was let in: %v", got.Accounts)
	}
	if got := (Identity{}).HeldByRemote([]string{"codex/!y"}); got.AllowsAccount("codex", "y") || !got.AllowsAccount("codex", "x") {
		t.Fatalf("kept out on a free key: %v", got.Accounts)
	}
	// the caller's own list is left as it was
	if !slices.Equal(held.Accounts, []string{"codex/y"}) {
		t.Fatalf("the identity it narrowed changed: %v", held.Accounts)
	}
	// nothing to hold by: as it was
	if got := held.HeldByRemote([]string{"nothing", "/x", "codex/"}); !slices.Equal(got.Accounts, held.Accounts) {
		t.Fatalf("junk changed the hold: %v", got.Accounts)
	}
	// "-", B's provider held to none of A's: none of A's
	if got := (Identity{}).HeldByRemote([]string{"codex/-"}); got.AllowsAccount("codex", "x") {
		t.Fatalf("held to none, x let in: %v", got.Accounts)
	}
}
