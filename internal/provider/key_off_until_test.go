package provider

import (
	"testing"
	"time"
)

// keysOnOf is the keys p uses, as the gateway reads them.
func keysOnOf(t *testing.T, id string) []string {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, k := range p.KeysOn() {
		out = append(out, k.Key)
	}
	return out
}

func keyInfoOf(t *testing.T, id, key string) KeyInfo {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range p.KeyList() {
		if k.ID == keyID(key) {
			return k
		}
	}
	t.Fatalf("no key %s in %+v", key, p.KeyList())
	return KeyInfo{}
}

// infiniter on Discord: nine keys on one provider, a key whose allowance
// is spent stopped for a while as an account is, and used again by itself
// after it — the gateway passes it over until then and takes it again at
// the time, and the loop writes it on.
func TestKeyTimedOffComesBack(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	now := time.Date(2026, 12, 3, 1, 52, 0, 0, time.UTC)
	holdOffClock(t, &now)
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111"}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"sk-two-2222", "sk-three-3333"} {
		if err := AddKey("relay", "", k, ""); err != nil {
			t.Fatal(err)
		}
	}

	until := now.Add(time.Hour)
	if err := SetKeyOffFor("relay", keyID("sk-two-2222"), until); err != nil {
		t.Fatal(err)
	}
	// the first key too: the next one on takes its place, its time kept
	if err := SetKeyOffFor("relay", keyID("sk-one-1111"), until.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := keysOnOf(t, "relay"); len(got) != 1 || got[0] != "sk-three-3333" {
		t.Fatalf("keys on while stopped: %v", got)
	}
	if k := keyInfoOf(t, "relay", "sk-two-2222"); k.On || k.OffUntil == nil || !k.OffUntil.Equal(until) {
		t.Fatalf("stopped key: %+v", k)
	}
	if k := keyInfoOf(t, "relay", "sk-one-1111"); k.On || k.OffUntil == nil || !k.OffUntil.Equal(until.Add(time.Hour)) {
		t.Fatalf("stopped first key: %+v", k)
	}

	// its time reached: on for every reader at once, before any write
	now = until
	got := keysOnOf(t, "relay")
	if len(got) != 2 || !contains(got, "sk-two-2222") || contains(got, "sk-one-1111") {
		t.Fatalf("keys on at the time: %v", got)
	}
	if k := keyInfoOf(t, "relay", "sk-two-2222"); !k.On || k.OffUntil != nil {
		t.Fatalf("key back: %+v", k)
	}
	// and the loop writes it so
	if !wakeTimedOffKeys() {
		t.Fatal("the loop woke nothing")
	}
	p, _ := Find("relay")
	for _, k := range p.Keys {
		if k.Key == "sk-two-2222" && (k.Off || k.OffUntil != "") {
			t.Fatalf("written: %+v", k)
		}
	}
	if wakeTimedOffKeys() {
		t.Fatal("woke again with nothing due")
	}

	now = until.Add(time.Hour)
	if got := keysOnOf(t, "relay"); len(got) != 3 {
		t.Fatalf("every key back: %v", got)
	}
}

// turned on by hand before its time, or off again with no time, a key
// keeps no time that would turn it on later
func TestKeyOnByHandForgetsItsTime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	now := time.Date(2026, 12, 3, 1, 52, 0, 0, time.UTC)
	holdOffClock(t, &now)
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111"}); err != nil {
		t.Fatal(err)
	}
	if err := AddKey("relay", "", "sk-two-2222", ""); err != nil {
		t.Fatal(err)
	}
	if err := SetKeyOffFor("relay", keyID("sk-two-2222"), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := SetKeyOn("relay", keyID("sk-two-2222"), false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	if got := keysOnOf(t, "relay"); len(got) != 1 {
		t.Fatalf("off until turned on came back: %v", got)
	}
	// a time already past turns it on
	if err := SetKeyOffFor("relay", keyID("sk-two-2222"), now); err != nil {
		t.Fatal(err)
	}
	if got := keysOnOf(t, "relay"); len(got) != 2 {
		t.Fatalf("a past time: %v", got)
	}
	// the last key on stays on, timed or not
	if err := SetKeyOffFor("relay", keyID("sk-one-1111"), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := SetKeyOffFor("relay", keyID("sk-two-2222"), now.Add(time.Hour)); err == nil {
		t.Fatal("stopped the last key on")
	}
}

// a time that doesn't read is reached: never off for good by a value no
// one can see
func TestKeyUnreadableTimeIsOn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111",
		Keys: []KeyAccount{{Key: "sk-two-2222", Off: true, OffUntil: "next tuesday"}}}); err != nil {
		t.Fatal(err)
	}
	if got := keysOnOf(t, "relay"); len(got) != 2 {
		t.Fatalf("keys on: %v", got)
	}
}
