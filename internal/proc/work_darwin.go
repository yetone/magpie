package proc

import (
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/yetone/magpie/internal/proc/bare"
)

// ticksASecond is the rate of the clock the kernel counts a process's time
// in: 24 MHz on Apple silicon, 1 GHz (nanoseconds) on an Intel Mac.
var ticksASecond = sync.OnceValues(func() (uint64, error) {
	return unix.SysctlUint64("hw.tbfrequency")
})

func work(pid int) (time.Duration, error) {
	hz, err := ticksASecond()
	if err != nil {
		return 0, err
	}
	if hz == 0 {
		return 0, ErrNoWork
	}
	n, err := bare.Ticks(pid)
	if err != nil {
		return 0, err
	}
	return time.Duration(n/hz)*time.Second + time.Duration(n%hz*uint64(time.Second)/hz), nil
}
