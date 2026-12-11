package proc

// A Held is one of an app's processes and the memory it holds, in bytes:
// on macOS its footprint, the figure Activity Monitor's Memory column
// shows; its resident set on Linux and its working set on Windows.
type Held struct {
	PID, PPID int
	Name      string // its executable's file name, "" when not known
	Bytes     int64
}

// AppMemory lists root and the processes it answers for: every one started
// under it, at any depth, and on macOS also those the system holds it
// responsible for, which are where WebKit draws its window (their parent
// is launchd, and Activity Monitor lists each on a row of its own). A
// process that ended while it was read is left out. It asks the kernel,
// never another program, so it is read on a click, not on a poll.
func AppMemory(root int) ([]Held, error) { return appMemory(root) }
