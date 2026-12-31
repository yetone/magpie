package proc

import (
	"errors"
	"time"
)

// ErrNoWork is a system that doesn't tell what processor time a process
// has used.
var ErrNoWork = errors.New("this system doesn't tell a process's processor time")

// Work is the processor time process pid itself has used so far, on every
// thread of it, in the user's code and in the system's for it. What its
// children used isn't in it.
func Work(pid int) (time.Duration, error) { return work(pid) }
