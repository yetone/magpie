//go:build !windows

package pii

import (
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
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
	left := func() (pids []int) {
		for _, l := range fakeLines(t, log, "left ") {
			if pid, _ := strconv.Atoi(strings.TrimPrefix(l, "left ")); pid > 0 {
				pids = append(pids, pid)
			}
		}
		return pids
	}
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
	pids := left()
	for _, pid := range pids {
		syscall.Kill(pid, syscall.SIGKILL)
	}
	if late {
		<-done // their stderr let go
		t.Fatal("no answer in a minute, with pf-serve's stderr held open")
	}
	if got.err != nil || !reflect.DeepEqual(got.found, [][]redact.Found{{person(3, 8)}}) {
		t.Fatalf("Find = %v, %v", got.found, got.err)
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
