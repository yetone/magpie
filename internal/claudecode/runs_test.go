package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// ownBuild puts body in a folder of its own as the machine's own Claude
// Code v, as its native installer keeps it (versions/<v>), and has Own and
// KeepCurrent see it alone.
func ownBuild(t *testing.T, v, body string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "versions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, v)
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	stubOwn(t, []string{p}, nil)
	own.read = installedVersion
	was := keep.own
	keep.own = Own
	t.Cleanup(func() { keep.own = was })
	return p
}

// countProbes counts the builds loadsPreload runs, by path.
func countProbes(t *testing.T) func(string) int {
	t.Helper()
	was := loadsPreload
	var mu sync.Mutex
	n := map[string]int{}
	loadsPreload = func(p string) (bool, bool) {
		mu.Lock()
		n[p]++
		mu.Unlock()
		return was(p)
	}
	t.Cleanup(func() { loadsPreload = was })
	return func(p string) int {
		mu.Lock()
		defer mu.Unlock()
		return n[p]
	}
}

// 時壹's case (Discord): the machine's own Claude Code had updated itself
// to 2.1.347, which loads no tap, so the subscription's replies never
// carried auto mode's review and Claude Code said "Auto mode server:
// Disabled (no result came back)". The runs take magpie's download, which
// loads it; the user's own interactive Claude Code stays theirs.
func TestRunsTakeTheDownloadWhenTheirOwnIgnoresTheTap(t *testing.T) {
	builds(t, "2.1.347", nil)
	mine := ownBuild(t, "2.1.347", ignoringBuild("2.1.347"))
	downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))
	dl := filepath.Join(Root(), "2.1.337", exeName(runtime.GOOS))

	if got := ForRuns(); got != dl {
		t.Errorf("ForRuns() = %q; want magpie's download %q, which loads the tap", got, dl)
	}
	if got := Find(); got != mine {
		t.Errorf("Find() = %q; want the user's own %q", got, mine)
	}
	if !slices.Contains(refused(), "2.1.347") {
		t.Errorf("2.1.347 isn't listed: %q", refused())
	}
}

// The user's own runs while it loads the tap, while its version can't be
// read where it is installed (it isn't run to find out), and while
// magpie's download is off. With nothing downloaded that loads the tap,
// the own one runs too: its replies come whole, but they come.
func TestRunsKeepTheirOwn(t *testing.T) {
	t.Run("it loads the tap", func(t *testing.T) {
		builds(t, "2.1.350", nil)
		mine := ownBuild(t, "2.1.350", loadingBuild("2.1.350"))
		downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))
		if got := ForRuns(); got != mine {
			t.Errorf("ForRuns() = %q; want %q", got, mine)
		}
	})
	t.Run("its version is unknown", func(t *testing.T) {
		builds(t, "2.1.347", nil)
		mine := ownBuild(t, "2.1.347", ignoringBuild("2.1.347"))
		own.read = func(string) string { return "" }
		probes := countProbes(t)
		downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))
		if got := ForRuns(); got != mine {
			t.Errorf("ForRuns() = %q; want %q", got, mine)
		}
		if probes(mine) != 0 {
			t.Errorf("a Claude Code of unknown version was run %d times", probes(mine))
		}
	})
	t.Run("it is 2.1.337 or older", func(t *testing.T) {
		builds(t, "2.1.347", nil)
		mine := ownBuild(t, "2.1.300", ignoringBuild("2.1.300"))
		probes := countProbes(t)
		downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))
		if got := ForRuns(); got != mine || probes(mine) != 0 {
			t.Errorf("ForRuns() = %q after %d probes; want %q, not run", got, probes(mine), mine)
		}
	})
	t.Run("download off", func(t *testing.T) {
		builds(t, "2.1.347", nil)
		mine := ownBuild(t, "2.1.347", ignoringBuild("2.1.347"))
		downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))
		was := DownloadOff
		DownloadOff = func() bool { return true }
		t.Cleanup(func() { DownloadOff = was })
		if got := ForRuns(); got != mine {
			t.Errorf("ForRuns() = %q; want %q", got, mine)
		}
	})
	t.Run("no download loads it", func(t *testing.T) {
		builds(t, "2.1.347", nil)
		mine := ownBuild(t, "2.1.347", ignoringBuild("2.1.347"))
		downloadedBuild(t, "2.1.341", ignoringBuild("2.1.341"))
		if got := ForRuns(); got != mine {
			t.Errorf("ForRuns() = %q; want %q", got, mine)
		}
		if !slices.Contains(refused(), "2.1.341") {
			t.Errorf("the download 2.1.341, which ignores the tap, isn't listed: %q", refused())
		}
	})
}

// KeepCurrent downloads a Claude Code that loads the tap for a machine
// whose own doesn't, with none downloaded before: lastLoading, as the
// latest is the user's own release, found not to load it, so that
// release isn't downloaded only to be refused.
func TestKeepCurrentDownloadsForAnOwnThatIgnoresTheTap(t *testing.T) {
	downloads := builds(t, "2.1.347", map[string]string{"2.1.347": ignoringBuild("2.1.347"), "2.1.337": loadingBuild("2.1.337")})
	ownBuild(t, "2.1.347", ignoringBuild("2.1.347"))

	said, err := keepOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "doesn't load magpie's tap") || !strings.Contains(said, "magpie downloaded 2.1.337") {
		t.Errorf("said %q", said)
	}
	if _, v := Downloaded(); v != "2.1.337" {
		t.Fatalf("Downloaded() is %q; want 2.1.337", v)
	}
	if downloads("2.1.347") != 0 || downloads("2.1.337") != 1 {
		t.Errorf("downloaded 2.1.347 %d times and 2.1.337 %d; want 0 and 1", downloads("2.1.347"), downloads("2.1.337"))
	}
	if got, want := ForRuns(), filepath.Join(Root(), "2.1.337", exeName(runtime.GOOS)); got != want {
		t.Errorf("ForRuns() = %q; want %q", got, want)
	}
	if said, err := keepOnce(context.Background()); said != "" || err != nil {
		t.Errorf("a second look said %q, %v; want nothing", said, err)
	}
}

// A machine whose own Claude Code loads the tap has nothing downloaded for
// it, as before.
func TestKeepCurrentLeavesAnOwnThatLoadsTheTap(t *testing.T) {
	downloads := builds(t, "2.1.350", map[string]string{"2.1.350": loadingBuild("2.1.350")})
	ownBuild(t, "2.1.350", loadingBuild("2.1.350"))
	if said, err := keepOnce(context.Background()); said != "" || err != nil {
		t.Errorf("said %q, %v; want nothing", said, err)
	}
	if p, _ := Downloaded(); p != "" || downloads("2.1.350") != 0 {
		t.Errorf("downloaded %q (%d)", p, downloads("2.1.350"))
	}
}
