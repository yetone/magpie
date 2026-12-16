package agent

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// KeepCodexDaemonCurrent looks at the daemon when magpie writes a file
// (what Codex reads at start among them), every 15s only while the daemon
// is behind, and otherwise only now and then (#3185: a look every 15s woke
// an idle magpie).
func TestCodexDaemonLooksOnWrites(t *testing.T) {
	codexHome(t, "", `model = "gpt-5"`)
	was := daemonCheck
	var mu sync.Mutex
	looks := 0
	looked := func() int { mu.Lock(); defer mu.Unlock(); return looks }
	daemonCheck = func(string) provider.CodexDaemonCheck {
		mu.Lock()
		looks++
		mu.Unlock()
		return provider.CodexDaemonCheck{}
	}
	t.Cleanup(func() { daemonCheck = was })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { KeepCodexDaemonCurrent(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	// written again until it is seen: the loop may not be waiting yet, and
	// a look made only on its 15s beat is what this guards against
	for n := 1; n <= 2; n++ {
		for end := time.Now().Add(5 * time.Second); looked() < n; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("magpie's writes had the daemon looked at %d times in 5s, want %d", looked(), n)
			}
			filememo.Forget()
		}
	}
	if d := codexDaemonNext(provider.CodexDaemonCheck{}); d != filememo.OthersEvery() {
		t.Errorf("with the daemon current the next look is in %v, want %v", d, filememo.OthersEvery())
	}
	if d := codexDaemonNext(provider.CodexDaemonCheck{Behind: true, Attached: 1}); d != codexDaemonEvery {
		t.Errorf("with the daemon behind the next look is in %v, want %v", d, codexDaemonEvery)
	}
	if d := codexDaemonNext(provider.CodexDaemonCheck{Behind: true, Restarted: true}); d != filememo.OthersEvery() {
		t.Errorf("with the daemon restarted the next look is in %v, want %v", d, filememo.OthersEvery())
	}
}

// When stash.json cannot be written during codexDaemonCheck -> changedAt,
// KeepCodexDaemonCurrent must not self-wake on filememo.Written() and spin
// at 100% CPU (#10459).
func TestCodexDaemonDoesNotSpinOnStashWriteFailure(t *testing.T) {
	codexHome(t, "", `model = "gpt-5"`)
	// Make stash.json a directory so stashWrite fails reliably on every OS.
	if err := os.MkdirAll(stashPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	wasKeep := keepCodexDaemon
	var mu sync.Mutex
	calls := 0
	keepCodexDaemon = func(_ context.Context, _ string, _ time.Time) provider.CodexDaemonCheck {
		mu.Lock()
		calls++
		mu.Unlock()
		return provider.CodexDaemonCheck{}
	}
	t.Cleanup(func() { keepCodexDaemon = wasKeep })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { KeepCodexDaemonCurrent(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	// Trigger one wakeup so codexDaemonCheck runs changedAt -> failing stashWrite.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		n := calls
		mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("KeepCodexDaemonCurrent never woke on initial write")
		}
		filememo.Forget()
	}
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	got := calls
	mu.Unlock()
	if got > 2 {
		t.Fatalf("KeepCodexDaemonCurrent spun %d times in 150ms on failing stashWrite", got)
	}
}
