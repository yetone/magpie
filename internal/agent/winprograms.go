package agent

import (
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// winProgram is a program in Windows' list of installed programs: an
// entry under Software\Microsoft\Windows\CurrentVersion\Uninstall (or
// WOW6432Node's), in HKCU for a per-user install and HKLM for one for all
// users. An installer that lets the user pick a folder records it here,
// so this finds an app wherever it went.
type winProgram struct {
	Name, Version                 string
	Location, Icon, UninstallExec string
}

// dir is the folder the program is installed in: its InstallLocation
// (Tauri's NSIS installer writes it in quotes, its MSI with a trailing
// backslash), else the folder of the program its DisplayIcon or
// UninstallString names; "" when none says.
func (p winProgram) dir() string {
	at := strings.Trim(strings.TrimSpace(p.Location), `"`)
	for _, v := range []string{p.Icon, p.UninstallExec} {
		if at != "" {
			break
		}
		at = registeredExeDir(v)
	}
	if at = strings.TrimSpace(at); len(at) > 3 {
		at = strings.TrimRight(at, `\/`)
	}
	return at
}

// windowsPrograms is Windows' list of installed programs, read again
// after half a minute since agents are detected on every list; nil
// elsewhere and in a test binary testenv isolated. A var so tests never
// read the machine's own registry.
var windowsPrograms = func() []winProgram {
	if proc.Isolated() {
		return nil
	}
	winProgramsSeen.Lock()
	defer winProgramsSeen.Unlock()
	if winProgramsSeen.at.IsZero() || time.Since(winProgramsSeen.at) > 30*time.Second {
		winProgramsSeen.list, winProgramsSeen.at = readWindowsPrograms(), time.Now()
	}
	return winProgramsSeen.list
}

var winProgramsSeen struct {
	sync.Mutex
	list []winProgram
	at   time.Time
}

// windowsProgramDirs are the folders of the installed programs named
// name, as each records it.
func windowsProgramDirs(name string) []string {
	var dirs []string
	for _, p := range windowsPrograms() {
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			if d := p.dir(); d != "" {
				dirs = append(dirs, d)
			}
		}
	}
	return dirs
}
