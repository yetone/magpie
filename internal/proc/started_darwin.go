package proc

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

func startTime(pid int) (time.Time, error) {
	kp, err := kinfo(pid)
	if err != nil {
		return time.Time{}, err
	}
	tv := kp.Proc.P_starttime
	return time.Unix(int64(tv.Sec), int64(tv.Usec)*1000), nil
}

func kinfo(pid int) (*unix.KinfoProc, error) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return nil, err
	}
	if int(kp.Proc.P_pid) != pid {
		return nil, errors.New("no such process")
	}
	return kp, nil
}

// startStamp is the time the kernel noted as the process started; it keeps
// it as it was when the clock is set.
func startStamp(pid int) string {
	const zombie = 5 // SZOMB in sys/proc.h
	kp, err := kinfo(pid)
	if err != nil || kp.Proc.P_stat == zombie {
		return ""
	}
	tv := kp.Proc.P_starttime
	return fmt.Sprintf("%d.%06d", tv.Sec, tv.Usec)
}
