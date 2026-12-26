package provider

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A request's settings, looked at again while nothing moved, are given
// without the hold's lock (each look took it, with a map and a clock,
// ~18,000 times a Providers poll with 40 relays); a write, the hold's end
// or a value past heldFor gives what is read now, not what was.
func TestHeldSettingsRefTakesNoLock(t *testing.T) {
	effortHome(t)
	s := settings.Load()
	s.ModelIDs = map[string]string{"a/m": "one"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	Changed()
	release := Hold()
	first := heldSettingsRef()
	if first == nil || first.ModelIDs["a/m"] != "one" {
		t.Fatalf("held %+v", first)
	}
	got := make(chan *settings.Settings, 1)
	held.Lock()
	go func() { got <- heldSettingsRef() }()
	select {
	case r := <-got:
		held.Unlock()
		if r != first {
			t.Fatal("a second look isn't the held one")
		}
	case <-time.After(5 * time.Second):
		held.Unlock()
		<-got
		t.Fatal("a second look waited for the hold's lock")
	}

	s.ModelIDs = map[string]string{"a/m": "two"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	Changed()
	if r := heldSettingsRef(); r == nil || r.ModelIDs["a/m"] != "two" {
		t.Fatalf("after a write the look gave %+v", r)
	}
	release()
	if r := heldSettingsRef(); r != nil {
		t.Fatal("after the hold's end the settings are still held")
	}

	old := heldFor
	heldFor = 0
	defer func() { heldFor = old }()
	release = Hold()
	defer release()
	if heldSettingsRef() == nil {
		t.Fatal("with heldFor 0 a request's look finds no settings")
	}
	if c := heldRefLast.Load(); c != nil && c.seq == heldSeq.Load() {
		t.Fatal("with heldFor 0 a look is kept for the next one")
	}
}
