package awake

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A helper that dies after startup must be reaped while the hold is still
// requested, rather than waiting for an idle gateway to release it (#8482)
func TestTakeHoldReapsAHelperThatEndsLater(t *testing.T) {
	dir := t.TempDir()
	pidf := filepath.Join(dir, "pid")
	script := "#!/bin/sh\necho $$ > '" + pidf + "'\nexec sleep 600\n"
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	release, err := takeHold(false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	var pid int
	until := time.Now().Add(10 * time.Second)
	for {
		b, err := os.ReadFile(pidf)
		if err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if pid > 0 {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("the helper wrote no pid: %q, %v", b, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	// /proc keeps an exited, unreaped child too; observing it does not
	// accidentally reap it for the production code, as Wait4 would
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	until = time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(proc); os.IsNotExist(err) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if time.Now().After(until) {
			t.Fatal("the exited helper remains unreaped until the hold is released")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Capturing stderr must not make releasing the inhibitor wait forever for
// a descendant that inherited its pipe but survived the helper's signal
func TestTakeHoldReleaseDoesNotWaitForInheritedStderr(t *testing.T) {
	dir := t.TempDir()
	pidf := filepath.Join(dir, "child")
	script := "#!/bin/sh\nsleep 600 &\necho $! > '" + pidf + "'\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	release, err := takeHold(false)
	if err != nil {
		t.Fatal(err)
	}
	// the script may not have written it yet on a busy machine: wait for
	// the pid, not a duration
	var pid int
	until := time.Now().Add(10 * time.Second)
	for {
		b, err := os.ReadFile(pidf)
		if err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if pid > 0 {
			break
		}
		if time.Now().After(until) {
			release()
			t.Fatalf("the helper's child wrote no pid: %q, %v", b, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	clean := func() {
		if pid == 0 {
			return
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		var ws syscall.WaitStatus
		_, _ = syscall.Wait4(pid, &ws, 0, nil)
		pid = 0
	}
	defer clean()
	done := make(chan struct{})
	go func() { release(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		clean()
		<-done
		t.Fatal("release waited for a descendant to close its inherited stderr")
	}
}
