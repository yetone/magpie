package plugin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// distOnly is a plugin of the community repo that npm doesn't have: its
// dist branch is where magpie gets it (gstory's, on Discord).
const distOnly = "@magpie-community/opencode-agy-cli-auth"

// hangingNPM has npm's bulk endpoint take the ask and never answer, as a
// network that drops npm's packets does.
func hangingNPM(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// the body read, or the server doesn't see the caller leave
		_, _ = http.MaxBytesReader(w, r.Body, 1<<20).Read(make([]byte, 1<<20))
		select {
		case <-r.Context().Done():
		case <-time.After(time.Minute):
		}
	}))
	bulk, npmFor, ghFor := advisoryBulk, advisoryNPMFor, advisoryGitHubFor
	advisoryBulk, advisoryNPMFor = srv.URL+bulkPath, 300*time.Millisecond
	t.Cleanup(func() {
		advisoryBulk, advisoryNPMFor, advisoryGitHubFor = bulk, npmFor, ghFor
		srv.CloseClientConnections()
		srv.Close()
	})
}

// An npm that never answers doesn't use up GitHub's time: GitHub is asked
// with its own, so a clean version installs and a flagged one is refused.
// One deadline over both had GitHub asked with none left, so its answer was
// never read.
func TestHangingNPMLeavesGitHubItsTime(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	dir := os.Getenv("HOME")
	f, _ := serveAdvisories(t, malPkg+"@"+malVer)
	hangingNPM(t)
	if _, err := AddExact(ctxMinute(t), malPkg+"@"+cleanVer); err != nil {
		t.Fatalf("npm hangs, GitHub says it is clean: %v", err)
	}
	var me *MalwareError
	if _, err := AddExact(ctxMinute(t), malPkg+"@"+malVer); !errors.As(err, &me) || me.ID != malGHSA {
		t.Fatalf("npm hangs, GitHub flags it: %v, want a MalwareError", err)
	}
	if adds := bunAdds(t, dir); !slices.Equal(adds, []string{malPkg + "@" + cleanVer}) {
		t.Errorf("bun was asked to add %q", adds)
	}
	if _, gh := f.asked(); len(gh) != 2 {
		t.Errorf("GitHub asked of %q, want both", gh)
	}
}

// What the refusal says of each source: which one, and why.
func TestUnknownAdvisorySaysWhy(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, srv := serveAdvisories(t)
	f.down(false, true)
	hangingNPM(t)
	_, err := AddExact(ctxMinute(t), malPkg+"@"+cleanVer)
	var ue *AdvisoryUnknownError
	if !errors.As(err, &ue) {
		t.Fatalf("%v, want an AdvisoryUnknownError", err)
	}
	why := ue.Err.Error()
	if !strings.Contains(why, "no answer in") || !strings.Contains(why, "503") {
		t.Errorf("the reason is %q, want npm's timeout and GitHub's 503", why)
	}
	if strings.Contains(why, srv.URL) || strings.Contains(why, bulkPath) || strings.Contains(why, "\n") {
		t.Errorf("the reason %q isn't one short line without addresses", why)
	}
}

// With neither source reachable, a plugin only the community repo's dist
// branch has still installs from it: its tarball is checked against the
// branch's index, and nothing on npm by that name is taken. Every other
// package stays refused before Bun runs (TestUnknownAdvisoryBlocksTheInstall).
func TestDistPackageInstallsWithAdvisoriesUnknown(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	npmHasNothing(t)
	t.Setenv("MAGPIE_FAKE_BUN_NPM404", distOnly)
	fakeDist(t, map[string][]string{distOnly: {"0.1.285", "0.1.286"}}, false)
	f, _ := serveAdvisories(t)
	f.down(true, true)
	if _, err := AddExact(ctxMinute(t), distOnly+"@0.1.286"); err != nil {
		t.Fatalf("a dist-only plugin, both sources down: %v", err)
	}
	if v := Installed(distOnly); v != "0.1.286" {
		t.Fatalf("installed %q, want 0.1.286", v)
	}
	if !fromDist(distOnly) {
		t.Errorf("it isn't the dist branch's tarball: %v", depsOf(t))
	}
}

