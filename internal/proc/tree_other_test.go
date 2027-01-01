//go:build !windows

package proc

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// startSh runs script in a tree and gives the pid its first line names.
func startSh(t *testing.T, script string) (*Tree, int) {
	t.Helper()
	cmd := Command("/bin/sh", "-c", script)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := StartTree(cmd)
	if err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("no pid from the script: %q", line)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return tree, pid
}

func gone(pid int) bool {
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
	}
	return false
}

// Killing a command ends what it started, not only the command.
func TestTreeKillEndsChildren(t *testing.T) {
	tree, child := startSh(t, "sleep 600 >/dev/null 2>&1 & echo $!; wait")
	done := make(chan struct{})
	go func() { _ = tree.Wait(); close(done) }()
	tree.Kill()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the command outlived Kill")
	}
	if !gone(child) {
		t.Fatalf("its child %d outlived Kill", child)
	}
	tree.Kill() // once waited for, a no-op
}

// A command that ends by itself takes what it left running with it.
func TestTreeWaitEndsWhatWasLeft(t *testing.T) {
	tree, child := startSh(t, "sleep 600 >/dev/null 2>&1 & echo $!")
	if err := tree.Wait(); err != nil {
		t.Fatal(err)
	}
	if !gone(child) {
		t.Fatalf("its child %d outlived it", child)
	}
}

// Stop lets the command clean up before its tree ends: Claude Code removes
// the OAuth refresh lock it holds on SIGTERM, which a SIGKILL left behind
// (#2195). What it started still ends with it.
func TestTreeStopLetsItCleanUp(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "refresh.lock")
	tree, child := startSh(t, `sleep 600 >/dev/null 2>&1 & echo $!; trap 'rmdir "`+lock+`"; exit 0' TERM; mkdir "`+lock+`"; while :; do sleep 0.02; done`)
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(lock); err == nil {
			break
		} else if time.Now().After(end) {
			t.Fatal("the lock was never made")
		}
	}
	go func() { _ = tree.Wait() }()
	select {
	case <-tree.Stop(time.Minute):
	case <-time.After(10 * time.Second):
		t.Fatal("Stop never ended a command that exits on SIGTERM")
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("the command's lock is left after Stop: %v", err)
	}
	if !gone(child) {
		t.Fatalf("its child %d outlived Stop", child)
	}
}

// A command that doesn't end when asked is killed, tree and all, once the
// grace has passed; a second Stop shares the first's.
func TestTreeStopKillsOneThatStays(t *testing.T) {
	tree, child := startSh(t, `sleep 600 >/dev/null 2>&1 & echo $!; trap '' TERM; while :; do sleep 0.02; done`)
	go func() { _ = tree.Wait() }()
	first := tree.Stop(50 * time.Millisecond)
	if second := tree.Stop(time.Hour); second != first {
		t.Fatal("a second Stop started a grace of its own")
	}
	select {
	case <-first:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop never killed a command that ignores SIGTERM")
	}
	if !gone(child) {
		t.Fatalf("its child %d outlived Stop", child)
	}
	tree.Kill() // ended already: a no-op
}

// A command ended with its children ends them, and says their command
// lines, whether or not ps answers: ps -A hung for a minute on a Mac at a
// load of 500, and git was left running with its half clone (#11418).
func TestEndWithChildrenNeedsNoPS(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ps"), []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	// the child holds the pipe until it ends
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	cmd := CommandContext(ctx, "/bin/sh", "-c", "/bin/sleep 61 1 & echo started; wait")
	cmd.Stdout = w
	var said []string
	EndWithChildren(cmd, func(args []string) { said = args })
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	_ = r.SetReadDeadline(time.Now().Add(30 * time.Second))
	out := bufio.NewReader(r)
	if line, err := out.ReadString('\n'); err != nil {
		t.Fatalf("the command said %q: %v", line, err)
	}
	// till the shell's child is sleep, not the shell's own copy yet
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if k := startedUnder(cmd.Process.Pid, startedLongest, commandLine); len(k) == 1 && strings.HasPrefix(k[0].Args, "/bin/sleep") {
			break
		}
	}
	stop()
	_ = cmd.Wait()
	if len(said) != 1 || said[0] != "/bin/sleep 61 1" {
		t.Errorf("ended %q, want its child's command line", said)
	}
	if _, err := io.ReadAll(out); err != nil {
		t.Errorf("the child is running still: %v", err)
	}
}

// A command line that takes long to read holds no child back: what was
// found once the time is up is ended, with the command lines read by then.
// On a busy Mac reading them took over the 10 s, nothing was ended, and
// git lived on with its half clone (#11581, #11622).
func TestEndWithChildrenEndsThemAllPastASlowRead(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	// both children hold the pipe until they end
	cmd := CommandContext(ctx, "/bin/sh", "-c", "/bin/sleep 61 1 & /bin/sleep 62 2 & echo started; wait")
	cmd.Stdout = w
	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	slow := func(pid int) string {
		args := commandLine(pid)
		if args == "/bin/sleep 62 2" {
			<-held
		}
		return args
	}
	var said []string
	// the time covers listing the processes too, which alone took over
	// 300 ms on a busy Mac
	endWithChildren(cmd, func(args []string) { said = args }, 5*time.Second, slow)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	_ = r.SetReadDeadline(time.Now().Add(30 * time.Second))
	out := bufio.NewReader(r)
	if line, err := out.ReadString('\n'); err != nil {
		t.Fatalf("the command said %q: %v", line, err)
	}
	// till both of the shell's children are sleep, not its own copies yet
	var sleeps []Kin
	for end := time.Now().Add(20 * time.Second); len(sleeps) < 2 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		sleeps = sleeps[:0]
		for _, k := range startedUnder(cmd.Process.Pid, startedLongest, commandLine) {
			if strings.HasPrefix(k.Args, "/bin/sleep 6") {
				sleeps = append(sleeps, k)
			}
		}
	}
	if len(sleeps) < 2 {
		t.Fatalf("the children are %v, want both sleeps", sleeps)
	}
	t.Cleanup(func() {
		for _, k := range sleeps {
			if commandLine(k.PID) == k.Args {
				_ = syscall.Kill(k.PID, syscall.SIGKILL)
			}
		}
	})
	stop()
	_ = cmd.Wait()
	_ = r.SetReadDeadline(time.Now().Add(30 * time.Second))
	if len(said) != 1 || said[0] != "/bin/sleep 61 1" {
		t.Errorf("ended %q, want the one command line read in time", said)
	}
	if _, err := io.ReadAll(out); err != nil {
		t.Errorf("a child is running still: %v", err)
	}
}
