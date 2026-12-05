package update

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The last download is kept on disk, so a restart into it doesn't start
// the day over, and a note that can't be read, or a clock set back past
// it, lets the next download through rather than holding every one.
func TestFetchedKeptAndOpen(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	if !FetchedAt().IsZero() || !FetchOpen(FetchedAt(), now) {
		t.Fatal("never downloaded: held")
	}
	NoteFetched(now)
	at := FetchedAt()
	if !at.Equal(now) {
		t.Fatalf("kept %v, want %v", at, now)
	}
	for _, c := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{"an hour later", now.Add(time.Hour), false},
		{"a minute short of a day", now.Add(FetchEvery - time.Minute), false},
		{"a day later", now.Add(FetchEvery), true},
		{"the clock set back", now.Add(-time.Hour), true},
	} {
		if got := FetchOpen(at, c.now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if err := os.WriteFile(fetchedFile(), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !FetchedAt().IsZero() {
		t.Fatal("a note that can't be read held the next download")
	}
}
