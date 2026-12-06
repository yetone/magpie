package applog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/proc"
)

// stillActive is what GetExitCodeProcess answers for a process that runs.
const stillActive = 259

// pidState says whether a process pid runs. A process that exited can
// still be opened while another holds a handle to it, so its exit code is
// read too.
func pidState(pid int) int {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return procGone
		}
		return procUnknown
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return procUnknown
	}
	if code == stillActive {
		return procRuns
	}
	return procGone
}

// systemRecord is what Windows' Application log recorded of the run m's
// end: a crash outside Go's code, or its being ended as not responding.
func systemRecord(m runMark) string {
	since := m.Started
	if since.IsZero() {
		since = time.Now().Add(-30 * 24 * time.Hour)
	}
	q := fmt.Sprintf("*[System[(Provider[@Name='Application Error'] or Provider[@Name='Application Hang']) and TimeCreated[@SystemTime>='%s']]]", since.UTC().Format("2006-01-02T15:04:05.000Z"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := proc.CommandContext(ctx, "wevtutil", "qe", "Application", "/q:"+q, "/f:xml", "/rd:true", "/c:200").Output()
	if err != nil {
		return ""
	}
	return eventsOf(bytes.NewReader(out), m.PID)
}
