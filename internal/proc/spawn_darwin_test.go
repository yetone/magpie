//go:build darwin && cgo

package proc

import (
	"context"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// Every command os/exec would start is started by posix_spawn, and one that
// can't be is left as it was for os/exec to word the error.
func TestRunOfSpawns(t *testing.T) {
	for _, c := range ranCases(t) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmd := c.cmd()
			was := *cmd
			ran, _ := runSpawned(cmd)
			if ran == c.forked {
				t.Fatalf("started by posix_spawn: %v", ran)
			}
			if !ran && (cmd.Process != nil || cmd.ProcessState != nil || !reflect.DeepEqual(cmd.Env, was.Env) || cmd.Dir != was.Dir) {
				t.Fatalf("a command nothing was started for is changed: %+v", cmd)
			}
			if ran && cmd.ProcessState == nil {
				t.Fatal("no state")
			}
		})
	}
	// what posix_spawn isn't asked to do
	cmd := Command("/bin/echo", "x")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if ran, _ := runSpawned(cmd); ran {
		t.Error("a process group of its own was asked for, and posix_spawn ran it without")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	cmd = Command("/bin/echo", "x")
	cmd.ExtraFiles = []*os.File{w}
	if ran, _ := runSpawned(cmd); ran {
		t.Error("posix_spawn ran a command without the file it was to have")
	}
}

// This Go keeps a command's context where contextOf reads it: without it
// every command would go back to fork.
func TestContextOf(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if got, known := contextOf(exec.CommandContext(ctx, "x")); !known || got != ctx {
		t.Errorf("%v, %v", got, known)
	}
	if got, known := contextOf(exec.Command("x")); !known || got != nil {
		t.Errorf("a command with none: %v, %v", got, known)
	}
}

// The child has the three files of its own and none of magpie's, one that
// isn't close-on-exec included.
func TestOutputOfHandsOnNoFile(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	kept, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(kept)
	out, err := OutputOf(Command("/bin/sh", "-c", "for i in 3 4 5 6 7 8 9; do { : <&$i; } 2>/dev/null && echo $i; done; echo none"))
	if err != nil || strings.TrimSpace(string(out)) != "none" {
		t.Fatalf("%q, %v", out, err)
	}
}

// What a command run this way leaves running answers to magpie, as one of
// os/exec's does: macOS asks the user in magpie's name, whose permission
// they gave.
func TestOutputOfAnswersToMagpie(t *testing.T) {
	self := Responsible(os.Getpid())
	if self == 0 || !ChildrenAnswerToStarter() {
		t.Skip("no responsible process to pass on (#4795)")
	}
	if got := Responsible(startsLeft(t, OutputOf)); got != self {
		t.Fatalf("answers to %d, want %d as this process does", got, self)
	}
}

type leaf struct {
	next *leaf
	_    [6]uintptr
}

// The collection after a command finds the heap's pages as they were. fork
// left every one to be copied at the first write to it, and Go writes its
// marks into the pages of small objects: nearly all of them faulted (19,000
// faults and twice the CPU with 305 MB live).
func TestRunOfLeavesPagesAlone(t *testing.T) {
	if raceOn {
		t.Skip("the race detector's own pages are counted too")
	}
	const size = 64 << 20
	var head *leaf
	for range size / 56 {
		head = &leaf{next: head}
	}
	runtime.GC()
	runtime.GC()
	faults := func() int64 {
		var u syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
			t.Fatal(err)
		}
		return u.Minflt + u.Majflt
	}
	// A machine short of memory takes pages of its own accord, and those
	// fault too (1,476 on CI), so it is asked again: after a fork it is over
	// 5,000 every time, and 0 to 4 when nothing is copied.
	pages := int64(size / os.Getpagesize())
	least := int64(1) << 60
	for range 10 {
		if _, err := OutputOf(Command("/usr/bin/true")); err != nil {
			t.Fatal(err)
		}
		was := faults()
		runtime.GC()
		if least = min(least, faults()-was); least <= pages/2 {
			break
		}
	}
	runtime.KeepAlive(head)
	if least > pages/2 {
		t.Errorf("the collection after a command took %d page faults, for %d pages of small objects", least, pages)
	}
}
