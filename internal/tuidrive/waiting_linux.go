package tuidrive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// clockTicks is USER_HZ, the unit of a process's start in its stat: 100
// on every Linux.
const clockTicks = 100

// processes lists every process from its /proc/<pid>/stat.
func processes() ([]process, error) {
	var up unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &up); err != nil {
		return nil, err
	}
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var ps []process
	for _, e := range ents {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue // ended since
		}
		if p, ok := statProcess(b, time.Duration(up.Nano())); ok {
			ps = append(ps, p)
		}
	}
	return ps, nil
}

// statProcess reads a stat line, up after the computer started: pid
// (name) state ppid … with its start, in ticks since the computer's own,
// the 22nd field. The name can hold spaces and parentheses, so the fields
// after it are counted from the last ')'.
func statProcess(b []byte, up time.Duration) (process, bool) {
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open <= 0 || end < open {
		return process{}, false
	}
	// f[0] is the 3rd field, the state
	f := strings.Fields(string(b[end+1:]))
	if len(f) < 20 {
		return process{}, false
	}
	pid, err1 := strconv.Atoi(strings.TrimSpace(string(b[:open])))
	ppid, err2 := strconv.Atoi(f[1])
	start, err3 := strconv.ParseInt(f[19], 10, 64)
	if errors.Join(err1, err2, err3) != nil {
		return process{}, false
	}
	return process{pid: pid, ppid: ppid, age: up - time.Duration(start)*(time.Second/clockTicks), name: string(b[open+1 : end])}, true
}

// residentKiB is pid's resident memory, the 2nd field of its statm, in
// pages.
func residentKiB(pid int) (int64, error) {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "statm"))
	if err != nil {
		return 0, err
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0, errors.New("unreadable /proc statm")
	}
	pages, err := strconv.ParseInt(f[1], 10, 64)
	return pages * int64(os.Getpagesize()) >> 10, err
}

// arguments is pid's command line, its arguments joined with spaces as ps
// joins them, "" when there is none.
func arguments(pid int) string {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return ""
	}
	return string(bytes.ReplaceAll(bytes.TrimRight(b, "\x00"), []byte{0}, []byte{' '}))
}
