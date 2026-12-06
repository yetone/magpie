package plugin

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// gaubeebangeel on X, after a plugin's page said when GitHub was last
// asked: only GitHub's? A plugin from npm, from the community repo's dist
// branch (a @magpie-community package npm doesn't have yet) or pinned to
// a version is asked for its newest version as a git one is, hourly and
// from its own Check, and its page's Last checked says so. The hourly
// look keeps why npm said nothing as the Check does: an error, too many
// requests, or no such package, never "not reached" for each (it said
// "npm didn't answer" for all three, so the page's Couldn't check read
// "npm couldn't be reached" over a 500). A folder has no versions to ask
// for. Asked against a fake npm and a fake dist branch, never the network.
func TestNPMPluginLookedFakeRegistry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))

	const (
		up     = "opencode-npm-up"
		pinned = "opencode-npm-pinned@1.0.0"
		down   = "opencode-npm-down"
		dist   = "@magpie-community/opencode-distonly-auth"
	)
	folder := filepath.Join(dir, "mine")
	// what the fake npm answers for down: its version, or a status
	var mu sync.Mutex
	downSays := 0
	set := func(code int) { mu.Lock(); downSays = code; mu.Unlock() }
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/downloads/") {
			w.Write([]byte(`{"downloads":1}`))
			return
		}
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/latest")
		switch name {
		case up, "opencode-npm-pinned":
			w.Write([]byte(`{"version":"1.1.0"}`))
		case down:
			mu.Lock()
			code := downSays
			mu.Unlock()
			if code == 0 {
				w.Write([]byte(`{"version":"1.0.0"}`))
				return
			}
			http.Error(w, http.StatusText(code), code)
		default:
			http.NotFound(w, r)
		}
	})
	fakeDist(t, map[string][]string{dist: {"0.1.3", "0.1.4"}}, false)
	was := installNewest
	t.Cleanup(func() { installNewest = was })
	installNewest = func(_ context.Context, pkg, _ string) error {
		t.Errorf("%s was installed: none updates by itself here", pkg)
		return nil
	}

	es := []Entry{{Spec: up, AutoUpdate: "off"}, {Spec: pinned}, {Spec: down, AutoUpdate: "off"}, {Spec: dist, AutoUpdate: "off"}, {Spec: folder}}
	if err := save(List{Plugins: es}); err != nil {
		t.Fatal(err)
	}
	installedAt(t, up, "1.0.0")
	installedAt(t, "opencode-npm-pinned", "1.0.0")
	installedAt(t, down, "1.0.0")
	installedAt(t, dist, "0.1.3")
	answered := func(spec, when string) {
		t.Helper()
		if lk := PendingUpdates().Looked[spec]; lk.At.IsZero() || !lk.Failed.IsZero() {
			t.Errorf("%s: %s, looked %+v, want an answer's time", spec, when, lk)
		}
	}

	// the hourly look: each source answers
	if _, err := CheckUpdates(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{up, pinned, down, dist} {
		answered(s, "the hourly look")
	}
	if _, ok := PendingUpdates().Looked[folder]; ok {
		t.Errorf("a folder has no versions to look at")
	}
	waits := map[string]string{}
	for _, w := range PendingUpdates().Waiting {
		waits[w.Spec] = w.Latest
	}
	if waits[up] != "1.1.0" || waits[pinned] != "1.1.0" || waits[dist] != "0.1.4" {
		t.Errorf("waiting %v, want npm's 1.1.0 for %s and %s, the dist branch's 0.1.4 for %s", waits, up, pinned, dist)
	}

	// down's npm says nothing, each way it can: the hourly look keeps why,
	// in the Check's own word, and when it last answered
	last := PendingUpdates().Looked[down].At
	for _, c := range []struct {
		code int
		why  string
	}{{500, "registry"}, {429, "limited"}, {404, "missing"}} {
		set(c.code)
		if _, err := CheckUpdates(context.Background()); err != nil {
			t.Fatal(err)
		}
		lk := PendingUpdates().Looked[down]
		if !lk.At.Equal(last) || lk.Failed.IsZero() || lk.Why != c.why || lk.Error == "" {
			t.Errorf("%d, the hourly look: looked %+v, want why %q and its last answer kept", c.code, lk, c.why)
		}
		cs := CheckNow(context.Background(), down).Plugins
		if len(cs) != 1 || cs[0].Status != "unknown" || cs[0].Why != c.why {
			t.Errorf("%d, its Check: %+v, want unknown (%s)", c.code, cs, c.why)
		}
		if lk := PendingUpdates().Looked[down]; lk.Failed.IsZero() || lk.Why != c.why {
			t.Errorf("%d, after its Check: looked %+v", c.code, lk)
		}
	}

	// each one's own Check asks for it alone, and leaves when every
	// plugin was last checked where it was
	checked := PendingUpdates().Checked
	set(0)
	for _, c := range []struct{ spec, status, latest string }{
		{up, "update", "1.1.0"}, {pinned, "update", "1.1.0"}, {dist, "update", "0.1.4"}, {down, "current", "1.0.0"},
	} {
		cs := CheckNow(context.Background(), c.spec).Plugins
		if len(cs) != 1 || cs[0].Spec != c.spec || cs[0].Status != c.status || cs[0].Latest != c.latest {
			t.Errorf("Check of %s: %+v, want %s %s", c.spec, cs, c.status, c.latest)
		}
		answered(c.spec, "its Check")
	}
	if cs := CheckNow(context.Background(), folder).Plugins; len(cs) != 1 || cs[0].Status != "folder" {
		t.Errorf("Check of a folder: %+v", cs)
	}
	if _, ok := PendingUpdates().Looked[folder]; ok {
		t.Errorf("a folder's Check made a look")
	}
	if u := PendingUpdates(); !u.Checked.Equal(checked) {
		t.Errorf("one plugin's Check moved Checked from %v to %v", checked, u.Checked)
	}
}
