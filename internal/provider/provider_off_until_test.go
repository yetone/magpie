package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func offOf(t *testing.T, id string) (bool, *time.Time) {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return p.Off, p.OffUntilAt()
}

// KaCli Core H on Discord: a relay switched off for a while, then on by
// itself. It is off until its time for every reader, on at the time with
// nothing written, and the gateway's loop writes it so.
func TestProviderTimedOffComesBack(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	now := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	holdOffClock(t, &now)
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111"}); err != nil {
		t.Fatal(err)
	}
	until := now.Add(time.Hour)
	if err := SetOffFor("relay", until); err != nil {
		t.Fatal(err)
	}
	if off, at := offOf(t, "relay"); !off || at == nil || !at.Equal(until) {
		t.Fatalf("stopped: off %v until %v", off, at)
	}
	if p, _ := Find("relay"); p.On() {
		t.Fatal("a provider stopped for a while is still used")
	}
	if wakeTimedOffProviders() {
		t.Fatal("woke before its time")
	}

	// its time reached: on for every reader at once, before any write
	now = until
	if off, at := offOf(t, "relay"); off || at != nil {
		t.Fatalf("at its time: off %v until %v", off, at)
	}
	// and the gateway's loop writes it so, and says it woke one: one
	// pass, its context already done
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	woke := false
	KeepTimedOffWoken(ctx, func() { woke = true })
	if !woke {
		t.Fatal("the loop woke nothing")
	}
	f := load()
	for _, p := range f.Providers {
		if p.ID == "relay" && (p.Off || p.OffUntil != "") {
			t.Fatalf("written: off %v until %q", p.Off, p.OffUntil)
		}
	}
	if wakeTimedOffProviders() {
		t.Fatal("woke again with nothing due")
	}
}

// switched on, or off again with no time, by hand: no time is kept that
// would switch it on later. A time already past switches it on.
func TestProviderOffByHandForgetsItsTime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	now := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	holdOffClock(t, &now)
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111"}); err != nil {
		t.Fatal(err)
	}
	if err := SetOffFor("relay", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := SetOff("relay", true); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	if off, at := offOf(t, "relay"); !off || at != nil {
		t.Fatalf("off until switched on came back: off %v until %v", off, at)
	}
	if err := SetOffFor("relay", now); err != nil {
		t.Fatal(err)
	}
	if off, _ := offOf(t, "relay"); off {
		t.Fatal("a time already past left it off")
	}
	// on by hand before its time: no time left behind
	if err := SetOffFor("relay", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := SetOff("relay", false); err != nil {
		t.Fatal(err)
	}
	for _, p := range load().Providers {
		if p.ID == "relay" && p.OffUntil != "" {
			t.Fatalf("on by hand kept %q", p.OffUntil)
		}
	}
}

// a time that doesn't read is reached: never off for good by a value no
// one can see
func TestProviderUnreadableOffTimeIsOn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111", Off: true, OffUntil: "next tuesday"}); err != nil {
		t.Fatal(err)
	}
	if off, _ := offOf(t, "relay"); off {
		t.Fatal("an unreadable time left it off")
	}
}

// a signed-in account's provider keeps its timed stop with its picks,
// and comes back as one of the user's own does
func TestAccountProviderTimedOffComesBack(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	codexListedAt(t, srv.URL)
	codexSignedIn(t, home)
	now := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	holdOffClock(t, &now)

	until := now.Add(24 * time.Hour)
	if err := SetOffFor("codex", until); err != nil {
		t.Fatal(err)
	}
	if off, at := offOf(t, "codex"); !off || at == nil || !at.Equal(until) {
		t.Fatalf("stopped: off %v until %v", off, at)
	}
	now = until.Add(time.Minute)
	if off, _ := offOf(t, "codex"); off {
		t.Fatal("still off past its time")
	}
	if !wakeTimedOffProviders() {
		t.Fatal("the loop woke nothing")
	}
	if pk := ownStored().picks["codex"]; pk.Off || pk.OffUntil != "" {
		t.Fatalf("written: off %v until %q", pk.Off, pk.OffUntil)
	}
}
