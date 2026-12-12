package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// LiveRecent names the models a list took in within the window, never
// those of its first save (a provider added yesterday has nothing new),
// nor one that came before the window, nor any of a list saved before
// each model's time was kept (canlee886 on X).
func TestLiveRecent(t *testing.T) {
	now := time.Now()
	write := func(id string, f liveFile) {
		t.Helper()
		p := LivePath(id)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(f)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first := now.Add(-40 * 24 * time.Hour)
	write("recent-chatgpt", liveFile{Fetched: now, Models: []Model{{ID: "gpt-5.5"}, {ID: "gpt-6.1"}, {ID: "gpt-6.3-astra"}},
		Since: map[string]time.Time{"gpt-5.5": first, "gpt-6.1": now.Add(-10 * 24 * time.Hour), "gpt-6.3-astra": now.Add(-2 * 24 * time.Hour)}})
	got := LiveRecent("recent-chatgpt", 7*24*time.Hour, now)
	if len(got) != 1 || !got["gpt-6.3-astra"] {
		t.Errorf("recent = %v, want gpt-6.3-astra alone", got)
	}
	// added yesterday: every model came with its first save
	day := now.Add(-24 * time.Hour)
	write("recent-new", liveFile{Fetched: now, Models: []Model{{ID: "a"}, {ID: "b"}}, Since: map[string]time.Time{"a": day, "b": day}})
	if got := LiveRecent("recent-new", 7*24*time.Hour, now); len(got) != 0 {
		t.Errorf("a list fetched first yesterday has %v recent", got)
	}
	write("recent-old", liveFile{Fetched: now, Models: []Model{{ID: "a"}}})
	if got := LiveRecent("recent-old", 7*24*time.Hour, now); len(got) != 0 {
		t.Errorf("a list with no times has %v recent", got)
	}
	if got := LiveRecent("recent-none", 7*24*time.Hour, now); len(got) != 0 {
		t.Errorf("no list has %v recent", got)
	}
}
