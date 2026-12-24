//go:build !windows

package pii

import (
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/redact"
)

// On Windows what pf-serve starts is in its job and ends with it.
func init() {
	startLeft = func() int {
		self, _ := os.Executable()
		c := exec.Command(self)
		c.Env = append(os.Environ(), fakeVar+"=left")
		c.Stderr = os.Stderr
		// a session of its own, out of reach of the tree's sweep
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			return 0
		}
		return c.Process.Pid
	}
}

// A pf-serve that died while something it started keeps its stderr open:
// the request isn't left waiting for an end that never comes, and what
// was read of it is said.
func TestGPUDeathLeavingItsStderr(t *testing.T) {
	log, gpu := gpuInstall(t, "gpudiesleft")
	old, grace := beforeRead, proc.OutputGrace
	held := 0
	beforeRead = func(h *helper) {
		if !h.hello.GPU {
			return
		}
		// its exit seen and its words read, stderr isn't at its end
		<-h.exited
		for !strings.Contains(h.stderr.String(), "device lost") {
			time.Sleep(time.Millisecond)
		}
		select {
		case <-h.copied:
		default:
			held++
		}
	}
	proc.OutputGrace = 100 * time.Millisecond
	t.Cleanup(func() { beforeRead, proc.OutputGrace = old, grace })

	found, pids, err := findPastLeft(t, log)
	if err != nil || !reflect.DeepEqual(found, [][]redact.Found{{person(3, 8)}}) {
		t.Fatalf("Find = %v, %v", found, err)
	}
	if starts := fakeLines(t, log, "start"); !reflect.DeepEqual(starts, []string{gpu, gpu, "start pf-serve CPU"}) {
		t.Fatalf("starts = %q", starts)
	}
	if held != 2 || len(pids) != 2 {
		t.Fatalf("stderr held open %d times by %v, want 2: the test shows nothing", held, pids)
	}
	if st := Now(); st.Device != "CPU" || !strings.Contains(st.GPUError, "device lost") || !st.GPUReset {
		t.Fatalf("Now = %+v, want on the CPU saying the GPU was reset", st)
	}
}

// The same for one that ends while it loads the model on the GPU.
func TestGPUResetWhileLoadingLeavingItsStderr(t *testing.T) {
	log, gpu := gpuInstall(t, "gpulostloadleft")
	was, old := giveUp, beforeCopy
	var h atomic.Pointer[helper]
	var held atomic.Int32
	beforeCopy = func(it *helper) { h.Store(it) }
	// the rest of its stderr is given up on once its words are read, not
	// after a duration
	giveUp = func(d time.Duration) <-chan time.Time {
		if d != proc.OutputGrace {
			return was(d)
		}
		it, up := h.Load(), make(chan time.Time, 1)
		go func() {
			for !strings.Contains(it.stderr.String(), "ErrorDeviceLost") {
				time.Sleep(time.Millisecond)
			}
			select {
			case <-it.copied:
			default:
				held.Add(1)
			}
			up <- time.Now()
		}()
		return up
	}
	t.Cleanup(func() { giveUp, beforeCopy = was, old })

	found, pids, err := findPastLeft(t, log)
	if err != nil || !reflect.DeepEqual(found, [][]redact.Found{{person(3, 8)}}) {
		t.Fatalf("Find = %v, %v", found, err)
	}
	if starts := fakeLines(t, log, "start"); !reflect.DeepEqual(starts, []string{gpu, "start pf-serve CPU"}) {
		t.Fatalf("starts = %q", starts)
	}
	if held.Load() != 1 || len(pids) != 1 {
		t.Fatalf("stderr held open %d times by %v, want 1: the test shows nothing", held.Load(), pids)
	}
	if st := Now(); st.Device != "CPU" || !strings.Contains(st.GPUError, "ErrorDeviceLost") || !st.GPUReset {
		t.Fatalf("Now = %+v, want on the CPU saying the GPU was reset", st)
	}
}

// findPastLeft is Find where a stand-in leaves processes running that hold
// its stderr. They are ended with the answer, or after a minute without
// one, which fails the test; it gives their pids.
func findPastLeft(t *testing.T, log string) ([][]redact.Found, []int, error) {
	t.Helper()
	type answer struct {
		found [][]redact.Found
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		found, err := Find([]string{"hi Alice"})
		done <- answer{found, err}
	}()
	var got answer
	late := false
	select {
	case got = <-done:
	case <-time.After(time.Minute):
		late = true
	}
	var pids []int
	for _, l := range fakeLines(t, log, "left ") {
		if pid, _ := strconv.Atoi(strings.TrimPrefix(l, "left ")); pid > 0 {
			pids = append(pids, pid)
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	if late {
		<-done // their stderr let go
		t.Fatal("no answer in a minute, with pf-serve's stderr held open")
	}
	return got.found, pids, got.err
}
