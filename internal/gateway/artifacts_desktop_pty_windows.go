//go:build windows

package gateway

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/proc"
)

var errNoDesktopPTY = errors.New("native pty unavailable on this platform")

func openDesktopPTY(_, _ int) (*os.File, *os.File, error) {
	return nil, nil, errNoDesktopPTY
}

func resizeDesktopPTY(_ *os.File, _, _ int) error { return nil }

func setDesktopPTYAttr(_ any) {}

var (
	kernel32PTY                       = windows.NewLazySystemDLL("kernel32.dll")
	procCreatePseudoConsole           = kernel32PTY.NewProc("CreatePseudoConsole")
	procResizePseudoConsole           = kernel32PTY.NewProc("ResizePseudoConsole")
	procClosePseudoConsole            = kernel32PTY.NewProc("ClosePseudoConsole")
	procInitializeProcThreadAttrList  = kernel32PTY.NewProc("InitializeProcThreadAttributeList")
	procUpdateProcThreadAttribute     = kernel32PTY.NewProc("UpdateProcThreadAttribute")
	procDeleteProcThreadAttributeList = kernel32PTY.NewProc("DeleteProcThreadAttributeList")
)

const (
	winProcThreadAttributePseudoConsole = 0x00020016
	winExtendedStartupInfoPresent       = 0x00080000
	winCreateUnicodeEnvironment         = 0x00000400
)

type winCoord struct {
	X int16
	Y int16
}

type winStartupInfoEx struct {
	StartupInfo   windows.StartupInfo
	AttributeList unsafe.Pointer
}

type winConPTY struct {
	mu      sync.Mutex
	hpc     windows.Handle
	inW     *os.File
	outR    *os.File
	procH   windows.Handle
	threadH windows.Handle
	jobH    windows.Handle
	pid     int
	closed  bool
}

func clampWinPTYSize(cols, rows int) (int16, int16) {
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	if cols > 500 {
		cols = 500
	}
	if rows > 500 {
		rows = 500
	}
	return int16(cols), int16(rows)
}

// desktopShell is the system's own shell and what has it run a line. Its
// whole path: a cmd.exe in magpie's folder is somebody else's.
func desktopShell() (bin, flag string) { return proc.ComSpec(), "/C" }

// desktopBin is bin as a page's command names it, whole when it is a path
// of the folder it runs in: os/exec finds the .cmd that .\shim is only as
// it starts it, after proc has quoted what a .cmd needs quoted.
func desktopBin(bin, dir string) string {
	if bin == "" || filepath.Base(bin) == bin || filepath.IsAbs(bin) {
		return bin
	}
	at := bin
	if filepath.VolumeName(bin) == "" && !os.IsPathSeparator(bin[0]) {
		at = filepath.Join(dir, bin)
	}
	if whole, err := filepath.Abs(at); err == nil {
		return whole
	}
	return bin
}

// winPTYCommand is the program a page's terminal runs, found and quoted as
// every program magpie runs is (proc). CreateProcess, given a bare name,
// looks beside magpie.exe and in magpie's current folder before the
// system's own: a cmd.exe put beside a magpie in the download folder would
// run. And it hands a .cmd to cmd.exe with an argument's & as a command.
func winPTYCommand(bin string, args []string, dir string, env []string) (cmd *exec.Cmd, line string, err error) {
	if dir != "" {
		if dir, err = filepath.Abs(dir); err != nil {
			return nil, "", err
		}
	}
	cmd = proc.Command(bin, args...)
	cmd.Dir, cmd.Env = dir, env
	if cmd.Err != nil {
		return nil, "", cmd.Err
	}
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.CmdLine != "" {
		return cmd, cmd.SysProcAttr.CmdLine, nil
	}
	return cmd, windows.ComposeCommandLine(cmd.Args), nil
}

func buildWinEnvBlock(env []string) *uint16 {
	if len(env) == 0 {
		return nil
	}
	var buf []uint16
	for _, kv := range env {
		if kv == "" || strings.ContainsRune(kv, 0) {
			continue
		}
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			continue
		}
		buf = append(buf, u...)
	}
	buf = append(buf, 0)
	if len(buf) == 1 {
		buf = append(buf, 0)
	}
	return &buf[0]
}

