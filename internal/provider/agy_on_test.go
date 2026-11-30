package provider

import (
	"strings"
	"testing"
)

// A switch of Antigravity's accounts, from the CLI or the GUI (both call
// SwitchLogin), reordered the retired built-in's list, which nothing
// reads: neither agy nor the Antigravity app moved, while magpie marked
// the account active (#1762). It is agy-cli's switch now, which writes
// the keyring entry both read.
func TestSwitchAntigravityWritesAgysSignIn(t *testing.T) {
	w := agyWorld(t, true)
	if !BuiltinRetired("antigravity") {
		t.Fatal("the built-in serves Antigravity here")
	}
	if err := SwitchLogin("antigravity", "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if s, err := agyParse(w.kr.value); err != nil || s.Email != "b@x.com" {
		t.Fatalf("the keyring holds %s after switching antigravity to b", w.kr.value)
	}
	if got := agyFirst(t); got != "b@x.com" {
		t.Fatalf("agy-cli's first is %q", got)
	}
}

// With Only switch agy's sign-in off, a switch of Antigravity's accounts
// would move magpie's list only: it is refused, naming how to turn it on,
// and nothing changes.
func TestSwitchAntigravityRefusedWithoutSwitchOnly(t *testing.T) {
	w := agyWorld(t, true)
	if err := SetSwitchOnly(agyCLIID, false); err != nil {
		t.Fatal(err)
	}
	was := w.kr.value
	err := SwitchLogin("antigravity", "b@x.com")
	if err == nil || !strings.Contains(err.Error(), "switch-only agy-cli on") {
		t.Fatalf("switch antigravity with switch-only off: %v", err)
	}
	if w.kr.value != was || agyFirst(t) != "a@x.com" {
		t.Fatalf("something changed: keyring %s, first %q", w.kr.value, agyFirst(t))
	}
}
