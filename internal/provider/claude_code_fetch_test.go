package provider

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// endClaudeCodeFetch waits for the download a test started to end, and
// forgets it: the next test starts from none (isolate).
func endClaudeCodeFetch() {
	claudeCodeFetch.Lock()
	r := claudeCodeFetch.run
	claudeCodeFetch.run = nil
	claudeCodeFetch.Unlock()
	if r != nil {
		<-r.done
	}
}

// Alex on Discord, magpie in Docker: a Claude account added by
// setup-token or imported never ran the sign-in that downloads Claude
// Code. FetchClaudeCode starts magpie's download at once and returns;
// asked again meanwhile, it starts no second one; with Claude Code there,
// it starts none.
func TestFetchClaudeCodeStartsOneDownload(t *testing.T) {
	isolate(t)
	var downloads atomic.Int32
	var here atomic.Bool
	release := make(chan struct{})
	claudeExecutable = func() string {
		if here.Load() {
			return "/claude"
		}
		return ""
	}
	downloadClaudeCode = func(context.Context) error {
		downloads.Add(1)
		<-release
		here.Store(true)
		return nil
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if fetching, err := FetchClaudeCode(); !fetching || err != nil {
				t.Errorf("FetchClaudeCode() = %v, %v while it downloads", fetching, err)
			}
		})
	}
	wg.Wait()
	close(release)
	endClaudeCodeFetch()
	if n := downloads.Load(); n != 1 {
		t.Fatalf("%d downloads, want 1", n)
	}
	if fetching, err := FetchClaudeCode(); fetching || err != nil {
		t.Fatalf("with Claude Code here: %v, %v", fetching, err)
	}
	if n := downloads.Load(); n != 1 {
		t.Fatalf("with Claude Code here, %d downloads", n)
	}
}

// A download that failed is said, and not started again for every
// request until claudeCodeRetry has passed.
func TestFetchClaudeCodeFailedWaitsBeforeTryingAgain(t *testing.T) {
	isolate(t)
	var downloads atomic.Int32
	downloadClaudeCode = func(context.Context) error {
		downloads.Add(1)
		return errors.New("downloads.claude.ai: 403 Forbidden")
	}
	old := claudeCodeRetry
	t.Cleanup(func() { claudeCodeRetry = old })
	claudeCodeRetry = time.Hour
	if fetching, err := FetchClaudeCode(); !fetching || err != nil {
		t.Fatalf("first: %v, %v", fetching, err)
	}
	claudeCodeFetch.Lock()
	r := claudeCodeFetch.run
	claudeCodeFetch.Unlock()
	<-r.done
	for range 3 {
		if fetching, err := FetchClaudeCode(); fetching || err == nil || err.Error() != "downloads.claude.ai: 403 Forbidden" {
			t.Fatalf("after a failed download: %v, %v", fetching, err)
		}
	}
	if n := downloads.Load(); n != 1 {
		t.Fatalf("%d downloads within claudeCodeRetry, want 1", n)
	}
	claudeCodeRetry = 0
	if fetching, _ := FetchClaudeCode(); !fetching {
		t.Fatal("not tried again after claudeCodeRetry")
	}
	endClaudeCodeFetch()
	if n := downloads.Load(); n != 2 {
		t.Fatalf("%d downloads, want 2", n)
	}
}

// A Claude sign-in and an account's FetchClaudeCode share one download,
// never a second into the same folder, in either order: a sign-in's
// download is joined by FetchClaudeCode, and a sign-in that found Claude
// Code missing while FetchClaudeCode's download ran, but whose installer
// came after it ended, downloads nothing again (it once did).
func TestClaudeSignInSharesTheDownload(t *testing.T) {
	for _, first := range []string{"sign-in", "account"} {
		t.Run(first, func(t *testing.T) {
			claudeHome(t)
			noAnthropic(t)
			exe := fakeClaudeLogin(t, fakeClaudeAccount{email: "w@example.com", plan: "max", refresh: "sk-ant-ort01-w"}, "", false)
			var downloads atomic.Int32
			var here atomic.Bool
			started, release := make(chan struct{}, 2), make(chan struct{})
			claudeExecutable = func() string {
				if here.Load() {
					return exe
				}
				return ""
			}
			downloadClaudeCode = func(context.Context) error {
				downloads.Add(1)
				started <- struct{}{}
				<-release
				here.Store(true)
				return nil
			}
			// the sign-in's installer, held until the test lets it go
			oldRun := runInstaller
			t.Cleanup(func() { runInstaller = oldRun })
			installer := make(chan struct{})
			runInstaller = func(ctx context.Context, c agentCLI) ([]byte, error) {
				<-installer
				return oldRun(ctx, c)
			}
			if first == "account" {
				if fetching, _ := FetchClaudeCode(); !fetching {
					t.Fatal("no download started")
				}
				<-started
			}
			st, err := StartSignIn("claude")
			if err != nil {
				t.Fatal(err)
			}
			if st.State != "installing" {
				t.Fatalf("without Claude Code: %+v", st)
			}
			if first == "sign-in" {
				close(installer)
				<-started
				if fetching, err := FetchClaudeCode(); !fetching || err != nil {
					t.Fatalf("while the sign-in downloads: %v, %v", fetching, err)
				}
				close(release)
			} else {
				// the download ends before the sign-in's installer comes
				close(release)
				endClaudeCodeFetch()
				close(installer)
			}
			st = waitPast(t, st.ID, "installing")
			if !st.PasteCode {
				t.Fatalf("after the download: %+v", st)
			}
			if n := downloads.Load(); n != 1 {
				t.Fatalf("%d downloads, want 1", n)
			}
			CancelSignIn(st.ID)
		})
	}
}