// startPlatformPTY starts bin attached to a native Windows ConPTY (Windows 10 1809+)
// with a kill-on-close Job Object so child trees are terminated cleanly.
func startPlatformPTY(bin string, args []string, dir string, env []string, cols, rows int) (desktopPTYHandle, error) {
	if err := procCreatePseudoConsole.Find(); err != nil {
		return nil, errNoDesktopPTY
	}
	cmd, line, err := winPTYCommand(bin, args, dir, env)
	if err != nil {
		return nil, err
	}

	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return nil, err
	}

	cx, cy := clampWinPTYSize(cols, rows)
	coord := uintptr(uint16(cx)) | (uintptr(uint16(cy)) << 16)
	var hpc windows.Handle
	hr, _, _ := procCreatePseudoConsole.Call(coord, uintptr(inR), uintptr(outW), 0, uintptr(unsafe.Pointer(&hpc)))
	// ConPTY duplicates these ends internally.
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)
	if hr != 0 {
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, fmt.Errorf("CreatePseudoConsole failed: 0x%x", hr)
	}

	var attrSize uintptr
	_, _, _ = procInitializeProcThreadAttrList.Call(0, 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if attrSize == 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, errors.New("InitializeProcThreadAttributeList returned zero size")
	}
	attrBuf := make([]byte, attrSize)
	attrPtr := unsafe.Pointer(&attrBuf[0])
	r1, _, e1 := procInitializeProcThreadAttrList.Call(uintptr(attrPtr), 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if r1 == 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, e1
	}
	defer procDeleteProcThreadAttributeList.Call(uintptr(attrPtr))

	r2, _, e2 := procUpdateProcThreadAttribute.Call(
		uintptr(attrPtr),
		0,
		winProcThreadAttributePseudoConsole,
		uintptr(hpc),
		unsafe.Sizeof(hpc),
		0,
		0,
	)
	if r2 == 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, e2
	}

	var siEx winStartupInfoEx
	siEx.StartupInfo.Cb = uint32(unsafe.Sizeof(siEx))
	siEx.AttributeList = attrPtr
	// standard handles of none: without this, magpie's own are the
	// program's, and it draws into them rather than the console
	// (microsoft/terminal#11276)
	siEx.StartupInfo.Flags = windows.STARTF_USESTDHANDLES

	appPtr, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, err
	}
	cmdLine, err := windows.UTF16PtrFromString(line)
	if err != nil {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, err
	}
	var dirPtr *uint16
	if cmd.Dir != "" {
		dirPtr, _ = windows.UTF16PtrFromString(cmd.Dir)
	}
	// each name once, the page's own value rather than magpie's
	envPtr := buildWinEnvBlock(cmd.Environ())
	flags := uint32(winExtendedStartupInfoPresent)
	if envPtr != nil {
		flags |= winCreateUnicodeEnvironment
	}

	var pi windows.ProcessInformation
	if err := windows.CreateProcess(appPtr, cmdLine, nil, nil, false, flags, envPtr, dirPtr, &siEx.StartupInfo, &pi); err != nil {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, err
	}

	var jobH windows.Handle
	if j, jerr := windows.CreateJobObject(nil, nil); jerr == nil {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, serr := windows.SetInformationJobObject(j, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); serr == nil {
			if aerr := windows.AssignProcessToJobObject(j, pi.Process); aerr == nil {
				jobH = j
			} else {
				_ = windows.CloseHandle(j)
			}
		} else {
			_ = windows.CloseHandle(j)
		}
	}

	return &winConPTY{
		hpc:     hpc,
		inW:     os.NewFile(uintptr(inW), "conpty-in"),
		outR:    os.NewFile(uintptr(outR), "conpty-out"),
		procH:   pi.Process,
		threadH: pi.Thread,
		jobH:    jobH,
		pid:     int(pi.ProcessId),
	}, nil
}

func (w *winConPTY) Read(p []byte) (int, error)  { return w.outR.Read(p) }
func (w *winConPTY) Write(p []byte) (int, error) { return w.inW.Write(p) }
func (w *winConPTY) Pid() int                    { return w.pid }

func (w *winConPTY) Resize(cols, rows int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.hpc == 0 {
		return nil
	}
	cx, cy := clampWinPTYSize(cols, rows)
	coord := uintptr(uint16(cx)) | (uintptr(uint16(cy)) << 16)
	hr, _, _ := procResizePseudoConsole.Call(uintptr(w.hpc), coord)
	if hr != 0 {
		return fmt.Errorf("ResizePseudoConsole failed: 0x%x", hr)
	}
	return nil
}

func (w *winConPTY) Wait() (int, error) {
	_, err := windows.WaitForSingleObject(w.procH, windows.INFINITE)
	if err != nil {
		return 1, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(w.procH, &code); err != nil {
		return 1, err
	}
	return int(code), nil
}

func (w *winConPTY) Kill() {
	w.mu.Lock()
	job := w.jobH
	procH := w.procH
	w.mu.Unlock()
	if job != 0 {
		_ = windows.TerminateJobObject(job, 1)
	} else if procH != 0 {
		_ = windows.TerminateProcess(procH, 1)
	}
}

func (w *winConPTY) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	hpc, procH, threadH, jobH := w.hpc, w.procH, w.threadH, w.jobH
	w.hpc, w.procH, w.threadH, w.jobH = 0, 0, 0, 0
	inW, outR := w.inW, w.outR
	w.mu.Unlock()

	if hpc != 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
	}
	if inW != nil {
		_ = inW.Close()
	}
	if outR != nil {
		_ = outR.Close()
	}
	if jobH != 0 {
		_ = windows.CloseHandle(jobH)
	}
	if threadH != 0 {
		_ = windows.CloseHandle(threadH)
	}
	if procH != 0 {
		_ = windows.CloseHandle(procH)
	}
	return nil
}
