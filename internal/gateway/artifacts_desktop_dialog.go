package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/atotto/clipboard"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/uncpath"
)

const (
	desktopClipboardMaxBytes = 4 << 20
	desktopDialogTimeout     = 5 * time.Minute
	dialogTitleEnv           = "MAGPIE_DLG_TITLE"
	dialogDefaultEnv         = "MAGPIE_DLG_DEFAULT"
)

// Test hooks for native dialog and clipboard operations.
var (
	desktopDialogOS     = runtime.GOOS
	runDesktopDialogCmd = func(cmd *exec.Cmd) ([]byte, error) { return cmd.Output() }
	clipboardReadFn     = clipboard.ReadAll
	clipboardWriteFn    = clipboard.WriteAll
)

func cleanDialogArg(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))
	if len(s) > max {
		s = s[:max]
	}
	return strings.ToValidUTF8(s, "")
}

// linuxDialogPath is defPath as zenity and kdialog take it. Anything but a
// path from the root is an address to them, which they go to as they open
// (smb://host/share; to kdialog host/x too, over http), and kdialog, which
// takes it by its place, reads one with a dash as an option. So a relative one
// is in the user's home folder.
func linuxDialogPath(defPath string) string {
	if defPath == "" || strings.HasPrefix(defPath, "/") {
		return defPath
	}
	home, err := os.UserHomeDir()
	if home = filepath.ToSlash(home); err != nil || !strings.HasPrefix(home, "/") {
		home = "/"
	}
	return path.Join(home, strings.TrimPrefix(defPath, "~/"))
}

// winDialogPath is where a dialog of Windows' starts for a page that asked
// for defPath: "", its own choice, for a path on a stranger's computer, which
// Windows would send the user's sign-in as the dialog opens, and for what
// only the shell reads as a place (file://host/share, search-ms:…).
func winDialogPath(defPath string) string {
	rest := defPath
	if len(rest) > 1 && rest[1] == ':' && (rest[0]|0x20 >= 'a' && rest[0]|0x20 <= 'z') {
		rest = rest[2:]
	}
	if strings.ContainsAny(rest, `:"<>|?*`) || uncpath.OnWindows(defPath) != "" {
		return ""
	}
	return defPath
}

// desktopDialogs is the one dialog or popup menu that is open, any page's: a page can't
// cover the screen with them, and none lies over a question of the shell's.
var desktopDialogs struct {
	mu    sync.Mutex
	close context.CancelFunc // nil when none is open
	gone  chan struct{}
}

// openDesktopDialog takes the one dialog's place; done gives it back.
func openDesktopDialog(ctx context.Context) (dctx context.Context, done func(), busy string) {
	d := &desktopDialogs
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.close != nil {
		return nil, nil, "a dialog or a menu is open already"
	}
	// under the lock closeDesktopDialog takes after a question is up: this
	// one sees the question, or that one sees the dialog
	if desktopAsked() {
		return nil, nil, desktopAsking
	}
	dctx, cancel := context.WithTimeout(ctx, desktopDialogTimeout)
	gone := make(chan struct{})
	d.close, d.gone = cancel, gone
	return dctx, func() {
		cancel()
		d.mu.Lock()
		d.close, d.gone = nil, nil
		d.mu.Unlock()
		close(gone)
	}, ""
}

// closeDesktopDialog has the open dialog be canceled, and waits for it to
// leave the screen: the second click of a double click on it would land on
// the question under it.
func closeDesktopDialog() {
	desktopDialogs.mu.Lock()
	stop, gone := desktopDialogs.close, desktopDialogs.gone
	desktopDialogs.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
	}
}

