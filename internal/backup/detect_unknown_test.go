//go:build !windows

package backup

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
)

// An agent whose look hasn't answered, with none answered before, is
// unknown, not missing: Collect writes every agent's settings down as the
// whole setup, and a backup without Copilot (JetBrains)'s fields would say
// it isn't here (#8245). Here its look is held by a FIFO with no writer at
// the byok.json it is found by, as an open under Application Support
// never returned on the reporter's Mac.
func TestCollectStopsWhileAnAgentLookHasNotAnswered(t *testing.T) {
	home(t)
	h := os.Getenv("HOME")
	t.Setenv("XDG_DATA_HOME", "")
	byok := filepath.Join(h, ".config", "github-copilot", "byok.json")
	if err := os.MkdirAll(filepath.Dir(byok), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(byok, 0o600); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	got := make(chan error, 1)
	go func() {
		_, err := Collect(false, "magpie")
		got <- err
	}()
	answered := false
	t.Cleanup(func() {
		// the look still out ends before the test does: with the plugin
		// installed a new look finds the agent before reading byok.json,
		// and one starts only once the stuck one has returned and been
		// dropped, so found means none is still out
		ide := filepath.Join(h, ".local", "share", "JetBrains", "IntelliJIdea2026.2")
		if runtime.GOOS == "darwin" {
			ide = filepath.Join(h, "Library", "Application Support", "JetBrains", "IntelliJIdea2026.2", "plugins")
		}
		if err := os.MkdirAll(filepath.Join(ide, "github-copilot-intellij"), 0o755); err != nil {
			t.Error(err)
		}
		letFIFOGo(t, byok, func() bool {
			if !answered {
				select {
				case <-got:
					answered = true
				default:
					return false
				}
			}
			a, err := agent.Find("copilot-jetbrains")
			return err == nil && a.Detected()
		})
		os.Remove(byok)
	})
	select {
	case err := <-got:
		answered = true
		if err == nil || !strings.Contains(err.Error(), "Copilot (JetBrains)") {
			t.Fatalf("Collect with Copilot (JetBrains)'s look unanswered: %v, want an error naming it", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Collect still waiting after 30s on byok.json, whose open never returns")
	}
}

// letFIFOGo gives the FIFO at p a writer until done: each round opens its
// write end, holds it 50ms and closes it.
func letFIFOGo(t *testing.T, p string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !done(); {
		if time.Now().After(end) {
			t.Error("a look on the FIFO still out 20s after it had a writer")
			return
		}
		fd, err := syscall.Open(p, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
		switch {
		case err == nil:
			time.Sleep(50 * time.Millisecond)
			syscall.Close(fd)
		case errors.Is(err, syscall.ENXIO): // no reader at the moment
			time.Sleep(10 * time.Millisecond)
		default:
			t.Errorf("opening the FIFO to write: %v", err)
			return
		}
	}
}
