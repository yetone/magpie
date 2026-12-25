package proc

import (
	"strconv"
	"time"

	"golang.org/x/sys/windows"
)

func startTime(pid int) (time.Time, error) {
	created, _, err := processTimes(pid)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(0, created.Nanoseconds()), nil
}

// processTimes are when pid's process was made, and ended: Windows keeps a
// process that has ended while anything holds a handle of it.
func processTimes(pid int) (created windows.Filetime, ended bool, err error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return created, false, err
	}
	defer windows.CloseHandle(h)
	var exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return created, false, err
	}
	var code uint32
	err = windows.GetExitCodeProcess(h, &code)
	const stillActive = 259
	return created, err == nil && code != stillActive, nil
}

func startStamp(pid int) string {
	created, ended, err := processTimes(pid)
	if err != nil || ended {
		return ""
	}
	return strconv.FormatUint(uint64(created.HighDateTime)<<32|uint64(created.LowDateTime), 10)
}
