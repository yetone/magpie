package access

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A key's Skydive minutes a day are set, kept to a day's, and told by
// Authenticate and Lately.
func TestSkydiveMinutes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	id, secret := addKey(t, "Team")
	for n, ok := range map[int]bool{0: true, 1: true, MaxSkydiveMinutes: true, -1: false, MaxSkydiveMinutes + 1: false} {
		if _, err := Update("skydive-key", Change{Key: id, SkydiveMinutes: 7}); err != nil {
			t.Fatal(err)
		}
		_, err := Update("skydive-key", Change{Key: id, SkydiveMinutes: n})
		want := n
		if !ok {
			want = 7
		}
		if who, _ := Authenticate(secret); (err == nil) != ok || who.SkydiveMinutes != want {
			t.Errorf("%d: %d minutes, %v", n, who.SkydiveMinutes, err)
		}
	}
	was, _ := Authenticate(secret)
	if _, err := Update("skydive-key", Change{Key: id, SkydiveMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	if now, ok := Lately(was); !ok || now.SkydiveMinutes != 30 {
		t.Errorf("lately %d minutes, %v", now.SkydiveMinutes, ok)
	}
	if _, err := Update("remove-key", Change{Key: id}); err != nil {
		t.Fatal(err)
	}
	if _, ok := Lately(was); ok {
		t.Error("a key that was removed is there lately")
	}
}

// What a key's sessions go on is its own and its issuer's, whichever has
// less left holds it, and it is there after a restart and gone the next
// day.
func TestSkydiveTime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	later := clockAt(t, time.Date(2026, 12, 23, 9, 0, 0, 0, time.Local))
	issuer := Identity{KeyID: "a", KeyName: "Team", SkydiveMinutes: 10}
	who := Identity{KeyID: "b", KeyName: "Ann", SkydiveMinutes: 60, Issuer: &issuer}
	free := Identity{KeyID: "c", KeyName: "Free"}
	left := func(who Identity) (string, time.Duration) {
		t.Helper()
		s, err := SkydiveLeft(who)
		if err != nil {
			t.Fatal(err)
		}
		if s == nil {
			return "", 0
		}
		return s.Key, s.Left
	}
	used := func(id string, want time.Duration) {
		t.Helper()
		if got, err := SkydiveUsed(id); err != nil || got != want {
			t.Errorf("%s used %v (%v), want %v", id, got, err, want)
		}
	}
	if k, l := left(who); k != "Team" || l != 10*time.Minute {
		t.Errorf("held by %q, %v left", k, l)
	}
	if k, _ := left(free); k != "" {
		t.Errorf("a key without minutes is held by %q", k)
	}
	little := who
	little.SkydiveMinutes = 2
	if k, l := left(little); k != "Ann" || l != 2*time.Minute {
		t.Errorf("with less of its own than its issuer's: held by %q, %v left", k, l)
	}
	SkydiveSpend(who, 4*time.Minute, false)
	SkydiveSpend(free, time.Minute, false)
	SkydiveSpend(Identity{}, time.Hour, false)
	SkydiveSpend(issuer, 5*time.Minute, false)
	used("a", 9*time.Minute)
	used("b", 4*time.Minute)
	used("c", time.Minute) // counted before it is held to any
	if k, l := left(who); k != "Team" || l != time.Minute {
		t.Errorf("held by %q, %v left", k, l)
	}
	SkydiveSpend(who, 2*time.Minute, true)
	if _, l := left(who); l != 0 {
		t.Errorf("%v left of a time used up", l)
	}

	again := func() { // as magpie started anew has it
		skydive.Lock()
		defer skydive.Unlock()
		skydive.path = ""
	}
	again()
	used("a", 11*time.Minute)
	used("c", time.Minute)

	later(24 * time.Hour)
	used("a", 0)
	if _, l := left(who); l != 10*time.Minute {
		t.Errorf("%v left the next day", l)
	}
	SkydiveSpend(who, time.Second, true)
	again()
	used("a", time.Second)
	used("c", 0)

	// a file of the day before that turns up is none of today's
	path := skydivePath()
	if err := os.WriteFile(path, []byte(`{"day":"`+Now().Add(-24*time.Hour).Format(time.RFC3339)+`","seconds":{"a":300}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	used("a", 0)
}

// What a session goes on is written down each minute of it, not at every
// look, and one that ends in between is.
func TestSkydiveTimeIsSaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	later := clockAt(t, time.Date(2026, 12, 23, 9, 0, 0, 0, time.Local))
	who := Identity{KeyID: "a"}
	path := filepath.Join(settings.Dir(), "skydive-time.json")
	saved := func() string {
		b, _ := os.ReadFile(path)
		return string(b)
	}
	look := func() {
		SkydiveSpend(who, 5*time.Second, false)
		later(5 * time.Second)
	}
	look()
	first := saved()
	if !strings.Contains(first, `"a":5`) {
		t.Fatalf("saved %q", first)
	}
	for range 11 {
		look()
	}
	if got := saved(); got != first {
		t.Errorf("written again within the minute: %s", got)
	}
	look()
	if got := saved(); !strings.Contains(got, `"a":65`) {
		t.Errorf("after a minute %s", got)
	}
	SkydiveSpend(who, time.Second, true)
	if got := saved(); !strings.Contains(got, `"a":66`) {
		t.Errorf("at the end %s", got)
	}
}

// A file that can't be read isn't none used, and isn't written over.
func TestSkydiveTimeUnread(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	who := Identity{KeyID: "a", KeyName: "Team", SkydiveMinutes: 10}
	SkydiveSpend(who, time.Minute, true)
	path := filepath.Join(settings.Dir(), "skydive-time.json")
	if err := os.WriteFile(path, []byte(`{"day":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if s, err := SkydiveLeft(who); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "Team") {
		t.Errorf("%+v, %v", s, err)
	}
	if s, err := SkydiveLeft(Identity{KeyID: "b"}); s != nil || err != nil {
		t.Errorf("a key without minutes: %+v, %v", s, err)
	}
	SkydiveSpend(who, time.Minute, true)
	if b, _ := os.ReadFile(path); string(b) != `{"day":` {
		t.Errorf("written over: %s", b)
	}
}
