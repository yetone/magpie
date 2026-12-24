package proc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// openPath asks the shell itself, so no command line has the path in it.
func openPath(path string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

// revealPath selects path in Explorer, which reads its own command line:
// the path quoted, not escaped as Go would. A Windows name has no quote.
func revealPath(path string) error {
	if strings.ContainsRune(path, '"') {
		return fmt.Errorf("%q isn't a path", path)
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	cmd := Command(filepath.Join(root, "explorer.exe"))
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = fmt.Sprintf(`explorer.exe /select,"%s"`, path)
	if err := cmd.Start(); err != nil {
		return err
	}
	ClearProcessEfficiencyMode(cmd.Process.Pid)
	go cmd.Wait() //nolint:errcheck // it exits 1 when it did open the folder
	return nil
}

func hasTrash() bool { return true }

// trashPath sends path to the Recycle Bin, the path in a variable rather
// than in the script. Only a disk of this computer's own has one: from
// anywhere else Windows would delete it for good.
func trashPath(path string) error {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return err
	}
	if windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return ErrNoTrash
	}
	cmd := Command(powerShellExe(), "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName Microsoft.VisualBasic
$p = $env:MAGPIE_TRASH_PATH
if (Test-Path -LiteralPath $p -PathType Container) {
  [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteDirectory($p, 'OnlyErrorDialogs', 'SendToRecycleBin')
} else {
  [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile($p, 'OnlyErrorDialogs', 'SendToRecycleBin')
}`)
	cmd.Env = append(os.Environ(), "MAGPIE_TRASH_PATH="+path)
	return ran(cmd)
}
