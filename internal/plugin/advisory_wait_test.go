package plugin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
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
// whether it is flagged: the dist branch's own tarball of that version
// takes its place.
func TestUnknownNPMCopyIsReplacedByDist(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	fakeDist(t, map[string][]string{distOnly: {"0.1.286"}}, false)
	f, _ := serveAdvisories(t)
	f.down(true, true)
	if _, err := AddExact(ctxMinute(t), distOnly+"@0.1.286"); err != nil {
		t.Fatalf("npm has it too, both sources down: %v", err)
	}
	if v := Installed(distOnly); v != "0.1.286" || !fromDist(distOnly) {
		t.Fatalf("installed %q from %v, want the dist branch's 0.1.286", v, depsOf(t))
	}
}

// When the dist branch can't give that version, or gives a tarball its
// index doesn't name, the npm copy is taken out again and the install is
// refused as unknown.
func TestUnknownNPMCopyWithoutDistIsTakenOut(t *testing.T) {
	for _, c := range []struct {
		name   string
		has    []string
		tamper bool
	}{{"another version only", []string{"0.1.285"}, false}, {"not the index's tarball", []string{"0.1.286"}, true}} {
		t.Run(c.name, func(t *testing.T) {
			depsSandbox(t, nil, `{"plugins":[]}`)
			fakeDist(t, map[string][]string{distOnly: c.has}, c.tamper)
			f, _ := serveAdvisories(t)
			f.down(true, true)
			_, err := AddExact(ctxMinute(t), distOnly+"@0.1.286")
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
