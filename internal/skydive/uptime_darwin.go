package skydive

import (
	"time"

	"golang.org/x/sys/unix"
)

// uptime is how long the Mac has been awake since it started, the clock its
// pictures and its input events are timed by.
func uptime() time.Duration {
	var t unix.Timespec
	if unix.ClockGettime(unix.CLOCK_UPTIME_RAW, &t) != nil {
		return time.Since(launched)
	}
	return time.Duration(t.Nano())
}
