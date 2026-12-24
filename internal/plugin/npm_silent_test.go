package plugin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// silentNPM is an npm registry that takes every ask and never answers, and
// fakeNPM's cleanup lets its handlers go.
func silentNPM(t *testing.T) {
	t.Helper()
	npmSays(t, func(http.ResponseWriter, *http.Request) bool { return false })
}

// npmSays is an npm registry that answers what say does, and never answers
// what say returns false for.
func npmSays(t *testing.T, say func(w http.ResponseWriter, r *http.Request) bool) {
	t.Helper()
	over := make(chan struct{})
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) {
		if say(w, r) {
			return
		}
		select {
		case <-r.Context().Done():
		case <-over:
		}
	})
	t.Cleanup(func() { close(over) })
}

// The dist branch is asked beside npm: an npm that takes the ask and never
// answers leaves it its time, and Update finds the community repo's newest
// version instead of none (Wayne90760587 on X).
func TestSilentNPMLeavesTheDistBranchItsTime(t *testing.T) {
	depsSandbox(t, map[string]string{distOnly: "0.1.285"}, `{"plugins":[]}`)
	silentNPM(t)
	fakeDist(t, map[string][]string{distOnly: {"0.1.285", "0.1.286"}}, false)
	npmGraceFor(t, 10*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := npmAsk(ctx, distOnly)
	if err != nil || info.Version != "0.1.286" {
		t.Errorf("%q, %v; want the dist branch's 0.1.286", info.Version, err)
	}
	if ctx.Err() != nil {
		t.Error("npm was waited for to the end of the ask's time")
	}
}

func npmGraceFor(t *testing.T, d time.Duration) {
	t.Helper()
	was := npmGrace
	npmGrace = d
	t.Cleanup(func() { npmGrace = was })
}

// What the newest version is when the dist branch has said and npm says it
// too, says no such package, or says nothing.
func TestNewestOfNPMAndTheDistBranch(t *testing.T) {
	npmHas := func(v string) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasPrefix(r.URL.Path, "/downloads/") {
				_, _ = w.Write([]byte(`{"downloads":0}`))
				return true
			}
			// after the branch, whose index is a local read
			time.Sleep(200 * time.Millisecond)
			_, _ = w.Write([]byte(`{"version":"` + v + `"}`))
			return true
		}
	}
	missing := func(w http.ResponseWriter, r *http.Request) bool {
		http.NotFound(w, r)
		return true
	}
	silent := func(http.ResponseWriter, *http.Request) bool { return false }
	for _, c := range []struct {
		name  string
		npm   func(http.ResponseWriter, *http.Request) bool
		grace time.Duration
		last  string // what npm said the last time
		have  string // the version installed
		want  string // "" is not known
	}{
		{"npm's is newer and in time", npmHas("0.1.290"), time.Minute, "", "0.1.285", "0.1.290"},
		{"npm's is older", npmHas("0.1.285"), time.Minute, "", "0.1.285", "0.1.286"},
		{"npm had a newer one, and is waited for", npmHas("0.1.290"), time.Millisecond, "0.1.290", "0.1.285", "0.1.290"},
		{"npm is silent", silent, time.Millisecond, "", "0.1.285", "0.1.286"},
		{"npm is silent, nothing installed", silent, time.Millisecond, "", "", "0.1.286"},
		{"npm is silent, the branch's is installed", silent, time.Millisecond, "", "0.1.286", "0.1.286"},
		{"npm is silent, a newer one is installed", silent, time.Millisecond, "", "0.1.287", ""},
		{"npm hasn't the package", missing, time.Minute, "", "0.1.287", "0.1.286"},
	} {
		t.Run(c.name, func(t *testing.T) {
			deps := map[string]string{}
			if c.have != "" {
				deps[distOnly] = c.have
			}
			depsSandbox(t, deps, `{"plugins":[]}`)
			npmSays(t, c.npm)
			fakeDist(t, map[string][]string{distOnly: {"0.1.285", "0.1.286"}}, false)
			npmGraceFor(t, c.grace)
			if c.last != "" {
				npmMu.Lock()
				npmCached()[distOnly] = npmEntry{Info: NPM{Version: c.last}, At: time.Now(), WeeklyAt: time.Now()}
				npmMu.Unlock()
			}
			d := 20 * time.Second
			if c.want == "" {
				d = 2 * time.Second // npm has all of it
			}
			ctx, cancel := context.WithTimeout(context.Background(), d)
			defer cancel()
			info, err := npmAsk(ctx, distOnly)
			if info.Version != c.want {
				t.Errorf("%q, %v; want %q", info.Version, err, c.want)
			}
			if c.want == "" && (whyNot(err) != "offline" || errors.Is(err, errNotFound)) {
				t.Errorf("%v is %q, want npm not reached", err, whyNot(err))
			}
		})
	}
}
