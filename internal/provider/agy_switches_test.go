package provider

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The record of agy's switches names the account a call at a time was
// made on (Q_in_Atl on X) only where it knows it: from a switch to the
// next one that found agy still on it. Before the first switch, between
// two that don't chain (agy was signed in by hand between them), around
// a line it can't read, and when the record can't be read at all, it
// names none.
func TestAgySignedInAt(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }
	write := func(t *testing.T, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(agySwitchesPath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(agySwitchesPath(), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(t *testing.T) []AgySwitch {
		t.Helper()
		sw, err := AgySwitches()
		if err != nil {
			t.Fatal(err)
		}
		return sw
	}
	want := func(t *testing.T, sw []AgySwitch, cases map[int]string) {
		t.Helper()
		for h, w := range cases {
			if got := AgySignedInAt(sw, at(h).Add(30*time.Minute)); got != w {
				t.Errorf("at %d:30 agy was on %q, want %q", 8+h, got, w)
			}
		}
	}

	t.Run("none", func(t *testing.T) {
		ownHome(t)
		if sw, err := AgySwitches(); err != nil || sw != nil {
			t.Fatalf("no record reads as %+v, %v", sw, err)
		}
	})
	t.Run("noted", func(t *testing.T) {
		ownHome(t)
		for _, s := range []AgySwitch{{At: at(0), To: "a@x.com"}, {At: at(2), From: "a@x.com", To: "b@x.com"}, {At: at(4), From: "B@x.com", To: "a@x.com"}} {
			if err := noteAgySwitch(s); err != nil {
				t.Fatal(err)
			}
		}
		sw := read(t)
		if len(sw) != 3 {
			t.Fatalf("the record: %+v", sw)
		}
		want(t, sw, map[int]string{-1: "", 0: "a@x.com", 1: "a@x.com", 2: "b@x.com", 3: "b@x.com", 4: "a@x.com", 40: "a@x.com"})
		if got := AgySignedInAt(sw, at(2)); got != "b@x.com" {
			t.Errorf("at the switch itself agy was on %q, want the account it went to", got)
		}
	})
	t.Run("signed in by hand between", func(t *testing.T) {
		ownHome(t)
		write(t, `{"at":"2026-11-30T08:00:00Z","from":"a@x.com","to":"b@x.com"}
{"at":"2026-11-30T10:00:00Z","from":"c@x.com","to":"a@x.com"}
{"at":"2026-11-30T12:00:00Z","from":"a@x.com","to":"b@x.com"}
`)
		want(t, read(t), map[int]string{-1: "", 0: "", 1: "", 2: "a@x.com", 3: "a@x.com", 4: "b@x.com"})
	})
	t.Run("a line cut short", func(t *testing.T) {
		ownHome(t)
		write(t, `{"at":"2026-11-30T08:00:00Z","from":"a@x.com","to":"b@x.com"}
{"at":"2026-11-30T10:00:00Z","fr
{"at":"2026-11-30T12:00:00Z","from":"b@x.com","to":"a@x.com"}
{"at":"2026-11-30T14:00:00Z","from":"a@x.com","to":"b@x.com"}
{"at":"2026-11-30T16:00`)
		sw := read(t)
		// the switch the cut line was is unknown, so from the one before it
		// to the one after; and the last, whose line was cut as it was
		// written, may have moved agy on
		want(t, sw, map[int]string{0: "", 2: "", 4: "a@x.com", 6: "", 8: "", 400: ""})
		// the next switch starts on a line of its own
		if err := noteAgySwitch(AgySwitch{At: at(10), From: "c@x.com", To: "a@x.com"}); err != nil {
			t.Fatal(err)
		}
		sw = read(t)
		want(t, sw, map[int]string{4: "a@x.com", 6: "", 8: "", 10: "a@x.com"})
	})
	t.Run("unreadable", func(t *testing.T) {
		ownHome(t)
		// a folder where the record goes: a read that fails is no record
		// to name a call by, not an empty one
		if err := os.MkdirAll(agySwitchesPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		if sw, err := AgySwitches(); err == nil {
			t.Fatalf("an unreadable record reads as %+v", sw)
		}
	})
}

// ownHome is a home of the test's own, magpie's folder in it.
func ownHome(t *testing.T) {
	t.Helper()
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
}
