//go:build !windows

package library

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
)

// On tburman's Mac the Library tab spun for good and `magpie library`
// printed nothing: finding Copilot (JetBrains) opened a folder whose open
// never returned (#8245). Here that open is a FIFO's with no writer, at the
// byok.json the agent is found by; the Library is read all the same.
func TestLibraryReadWithAnAgentFileThatNeverOpens(t *testing.T) {
	h := sandbox(t)
	t.Setenv("XDG_DATA_HOME", "")
	byok := filepath.Join(h, ".config", "github-copilot", "byok.json")
	if err := os.MkdirAll(filepath.Dir(byok), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(byok, 0o600); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	read := make(chan error, 1)
	go func() {
		_, err := Read(nil)
		read <- err
	}()
	answered := false
	t.Cleanup(func() {
		// the look still out ends before the test does: see
		// copilotJBFound
		copilotJBPlugin(t, h)
		letFIFOGo(t, byok, func() bool {
			if !answered {
				select {
				case <-read:
					answered = true
				default:
					return false
				}
			}
			return copilotJBFound()
		})
		os.Remove(byok)
	})
	select {
	case err := <-read:
		answered = true
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the Library still not read after 30s, held by byok.json, whose open never returns")
	}
}

// copilotJBPlugin installs Copilot's JetBrains plugin in an IDE under h,
// where the agent looks for it with XDG_DATA_HOME unset.
func copilotJBPlugin(t *testing.T, h string) {
	t.Helper()
	ide := filepath.Join(h, ".local", "share", "JetBrains", "IntelliJIdea2026.2")
	if runtime.GOOS == "darwin" {
		ide = filepath.Join(h, "Library", "Application Support", "JetBrains", "IntelliJIdea2026.2", "plugins")
	}
	if err := os.MkdirAll(filepath.Join(ide, "github-copilot-intellij"), 0o755); err != nil {
		t.Error(err)
	}
}

// copilotJBFound reports whether Copilot (JetBrains) is found. With its
// plugin installed a new look finds it before reading byok.json, and one
// starts only once a look stuck on the FIFO has returned and been dropped:
// found means none is still out.
func copilotJBFound() bool {
	a, err := agent.Find("copilot-jetbrains")
	return err == nil && a.Detected()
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

// While an agent's look hasn't answered, that agent is left out of
// Targets for the pass, so a server its config still runs reads as taken
// out of every agent. Unknown is not dropped: nothing is ended until
// every look has answered, and then a server no agent runs is (#8245,
// mcp_reap's endDropped).
func TestNoServerEndedWhileAnAgentLookHasNotAnswered(t *testing.T) {
	h := sandbox(t)
	t.Setenv("XDG_DATA_HOME", "")
	byok := filepath.Join(h, ".config", "github-copilot", "byok.json")
	if err := os.MkdirAll(filepath.Dir(byok), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(byok, 0o600); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		copilotJBPlugin(t, h)
		letFIFOGo(t, byok, copilotJBFound)
	}
	t.Cleanup(func() {
		release()
		os.Remove(byok)
	})
	dropped := []*Server{{Name: "notes", Command: "notes-mcp", Args: []string{"--stdio"}}}
	got := make(chan []*Server, 1)
	go func() { got <- toEnd(dropped) }()
	select {
	case s := <-got:
		if len(s) > 0 {
			t.Fatalf("with Copilot (JetBrains)'s look unanswered, %d servers taken out were to be ended (%s): an agent not known to be gone may run them", len(s), s[0].Name)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("toEnd still waiting after 30s on byok.json, whose open never returns")
	}
	// every look answered: a server no agent's config runs is ended, as
	// before. A look a loaded runner keeps past its wait is unknown for
	// that pass, so a pass is asked again until all have answered.
	release()
	for end := time.Now().Add(30 * time.Second); ; {
		if s := toEnd(dropped); len(s) == 1 && s[0].Name == "notes" {
			break
		}
		if time.Now().After(end) {
			t.Fatal("a server no agent runs not to be ended 30s after every look could answer")
		}
	}
}
