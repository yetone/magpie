package plugin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// advisoryTimes sets how long npm is asked alone, and how long it has in
// all, for one test.
func advisoryTimes(t *testing.T, headStart, npm time.Duration) {
	t.Helper()
	h, n, a := advisoryHeadStart, advisoryNPMFor, advisoryAgainAfter
	advisoryHeadStart, advisoryNPMFor, advisoryAgainAfter = headStart, npm, 10*time.Millisecond
	t.Cleanup(func() { advisoryHeadStart, advisoryNPMFor, advisoryAgainAfter = h, n, a })
}

// An npm that takes the ask and never answers is waited for alone only for
// its head start: GitHub is asked beside it, and what it says is heard
// while npm still has its time (Wayne90760587 on X, whose update waited
// for npm's whole time and was refused). npm has longer here than the
// caller waits, so an ask that needs npm to be over comes to nothing.
func TestSilentNPMHasGitHubAskedBesideIt(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, _ := serveAdvisories(t, malPkg+"@"+malVer)
	hangingNPM(t)
	advisoryTimes(t, 20*time.Millisecond, time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := CheckVersion(ctx, malPkg, cleanVer); err != nil {
		t.Errorf("GitHub says it is clean: %v", err)
	}
	var me *MalwareError
	if err := CheckVersion(ctx, malPkg, malVer); !errors.As(err, &me) {
		t.Errorf("GitHub flags it: %v, want a MalwareError", err)
	}
	if _, gh := f.asked(); len(gh) != 2 {
		t.Errorf("GitHub asked of %q, want each once", gh)
	}
}

// GitHub that can't say either ends nothing: npm is still waited for, and
// its answer is the one heard.
func TestGitHubDownBesideItWaitsForNPM(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, srv := serveAdvisories(t, malPkg+"@"+malVer)
	f.down(false, true)
	// npm answers once GitHub has been asked and failed
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for {
			if _, gh := f.asked(); len(gh) > 0 || r.Context().Err() != nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		req, _ := http.NewRequestWithContext(r.Context(), "POST", srv.URL+bulkPath, r.Body)
		res, err := srv.Client().Do(req)
		if err != nil {
			return
		}
		defer res.Body.Close()
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, res.Body)
	}))
	defer slow.Close()
	advisoryBulk = slow.URL + bulkPath
	advisoryTimes(t, 20*time.Millisecond, time.Minute)
	var me *MalwareError
	if err := CheckVersion(ctxMinute(t), malPkg, malVer); !errors.As(err, &me) {
		t.Errorf("GitHub is down, npm flags it: %v, want a MalwareError", err)
	}
}

// npm answering as it mostly does has GitHub asked of nothing: without a
// token it answers 60 requests an hour.
func TestNPMsAnswerSpendsNoGitHubAsk(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, _ := serveAdvisories(t, malPkg+"@"+malVer)
	advisoryTimes(t, time.Minute, time.Minute)
	if err := CheckVersion(ctxMinute(t), malPkg, cleanVer); err != nil {
		t.Error(err)
	}
	var me *MalwareError
	if err := CheckVersion(ctxMinute(t), malPkg, malVer); !errors.As(err, &me) {
		t.Errorf("%v, want a MalwareError", err)
	}
	if _, gh := f.asked(); len(gh) > 0 {
		t.Errorf("GitHub was asked of %q", gh)
	}
}

// A scope's own registry that is slow and not down isn't raced: its
// packages' names go to GitHub only once it couldn't say.
func TestSlowScopeRegistryIsNotRaced(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, _ := serveAdvisories(t)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("{}"))
	}))
	defer slow.Close()
	advisoryTimes(t, time.Millisecond, time.Minute)
	t.Setenv("NPM_CONFIG_REGISTRY", "")
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".npmrc"), []byte("@corp:registry="+slow.URL+"/corp/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckVersion(ctxMinute(t), "@corp/plugin", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if bulk, gh := f.asked(); len(bulk)+len(gh) > 0 {
		t.Errorf("npm was asked of %q and GitHub of %q", bulk, gh)
	}
}

