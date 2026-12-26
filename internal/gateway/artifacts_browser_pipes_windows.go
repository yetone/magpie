package gateway

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// newChromePipe is one of the browser's pipes, by its two ends; chromeWrites
// says whether the browser's is the end that writes. A wait on one of Windows'
// unnamed pipes can't be given an end, so this one has a name, which nobody
// can guess. It takes a single caller, of this user, and that is the
// browser's end, opened here: had anyone come first, there is no pipe.
func newChromePipe(chromeWrites bool) (reads, writes *os.File, err error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, err
	}
	only, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, nil, err
	}
	name := `\\.\pipe\magpie-browser-` + rand.Text()
	at, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, nil, err
	}
	its := uint32(windows.GENERIC_READ)
	if chromeWrites {
		its = windows.GENERIC_WRITE
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: only}
	sa.Length = uint32(unsafe.Sizeof(sa))
	// both ways on this side, whichever is used: Go gives no deadline to an end
	// it may not ask how it is set, and one that only writes can't be asked
	h, err := windows.CreateNamedPipe(at, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_FIRST_PIPE_INSTANCE|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		1, 64<<10, 64<<10, 0, &sa)
	if err != nil {
		return nil, nil, fmt.Errorf("making the browser's pipe: %w", err)
	}
	magpies := os.NewFile(uintptr(h), name)
	sa.InheritHandle = 1
	end, err := windows.CreateFile(at, its, 0, &sa, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
	if err != nil {
		magpies.Close()
		return nil, nil, fmt.Errorf("opening the browser's pipe: %w", err)
	}
	chromes := os.NewFile(uintptr(end), name)
	if chromeWrites {
		return magpies, chromes, nil
	}
	return chromes, magpies, nil
}

func (e *chromeEnds) args() []string {
	return []string{"--remote-debugging-pipe", fmt.Sprintf("--remote-debugging-io-pipes=%d,%d", e.hears.Fd(), e.says.Fd())}
}

// give has cmd's process inherit the ends, and no other process: Go names
// each child the handles it gets.
func (e *chromeEnds) give(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.AdditionalInheritedHandles = []syscall.Handle{syscall.Handle(e.hears.Fd()), syscall.Handle(e.says.Fd())}
}