// npm having the same name and version isn't enough while nobody can say
// whether it is flagged: the dist branch's own tarball of that version is
// installed, and npm's is never added, not even to be replaced: a plugin
// host starting in between would load it.
func TestUnknownNPMCopyIsNeverAdded(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	dir := os.Getenv("HOME")
	fakeDist(t, map[string][]string{distOnly: {"0.1.286"}}, false)
	f, _ := serveAdvisories(t)
	f.down(true, true)
	if _, err := AddExact(ctxMinute(t), distOnly+"@0.1.286"); err != nil {
		t.Fatalf("npm has it too, both sources down: %v", err)
	}
	if v := Installed(distOnly); v != "0.1.286" || !fromDist(distOnly) {
		t.Fatalf("installed %q from %v, want the dist branch's 0.1.286", v, depsOf(t))
	}
	adds := bunAdds(t, dir)
	for _, a := range adds {
		if !strings.HasPrefix(a, "./dist/") {
			t.Errorf("bun was asked to add %q: npm's copy, which nobody could check", a)
		}
	}
	if len(adds) == 0 {
		t.Error("bun was asked to add nothing")
	}
}

// When the dist branch hasn't that version, or can't be read, or gives a
// tarball its index doesn't name, the install is refused as unknown before
// Bun runs. So it is with a minimumReleaseAge in the user's bunfig, which
// Bun holds a tarball to no more than magpie can.
func TestUnknownNPMCopyWithoutDistIsRefused(t *testing.T) {
	for _, c := range []struct {
		name   string
		has    []string
		tamper bool
		gone   bool
		bunfig string
		says   string
	}{
		{"another version only", []string{"0.1.285"}, false, false, "", "has no " + distOnly + "@0.1.286"},
		{"not the index's tarball", []string{"0.1.286"}, true, false, "", "isn't the tarball its index names"},
		{"the branch can't be read", []string{"0.1.286"}, false, true, "", "dist branch"},
		{"held back by the bunfig", []string{"0.1.286"}, false, false, "[install]\nminimumReleaseAge = 172800\n", "minimumReleaseAge"},
		{"a bunfig that can't be read", []string{"0.1.286"}, false, false, "[install\n", "minimumReleaseAge"},
	} {
		t.Run(c.name, func(t *testing.T) {
			depsSandbox(t, nil, `{"plugins":[]}`)
			dir := os.Getenv("HOME")
			fakeDist(t, map[string][]string{distOnly: c.has}, c.tamper)
			if c.gone {
				srv := httptest.NewServer(http.NotFoundHandler())
				srv.Close()
				distBase = srv.URL // put back by fakeDist
			}
			if c.bunfig != "" {
				if err := os.WriteFile(filepath.Join(dir, ".bunfig.toml"), []byte(c.bunfig), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			f, _ := serveAdvisories(t)
			f.down(true, true)
			_, err := AddExact(ctxMinute(t), distOnly+"@0.1.286")
			var ue *AdvisoryUnknownError
			if !errors.As(err, &ue) || ue.Package != distOnly || ue.Version != "0.1.286" {
				t.Fatalf("%v, want an AdvisoryUnknownError", err)
			}
			if why := ue.Err.Error(); !strings.Contains(why, c.says) || !strings.Contains(why, "503") {
				t.Errorf("the reason is %q, want the sources' and %q", why, c.says)
			}
			if adds := bunAdds(t, dir); len(adds) > 0 {
				t.Errorf("bun was asked to add %q", adds)
			}
			if v := Installed(distOnly); v != "" {
				t.Errorf("%q is installed", v)
			}
			if d := depsOf(t); d[distOnly] != "" {
				t.Errorf("still a dependency: %v", d)
			}
		})
	}
}

// A minimumReleaseAge of 0 holds nothing back.
func TestZeroReleaseAgeHoldsNothing(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".bunfig.toml"), []byte("[install]\nminimumReleaseAge = 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if at := bunfigHolds(); at != "" {
		t.Fatalf("held back by %s", at)
	}
}

// A dist branch slow to answer isn't waited for with installMu held: every
// other install, and the user's own click, would wait behind it.
func TestDistIsReadBeforeTheInstallLock(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	fakeDist(t, map[string][]string{distOnly: {"0.1.286"}}, false)
	inner := distBase
	asked, release := make(chan string, 8), make(chan struct{})
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		<-release
		http.Redirect(w, r, inner+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(front.Close)
	distBase = front.URL // put back by fakeDist
	f, _ := serveAdvisories(t)
	f.down(true, true)
	done := make(chan error, 1)
	ctx := ctxMinute(t)
	go func() {
		_, err := AddExact(ctx, distOnly+"@0.1.286")
		done <- err
	}()
	free := false
	select {
	case <-asked:
		if free = installMu.TryLock(); free {
			installMu.Unlock()
		}
	case <-ctx.Done():
		t.Error("the dist branch was never asked")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("install: %v", err)
	}
	if !free {
		t.Error("installMu is held while the dist branch is asked")
	}
	if !fromDist(distOnly) {
		t.Errorf("not the dist branch's: %v", depsOf(t))
	}
}

// At "latest" with npm's newest unknown before the add, what Bun picked is
// checked after it: one nobody can check has the dist branch's tarball put
// in its place, or is taken out again.
func TestUnknownPickOfBunIsReplacedOrTakenOut(t *testing.T) {
	for _, c := range []struct {
		name string
		has  []string
		ok   bool
	}{{"the branch has it", []string{"0.1.286"}, true}, {"the branch hasn't", []string{"0.1.285"}, false}} {
		t.Run(c.name, func(t *testing.T) {
			depsSandbox(t, nil, `{"plugins":[]}`)
			npmHasNothing(t)
			t.Setenv("MAGPIE_FAKE_BUN_LATEST", "0.1.286")
			fakeDist(t, map[string][]string{distOnly: c.has}, false)
			f, _ := serveAdvisories(t)
			f.down(true, true)
			err := install(ctxMinute(t), distOnly+"@latest")
			if c.ok {
				if err != nil {
					t.Fatal(err)
				}
				if v := Installed(distOnly); v != "0.1.286" || !fromDist(distOnly) {
					t.Fatalf("installed %q from %v, want the dist branch's 0.1.286", v, depsOf(t))
				}
				return
			}
			var ue *AdvisoryUnknownError
			if !errors.As(err, &ue) || ue.Package != distOnly {
				t.Fatalf("%v, want an AdvisoryUnknownError", err)
			}
			if v := Installed(distOnly); v != "" {
				t.Errorf("%q is still installed", v)
			}
			if d := depsOf(t); d[distOnly] != "" {
				t.Errorf("still a dependency: %v", d)
			}
		})
	}
}

// A flagged version of the community repo's own package is refused like
// any other, whatever the dist branch has.
func TestFlaggedDistPackageIsRefused(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	dir := os.Getenv("HOME")
	fakeDist(t, map[string][]string{distOnly: {"0.1.286"}}, false)
	f, _ := serveAdvisories(t, distOnly+"@0.1.286")
	f.down(true, false)
	var me *MalwareError
	if _, err := AddExact(ctxMinute(t), distOnly+"@0.1.286"); !errors.As(err, &me) {
		t.Fatalf("%v, want a MalwareError", err)
	}
	if adds := bunAdds(t, dir); len(adds) > 0 {
		t.Errorf("bun was asked to add %q", adds)
	}
}

// A caller that left says so, not that a source took too long.
func TestAdvisoryAskCanceled(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	serveAdvisories(t)
	hangingNPM(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := AddExact(ctx, malPkg+"@"+cleanVer); err == nil {
		t.Fatal("installed for a caller that left")
	}
}