// desktopOpenDialogCommand constructs an argv-only / env-only command that
// opens the native OS file or directory picker with zero shell interpolation.
func desktopOpenDialogCommand(ctx context.Context, goos, title, defPath string, multiple, directory bool) (*exec.Cmd, error) {
	title = cleanDialogArg(title, 200)
	defPath = cleanDialogArg(defPath, 1024)
	switch goos {
	case "darwin":
		var script string
		if directory {
			script = `on run argv
set p to item 1 of argv
if p is not "" then
  set picked to choose folder with prompt p
else
  set picked to choose folder
end if
return POSIX path of picked
end run`
		} else if multiple {
			script = `on run argv
set p to item 1 of argv
if p is not "" then
  set picked to choose file with prompt p with multiple selections allowed
else
  set picked to choose file with multiple selections allowed
end if
set out to ""
repeat with f in picked
  set out to out & (POSIX path of f) & linefeed
end repeat
return out
end run`
		} else {
			script = `on run argv
set p to item 1 of argv
if p is not "" then
  set picked to choose file with prompt p
else
  set picked to choose file
end if
return POSIX path of picked
end run`
		}
		return proc.CommandContext(ctx, "/usr/bin/osascript", "-e", script, "--", title), nil
	case "linux":
		defPath = linuxDialogPath(defPath)
		if bin, err := proc.LookPath("zenity"); err == nil {
			args := []string{"--file-selection", "--separator=\n"}
			if title != "" {
				args = append(args, "--title="+title)
			}
			if directory {
				args = append(args, "--directory")
			}
			if multiple && !directory {
				args = append(args, "--multiple")
			}
			if defPath != "" {
				args = append(args, "--filename="+defPath)
			}
			return proc.CommandContext(ctx, bin, args...), nil
		}
		if bin, err := proc.LookPath("kdialog"); err == nil {
			mode := "--getopenfilename"
			if directory {
				mode = "--getexistingdirectory"
			}
			args := []string{mode}
			if multiple && !directory {
				args = append(args, "--multiple", "--separate-output")
			}
			args = append(args, cmp.Or(defPath, linuxDialogPath(".")))
			if title != "" {
				args = append(args, "--title", title)
			}
			return proc.CommandContext(ctx, bin, args...), nil
		}
		return nil, errors.New("neither zenity nor kdialog is installed")
	case "windows":
		var ps string
		if directory {
			ps = `Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.FolderBrowserDialog; if ($env:` + dialogTitleEnv + `) { $d.Description = $env:` + dialogTitleEnv + ` }; if ($env:` + dialogDefaultEnv + `) { $d.SelectedPath = $env:` + dialogDefaultEnv + ` }; if ($d.ShowDialog() -eq 'OK') { [Console]::Out.Write($d.SelectedPath) } else { exit 1 }`
		} else {
			multiFlag := "$false"
			if multiple {
				multiFlag = "$true"
			}
			ps = `Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.OpenFileDialog; $d.Multiselect = ` + multiFlag + `; if ($env:` + dialogTitleEnv + `) { $d.Title = $env:` + dialogTitleEnv + ` }; if ($env:` + dialogDefaultEnv + `) { $d.InitialDirectory = $env:` + dialogDefaultEnv + ` }; if ($d.ShowDialog() -eq 'OK') { [Console]::Out.Write(($d.FileNames -join [Environment]::NewLine)) } else { exit 1 }`
		}
		cmd := proc.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-WindowStyle", "Hidden", "-Command", ps)
		cmd.Env = append(os.Environ(), dialogTitleEnv+"="+title, dialogDefaultEnv+"="+winDialogPath(defPath))
		return cmd, nil
	default:
		return nil, errors.New("native dialogs unavailable on " + goos)
	}
}

// desktopSaveDialogCommand constructs an argv-only / env-only command that
// opens the native OS save file picker with zero shell interpolation.
func desktopSaveDialogCommand(ctx context.Context, goos, title, defPath string) (*exec.Cmd, error) {
	title = cleanDialogArg(title, 200)
	defPath = cleanDialogArg(defPath, 1024)
	switch goos {
	case "darwin":
		script := `on run argv
set p to item 1 of argv
set n to item 2 of argv
if p is not "" and n is not "" then
  set picked to choose file name with prompt p default name n
else if p is not "" then
  set picked to choose file name with prompt p
else if n is not "" then
  set picked to choose file name default name n
else
  set picked to choose file name
end if
return POSIX path of picked
end run`
		return proc.CommandContext(ctx, "/usr/bin/osascript", "-e", script, "--", title, defPath), nil
	case "linux":
		defPath = linuxDialogPath(defPath)
		if bin, err := proc.LookPath("zenity"); err == nil {
			args := []string{"--file-selection", "--save", "--confirm-overwrite"}
			if title != "" {
				args = append(args, "--title="+title)
			}
			if defPath != "" {
				args = append(args, "--filename="+defPath)
			}
			return proc.CommandContext(ctx, bin, args...), nil
		}
		if bin, err := proc.LookPath("kdialog"); err == nil {
			args := []string{"--getsavefilename"}
			args = append(args, cmp.Or(defPath, linuxDialogPath(".")))
			if title != "" {
				args = append(args, "--title", title)
			}
			return proc.CommandContext(ctx, bin, args...), nil
		}
		return nil, errors.New("neither zenity nor kdialog is installed")
	case "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.SaveFileDialog; if ($env:` + dialogTitleEnv + `) { $d.Title = $env:` + dialogTitleEnv + ` }; if ($env:` + dialogDefaultEnv + `) { $d.FileName = $env:` + dialogDefaultEnv + ` }; if ($d.ShowDialog() -eq 'OK') { [Console]::Out.Write($d.FileName) } else { exit 1 }`
		cmd := proc.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-WindowStyle", "Hidden", "-Command", ps)
		cmd.Env = append(os.Environ(), dialogTitleEnv+"="+title, dialogDefaultEnv+"="+winDialogPath(defPath))
		return cmd, nil
	default:
		return nil, errors.New("native dialogs unavailable on " + goos)
	}
}

