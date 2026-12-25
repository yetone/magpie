package proc

import (
	"errors"
	"time"
)

// ErrNoStart is a system that doesn't tell when a process started.
var ErrNoStart = errors.New("this system doesn't tell when a process started")

// Started is when process pid started, as the system recorded it. An
// error says it couldn't be read (gone, another user's, ErrNoStart), not
// that it started at any time.
func Started(pid int) (time.Time, error) { return startTime(pid) }

// StartStamp tells process pid from another given the same pid, before or
// after it: when it started, in the system's own words, to compare and not
// to read. It is the same however often it is asked and whatever is done to
// the clock meanwhile (Started's time on Linux moves with it). "" says it
// can't be told: no such process, one that has ended and is only not
// collected yet, another user's, a system that doesn't tell.
func StartStamp(pid int) string { return startStamp(pid) }
