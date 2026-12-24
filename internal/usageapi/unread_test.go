package usageapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// The Usage page and Requests, opened while the usage log can't be read,
// name the file: with no calls to show they said there were none (#11204).
// Read again, they say nothing of it and show its calls.
func TestPagesNameALogThatCantBeRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file's mode doesn't keep its owner out on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	clearPageSummaries()
	t.Cleanup(clearPageSummaries)
	line, err := json.Marshal(usage.Record{Time: time.Now(), Agent: "claude", Provider: "relay", Model: "m", Input: 10, Output: 1})
	if err != nil {
		t.Fatal(err)
	}
	log := usage.Path()
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, append(line, '\n'), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(log, 0o600) })

	want := func(what string, calls int, file string) {
		t.Helper()
		clearPageSummaries()
		if u := PageIn(usage.All, time.UTC); u.Calls != calls || u.Unread != file {
			t.Errorf("%s: Usage has %d calls and names %q, want %d and %q", what, u.Calls, u.Unread, calls, file)
		}
		l, err := LedgerPageContext(t.Context(), usage.All, usage.Filter{Zone: time.UTC}, 0, 20)
		if err != nil {
			t.Fatal(err)
		}
		if l.Total != calls || l.Unread != file {
			t.Errorf("%s: Requests has %d calls and names %q, want %d and %q", what, l.Total, l.Unread, calls, file)
		}
		// the year in review has no line to say it on: with nothing read it
		// is refused, not a year of no calls
		if rc, err := RecapOf(t.Context(), 0, time.UTC); rc.Calls != calls || (err != nil) != (calls == 0) {
			t.Errorf("%s: the year has %d calls (%v), want %d", what, rc.Calls, err, calls)
		}
	}
	want("can't be opened", 0, Tilde(log))
	if err := os.Chmod(log, 0o600); err != nil {
		t.Fatal(err)
	}
	want("put right", 1, "")
}