func handleDesktopDialog(ctx context.Context, method string, args []any) map[string]any {
	opts := argMap(args, 0)
	title, _ := opts["title"].(string)
	defPath, _ := opts["defaultPath"].(string)
	switch method {
	case "showOpenDialog", "showSaveDialog":
	default:
		return desktopErr("EINVAL", "unknown dialog method "+method)
	}
	dctx, done, busy := openDesktopDialog(ctx)
	if busy != "" {
		return desktopErr("EBUSY", busy)
	}
	defer done()

	switch method {
	case "showOpenDialog":
		multiple, _ := opts["multiple"].(bool)
		directory, _ := opts["directory"].(bool)
		if props, ok := opts["properties"].([]any); ok {
			for _, p := range props {
				switch s, _ := p.(string); s {
				case "multiSelections":
					multiple = true
				case "openDirectory":
					directory = true
				}
			}
		}
		cmd, err := desktopOpenDialogCommand(dctx, desktopDialogOS, title, defPath, multiple, directory)
		if err != nil {
			return desktopErr("ENOSYS", err.Error())
		}
		raw, err := runDesktopDialogCmd(cmd)
		if err != nil {
			// User cancellation exits non-zero in osascript/zenity/kdialog/PowerShell.
			return desktopOK(map[string]any{"canceled": true, "filePaths": []string{}})
		}
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		var paths []string
		for _, ln := range lines {
			if ln = strings.TrimSpace(ln); ln != "" {
				paths = append(paths, ln)
			}
		}
		if len(paths) == 0 {
			return desktopOK(map[string]any{"canceled": true, "filePaths": []string{}})
		}
		return desktopOK(map[string]any{"canceled": false, "filePaths": paths})

	default: // showSaveDialog
		cmd, err := desktopSaveDialogCommand(dctx, desktopDialogOS, title, defPath)
		if err != nil {
			return desktopErr("ENOSYS", err.Error())
		}
		raw, err := runDesktopDialogCmd(cmd)
		if err != nil {
			return desktopOK(map[string]any{"canceled": true, "filePath": ""})
		}
		out := strings.TrimSpace(string(raw))
		if out == "" {
			return desktopOK(map[string]any{"canceled": true, "filePath": ""})
		}
		return desktopOK(map[string]any{"canceled": false, "filePath": out})
	}
}

func readClipboardImageDataURL(ctx context.Context) string {
	ictx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		script := `try
set pngData to the clipboard as «class PNGf»
set tmp to (POSIX path of (path to temporary items)) & "magpie-cb-" & (random number from 100000 to 999999) & ".png"
set f to open for access POSIX file tmp with write permission
write pngData to f
close access f
return tmp
on error
return ""
end try`
		cmd = proc.CommandContext(ictx, "/usr/bin/osascript", "-e", script)
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		p := strings.TrimSpace(string(out))
		if p == "" {
			return ""
		}
		defer os.Remove(p)
		b, rerr := os.ReadFile(p)
		if rerr != nil || len(b) == 0 || len(b) > desktopClipboardMaxBytes {
			return ""
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
	case "linux":
		if bin, err := proc.LookPath("wl-paste"); err == nil {
			cmd = proc.CommandContext(ictx, bin, "--type", "image/png")
		} else if bin, err := proc.LookPath("xclip"); err == nil {
			cmd = proc.CommandContext(ictx, bin, "-selection", "clipboard", "-t", "image/png", "-o")
		} else {
			return ""
		}
		var buf bytes.Buffer
		cmd.Stdout = &cappedOutput{most: desktopClipboardMaxBytes}
		if err := cmd.Run(); err != nil {
			return ""
		}
		out := cmd.Stdout.(*cappedOutput).Bytes()
		if len(out) == 0 {
			_ = buf
			return ""
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out)
	case "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms; $img = [System.Windows.Forms.Clipboard]::GetImage(); if ($img -ne $null) { $ms = New-Object System.IO.MemoryStream; $img.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png); [Convert]::ToBase64String($ms.ToArray()) }`
		cmd = proc.CommandContext(ictx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-WindowStyle", "Hidden", "-Command", ps)
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		b64 := strings.TrimSpace(string(out))
		if b64 == "" || len(b64) > desktopClipboardMaxBytes*2 {
			return ""
		}
		return "data:image/png;base64," + b64
	default:
		return ""
	}
}

func handleDesktopClipboard(ctx context.Context, method string, args []any) map[string]any {
	switch method {
	case "readText":
		s, err := clipboardReadFn()
		if err != nil {
			return desktopErr("EIO", err.Error())
		}
		if len(s) > desktopClipboardMaxBytes {
			s = s[:desktopClipboardMaxBytes]
		}
		return desktopOK(s)
	case "writeText":
		s := argStr(args, 0)
		if len(s) > desktopClipboardMaxBytes {
			return desktopErr("EINVAL", "clipboard text exceeds 4 MiB limit")
		}
		if err := clipboardWriteFn(s); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)
	case "clear":
		if err := clipboardWriteFn(""); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)
	case "readImage":
		return desktopOK(readClipboardImageDataURL(ctx))
	default:
		return desktopErr("EINVAL", "unknown clipboard method "+method)
	}
}
