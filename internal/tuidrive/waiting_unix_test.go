//go:build darwin || linux

package tuidrive

import (
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestUnder(t *testing.T) {
	all := []process{
		{pid: 1, name: "launchd"},
		// a child listed before its parent
		{pid: 102, ppid: 101, name: "sleep"},
		{pid: 100, ppid: 1, name: "claude"},
		{pid: 101, ppid: 100, name: "security"},
		{pid: 103, ppid: 1, name: "other"},
	}
	var got []string
	for _, p := range under(all, 100) {
		got = append(got, p.name)
	}
	if !slices.Equal(got, []string{"security", "sleep"}) {
		t.Fatalf("%q", got)
	}
	if got := under(all, 999); len(got) != 0 {
		t.Fatalf("under a pid that isn't there: %v", got)
	}
}

// What an agent runs is read with no other program: none is on the PATH.
func TestWaitingRunsNothing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cmd := exec.Command("/bin/sh", "-c", "/bin/sleep 61 & wait")
	// a group of its own, for both to be ended
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	begun := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	term := &Term{child: child{cmd: cmd}}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	// the shell first, then its fork, then sleep; and a second of age, for
	// one in another unit to show
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		cmds, rss, ok := term.Waiting()
		if ok && rss > 0 && len(cmds) == 1 && cmds[0].Args == "/bin/sleep 61" && cmds[0].Age >= time.Second {
			if most := time.Since(begun) + time.Second; cmds[0].Age > most {
				t.Fatalf("sleep has run %s, begun at most %s ago", cmds[0].Age, most)
			}
			if rss > 256<<10 {
				t.Fatalf("a shell of %d KiB", rss)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%+v, %d KiB, %v", cmds, rss, ok)
		}
	}
}

// A process that is gone is not known to run nothing.
func TestWaitingOnOneGone(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if cmds, rss, ok := (&Term{child: child{cmd: cmd}}).Waiting(); ok {
		t.Fatalf("%+v, %d KiB", cmds, rss)
	}
}

// A look the kernel holds isn't waited for past waitingLongest: the line
// it is for has to be out before its caller is gone.
func TestWaitingIsBounded(t *testing.T) {
	was, look := waitingLongest, lookUnder
	held := make(chan struct{})
	t.Cleanup(func() { waitingLongest, lookUnder = was, look; close(held) })
	waitingLongest = 20 * time.Millisecond
	lookUnder = func(int) ([]Running, int64, error) { <-held; return nil, 1, nil }
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		_, _, ok := (&Term{child: child{cmd: cmd}}).Waiting()
		done <- ok
	}()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("a look that never came back told something")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("still waiting for the look")
	}
}
