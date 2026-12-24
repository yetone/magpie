//go:build !windows && !darwin

package proc

import (
	"os"
	"strconv"
	"strings"
)

// commandLine is a process's command line as ps prints it, its arguments
// apart by a space; "" when it can't be read.
func commandLine(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return ""
	}
	return strings.TrimRight(strings.ReplaceAll(string(b), "\x00", " "), " ")
}
