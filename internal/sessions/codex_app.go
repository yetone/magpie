package sessions

import (
	"runtime"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// CodexApp, when set (package agent sets it), is the codex the Codex desktop
// app carries for itself, "" when the app isn't here.
var CodexApp func() string

// codexAppKept holds CodexApp's answer for codexAppFor: a listing asks it
// once for every Codex session.
var codexAppKept struct {
	sync.Mutex
	bin string
	at  time.Time
}

const codexAppFor = 10 * time.Second

// codexApp is the desktop app's codex when it is the only one: "" with a
// codex command on this computer. The app puts its own nowhere a terminal
// looks (Windows: %LOCALAPPDATA%\OpenAI\Codex\bin\<hash>), so with the app
// alone a converted session's `codex resume` failed as an unknown command
// and a Codex session had no Resume at all (zhuabaobao123, #11950).
func codexApp() string {
	if CodexApp == nil || lookOK("codex") {
		return ""
	}
	k := &codexAppKept
	k.Lock()
	bin, fresh := k.bin, !k.at.IsZero() && time.Since(k.at) < codexAppFor
	k.Unlock()
	if fresh {
		return bin
	}
	// asked outside the lock: it reads the disk
	bin = CodexApp()
	k.Lock()
	k.bin, k.at = bin, time.Now()
	k.Unlock()
	return bin
}

// codexResumeLine is the line that resumes the Codex session id, home the
// CODEX_HOME it has to be started with ("" when Codex finds it by itself)
// and app the desktop app's codex when there is no codex command (codexApp).
// That one runs with --no-daemon: it is no installed package, and asked to
// share Codex's background server it stops at "no complete local package".
func codexResumeLine(id, home, app, userHome, goos string) string {
	bin, resume := "codex", " resume "
	if app != "" {
		bin, resume = app, " resume --no-daemon "
	}
	if home != "" {
		return folderLine("CODEX_HOME", home, bin, userHome, goos) + resume + id
	}
	if app == "" {
		return bin + resume + id
	}
	if goos == "windows" {
		return "& " + proc.PowerShellQuote(bin) + resume + id
	}
	return proc.ShellQuote(bin) + resume + id
}

// codexHere is codexResumeLine for a session on this computer, whose file is
// path.
func codexHere(id, path, userHome string) string {
	return codexResumeLine(id, codexResumeFolder(path), codexApp(), userHome, runtime.GOOS)
}
