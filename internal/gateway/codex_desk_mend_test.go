package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// codexDeskMissingIs has CodexDeskMissing answer missing; put back when
// the test ends.
func codexDeskMissingIs(t *testing.T, missing *atomic.Bool) {
	t.Helper()
	was := CodexDeskMissing
	t.Cleanup(func() { CodexDeskMissing = was })
	CodexDeskMissing = missing.Load
}

// hh0592821 on Discord: the list the Codex app reads beside the ChatGPT
// sign-in was taken out of Codex's config, and only a change of magpie's
// models or the backend's list wrote it again, so the app's picker had
// ChatGPT's own models alone until Codex was connected again. Missing and
// known, it is written again (CodexDesktopChanged); missing and not known
// yet, the ask that makes it known tells, and nothing is told for it.
func TestCodexDeskMendWritesAMissingListAgain(t *testing.T) {
	codexSignedIn(t)
	codexDeskReset(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"slug":"gpt-5.5","priority":1,"visibility":"list"}]}`)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	wasListed := codexDeskListed
	codexDeskListed = func() ([]string, time.Time, bool) { return nil, time.Time{}, false }
	t.Cleanup(func() { codexDeskListed = wasListed })
	var changed atomic.Int32
	CodexDesktopChanged = func() { changed.Add(1) }
	var missing atomic.Bool
	codexDeskMissingIs(t, &missing)

	// named: nothing to do, and the backend isn't asked for it
	codexDeskMend()
	codexDesk.Lock()
	asked := codexDesk.done != nil
	codexDesk.Unlock()
	if changed.Load() != 0 || asked {
		t.Fatalf("named: told %d, asked %v", changed.Load(), asked)
	}

	// missing, the list not known yet: asked for, and told by that ask
	// alone once it answers
	missing.Store(true)
	codexDeskMend()
	codexDeskAsked(t)
	if n := changed.Load(); n != 1 {
		t.Fatalf("missing, not known: told %d times", n)
	}

	// missing and known: written again
	codexDeskMend()
	if n := changed.Load(); n != 2 {
		t.Fatalf("missing and known: told %d times", n)
	}
}

// The loop the magpie serving the gateway runs mends a missing list too,
// one it never wanted before included: a magpie started while the Codex
// app was not to be found (an update replacing it) never asked for it.
func TestKeepCodexDeskFreshMendsAMissingList(t *testing.T) {
	codexSignedIn(t)
	codexDeskReset(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"slug":"gpt-5.5","priority":1,"visibility":"list"}]}`)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	wasListed := codexDeskListed
	codexDeskListed = func() ([]string, time.Time, bool) { return nil, time.Time{}, false }
	t.Cleanup(func() { codexDeskListed = wasListed })
	var missing atomic.Bool
	missing.Store(true)
	codexDeskMissingIs(t, &missing)
	// written again: the agent's sync names the list, and it is missing
	// no more
	written := make(chan struct{}, 8)
	CodexDesktopChanged = func() {
		if _, ok := CodexDesktopCatalog(); ok {
			missing.Store(false)
			written <- struct{}{}
		}
	}

	wasLook := codexDeskLook
	codexDeskLook = 20 * time.Millisecond
	t.Cleanup(func() { codexDeskLook = wasLook })
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { KeepCodexDeskFresh(ctx); close(ended) }()
	t.Cleanup(func() { cancel(); <-ended; codexDeskDrain() })

	select {
	case <-written:
	case <-time.After(30 * time.Second):
		t.Fatal("a missing list was never written again")
	}
	if missing.Load() {
		t.Fatal("still missing")
	}
}
