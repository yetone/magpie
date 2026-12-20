//go:build darwin || linux

package tuihelper

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// stat is the process state ps shows for pid: "T…" while it is stopped.
func stat(t *testing.T, pid string) string {
	t.Helper()
	b, err := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
	if err != nil {
		t.Fatalf("ps %s: %v", pid, err)
	}
	return strings.TrimSpace(string(b))
}

func paused(on bool) func(out) bool {
	return func(o out) bool { return o.Paused != nil && *o.Paused == on }
}

// A program its caller has paused is held stopped, so it draws nothing and
// costs nothing while the caller waits (agy-tui, on a call's result); the
// next line lets it run again before it is acted on, and a program paused
// when its caller goes is ended as asked (SIGTERM), not killed past the
// wait for it.
func TestPausedProgramHeldStopped(t *testing.T) {
	w, lines, done := helper(t)
	dir := t.TempDir()
	pidFile, endFile := dir+"/pid", dir+"/end"
	send(t, w, map[string]any{"start": map[string]any{
		"path": "/bin/sh",
		"args": []string{"-c", `echo $$ > ` + pidFile + `; trap 'echo term > ` + endFile + `; exit 7' TERM; i=0; while :; do i=$((i+1)); printf 'tick %d\n' $i; sleep 0.02; done`},
		"env":  []string{"PATH=/usr/bin:/bin", "TERM=xterm-256color"},
	}})
	until(t, lines, "ticking", shows("tick 2"))
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(b))

	send(t, w, map[string]any{"pause": true})
	until(t, lines, "paused", paused(true))
	if s := stat(t, pid); !strings.HasPrefix(s, "T") {
		t.Fatalf("paused, the program's state is %q, want stopped (T)", s)
	}
	// drawn before the stop may still come; nothing after it
	var last string
	cap := time.After(30 * time.Second)
	for quiet := time.After(time.Second); quiet != nil; {
		select {
		case o, open := <-lines:
			if !open {
				t.Fatal("the helper ended while paused")
			}
			if o.Screen != nil {
				last = *o.Screen
				quiet = time.After(time.Second)
			}
		case <-quiet:
			quiet = nil
		case <-cap:
			t.Fatal("still drawing 30s after the pause")
		}
	}

	send(t, w, map[string]any{"write": ""})
	until(t, lines, "running again", paused(false))
	if s := stat(t, pid); strings.HasPrefix(s, "T") {
		t.Fatalf("after a write the program's state is %q, still stopped", s)
	}
	until(t, lines, "drawing again", func(o out) bool { return o.Screen != nil && *o.Screen != last })

	send(t, w, map[string]any{"pause": true})
	until(t, lines, "paused again", paused(true))
	w.Close()
	select {
	case <-done:
	case <-time.After(outputWait):
		t.Fatal("the helper outlived its caller")
	}
	if b, _ := os.ReadFile(endFile); strings.TrimSpace(string(b)) != "term" {
		t.Errorf("the paused program was killed, not ended by its SIGTERM (%q)", b)
	}
	if alive(pid) {
		t.Errorf("the program (%s) outlived the helper", pid)
	}
}
