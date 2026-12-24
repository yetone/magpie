package awake

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// nobodyTells keeps a test from asking the desktop it runs on.
func nobodyTells(t *testing.T) {
	t.Helper()
	was := watchPresence
	watchPresence = func(context.Context, time.Duration) (<-chan bool, error) {
		return nil, errors.New("a test's desktop tells nothing")
	}
	t.Cleanup(func() { watchPresence = was })
}

// inhibitors puts a systemd-inhibit on the PATH that runs script, whose $1
// is --what=idle or --what=sleep, and returns the folder it writes to.
func inhibitors(t *testing.T, script string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	script = "#!/bin/sh\ncd '" + dir + "' || exit 9\n" + script
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// helperPid waits for the pid a helper writes to file, other than was.
func helperPid(t *testing.T, file string, was int) int {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for {
		b, err := os.ReadFile(file)
		if pid, _ := strconv.Atoi(strings.TrimSpace(string(b))); pid > 0 && pid != was {
			return pid
		}
		if time.Now().After(until) {
			t.Fatalf("no new pid in %s: %q, %v", filepath.Base(file), b, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func running(pid int) bool {
	_, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid)))
	return err == nil
}

func waitEnded(t *testing.T, pid int, what string) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for running(pid) {
		if time.Now().After(until) {
			t.Fatalf("%s is still held", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// With sleep held off all along, logind refuses the power key and a menu's
// Sleep as well (akic404): it is held only while nobody is there, and idle
// all along
func TestSomebodyThereCanChooseSleep(t *testing.T) {
	dir := inhibitors(t, "echo $$ > \"pid$1\"\nexec sleep 600\n")
	idleFile, sleepFile := filepath.Join(dir, "pid--what=idle"), filepath.Join(dir, "pid--what=sleep")
	told := make(chan bool)
	was := watchPresence
	watchPresence = func(ctx context.Context, after time.Duration) (<-chan bool, error) {
		to := make(chan bool)
		go func() {
			defer close(to)
			for {
				select {
				case away := <-told:
					to <- away
				case <-ctx.Done():
					return
				}
			}
		}()
		return to, nil
	}
	t.Cleanup(func() { watchPresence = was })
	release, err := takeHold(false)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	defer func() {
		if !released {
			release()
		}
	}()
	idle, sleep := helperPid(t, idleFile, 0), helperPid(t, sleepFile, 0)
	if !running(idle) || !running(sleep) {
		t.Fatal("on a computer nobody is known to be at, both are held")
	}

	told <- false
	waitEnded(t, sleep, "sleep, with somebody there,")
	if !running(idle) {
		t.Fatal("idle was let go of too")
	}

	told <- true
	again := helperPid(t, sleepFile, sleep)
	if !running(idle) {
		t.Fatal("idle was let go of")
	}

	release()
	released = true
	if running(idle) || running(again) {
		t.Fatalf("released, yet idle runs = %v, sleep = %v", running(idle), running(again))
	}
}

func TestSleepRefusedLetsIdleGo(t *testing.T) {
	nobodyTells(t)
	dir := inhibitors(t, "echo $$ > \"pid$1\"\n[ \"$1\" = --what=sleep ] && { echo 'Access denied' >&2; exit 1; }\nexec sleep 600\n")
	if _, err := takeHold(false); err == nil || !strings.Contains(err.Error(), "Access denied") {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if idle := helperPid(t, filepath.Join(dir, "pid--what=idle"), 0); running(idle) {
		t.Fatal("idle is held though the hold was refused")
	}
}

// A helper that dies after startup must be reaped while the hold is still
// requested, rather than waiting for an idle gateway to release it (#8482)
func TestTakeHoldReapsAHelperThatEndsLater(t *testing.T) {
	nobodyTells(t)
	dir := inhibitors(t, "echo $$ > \"pid$1\"\nexec sleep 600\n")
	release, err := takeHold(false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, what := range []string{"idle", "sleep"} {
		pid := helperPid(t, filepath.Join(dir, "pid--what="+what), 0)
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		// /proc keeps an exited, unreaped child too; observing it does not
		// accidentally reap it for the production code, as Wait4 would
		waitEnded(t, pid, "the exited helper, unreaped until the release, for "+what)
	}
}

// Capturing stderr must not make releasing the inhibitor wait forever for
// a descendant that inherited its pipe but survived the helper's signal
func TestTakeHoldReleaseDoesNotWaitForInheritedStderr(t *testing.T) {
	nobodyTells(t)
	dir := inhibitors(t, "sleep 600 &\necho $! > \"pid$1\"\nwait\n")
	release, err := takeHold(false)
	if err != nil {
		t.Fatal(err)
	}
	// the scripts may not have written them yet on a busy machine:
	// helperPid waits for the pids, not a duration
	var pids []int
	for _, what := range []string{"idle", "sleep"} {
		pids = append(pids, helperPid(t, filepath.Join(dir, "pid--what="+what), 0))
	}
	clean := func() {
		for _, pid := range pids {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			var ws syscall.WaitStatus
			_, _ = syscall.Wait4(pid, &ws, 0, nil)
		}
		pids = nil
	}
	defer clean()
	done := make(chan struct{})
	go func() { release(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		clean()
		<-done
		t.Fatal("release waited for a descendant to close its inherited stderr")
	}
}
