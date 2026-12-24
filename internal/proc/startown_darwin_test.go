//go:build darwin && cgo

package proc

import (
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// What StartOwn starts answers for itself, reads and writes the one socket
// it is given, and has no other file of this process's.
func TestStartOwn(t *testing.T) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	ours, theirs := os.NewFile(uintptr(fds[0]), "ours"), os.NewFile(uintptr(fds[1]), "theirs")
	defer ours.Close()
	c := Command("/bin/sh", "-c", `read a; echo "$a $V"; echo gone >&2; ls /dev/fd | tr '\n' ' '; read b; exit 4`)
	c.Env = []string{"PATH=/bin:/usr/bin", "V=v"}
	p, err := StartOwn(c, theirs)
	theirs.Close()
	if err != nil {
		t.Fatal(err)
	}
	if got := Responsible(p.Pid); got != p.Pid && Responsible(os.Getpid()) != 0 {
		t.Errorf("it answers to %d, want itself, %d", got, p.Pid)
	}
	io.WriteString(ours, "said\n")
	b := make([]byte, 256)
	var out string
	for !strings.Contains(out, " 2 ") {
		n, err := ours.Read(b)
		if err != nil {
			t.Fatalf("%q, %v", out, err)
		}
		out += string(b[:n])
	}
	said, files, _ := strings.Cut(out, "\n")
	if said != "said v" {
		t.Errorf("it said %q", out)
	}
	// 0, 1, 2 and ls's own look at the folder
	for _, f := range strings.Fields(files) {
		if n, err := strconv.Atoi(f); err != nil || n > 4 {
			t.Errorf("it has the files %q", files)
		}
	}
	io.WriteString(ours, "\n")
	st, err := p.Wait()
	if err != nil || st.ExitCode() != 4 {
		t.Errorf("it ended with %v, %v", st, err)
	}
	if _, err := StartOwn(&exec.Cmd{Path: "/nowhere", Args: []string{"/nowhere"}}, ours); err == nil {
		t.Error("a program that isn't there started")
	}
}