// Whichever of the two flagged a package, it is flagged, and what only one
// could say is said.
func TestFlaggedByEitherIsFlagged(t *testing.T) {
	down := errors.New("down")
	bad := map[string]Malware{"p": {Package: "p", Version: "1.0.0"}}
	no := map[string]error{"p": down}
	for _, c := range []struct {
		name             string
		npm, github      advisoryAnswer
		flagged, unknown bool
	}{
		{"npm clean, GitHub flags", advisoryAnswer{}, advisoryAnswer{flagged: bad}, true, false},
		{"npm flags, GitHub clean", advisoryAnswer{flagged: bad}, advisoryAnswer{}, true, false},
		{"npm down, GitHub flags", advisoryAnswer{unknown: no}, advisoryAnswer{flagged: bad}, true, false},
		{"npm flags, GitHub down", advisoryAnswer{flagged: bad}, advisoryAnswer{unknown: no}, true, false},
		{"npm down, GitHub clean", advisoryAnswer{unknown: no}, advisoryAnswer{}, false, false},
		{"npm clean, GitHub down", advisoryAnswer{}, advisoryAnswer{unknown: no}, false, false},
		{"both down", advisoryAnswer{unknown: no}, advisoryAnswer{unknown: no}, false, true},
	} {
		a := c.npm.or(c.github)
		if _, ok := a.flagged["p"]; ok != c.flagged {
			t.Errorf("%s: flagged %v", c.name, a.flagged)
		}
		if (a.unknown["p"] != nil) != c.unknown {
			t.Errorf("%s: unknown %v", c.name, a.unknown)
		}
	}
}

// A connection cut before the reply is made once more, and no more than
// once; what a source did answer isn't asked for again.
func TestFailedConnectionIsTriedOnceMore(t *testing.T) {
	for _, c := range []struct {
		name        string
		cut         int // connections cut before one is answered
		status      int
		npm, github int // requests each is asked in
		ok          bool
	}{
		{"cut once", 1, 200, 2, 0, true},
		{"cut each time", 99, 200, 2, 2, false},
		{"403", 0, 403, 1, 1, false},
		{"429", 0, 429, 1, 1, false},
		{"503", 0, 503, 1, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			depsSandbox(t, nil, `{"plugins":[]}`)
			serveAdvisories(t)
			var mu sync.Mutex
			asks := map[string]int{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				who, empty := "github", "[]"
				if strings.HasSuffix(r.URL.Path, "/bulk") {
					who, empty = "npm", "{}"
				}
				mu.Lock()
				asks[who]++
				n := asks[who]
				mu.Unlock()
				if n <= c.cut {
					panic(http.ErrAbortHandler)
				}
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(empty))
			}))
			defer srv.Close()
			advisoryBulk, advisoryGitHub = srv.URL+bulkPath, srv.URL+"/advisories"
			advisoryTimes(t, time.Minute, time.Minute)
			err := CheckVersion(ctxMinute(t), malPkg, cleanVer)
			var ue *AdvisoryUnknownError
			if c.ok && err != nil || !c.ok && !errors.As(err, &ue) {
				t.Errorf("%v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if got := []int{asks["npm"], asks["github"]}; !slices.Equal(got, []int{c.npm, c.github}) {
				t.Errorf("npm and GitHub asked %v times, want %d and %d", got, c.npm, c.github)
			}
		})
	}
}

// npm's newest, which an install at a tag asks before the malware check,
// has its own time: with an npm that never answers the install goes on to
// Bun, and what Bun picks is checked after it.
func TestSilentNPMsNewestIsNotWaitedForWithTheInstall(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	serveAdvisories(t)
	over := make(chan struct{})
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-over:
		}
	})
	t.Cleanup(func() { close(over) })
	each := checkEach
	checkEach = 50 * time.Millisecond
	t.Cleanup(func() { checkEach = each })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, _, err := refuseMalware(ctx, "magpie-x@latest"); err != nil {
		t.Errorf("refused: %v", err)
	}
	if ctx.Err() != nil {
		t.Error("npm had the whole of the install's time")
	}
}
