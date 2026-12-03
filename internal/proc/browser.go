package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// OpenBrowser opens url in the user's default browser. The error is the
// launcher's failing to start, for the caller to show with the link to open
// by hand: a sign-in that waits on a page that never opened only times out
// (#2043).
//
// BROWSER, when it names a browser found here, is the one: a sign-in's
// page opens where the user said, not in the default browser signed in
// to another account (#8763). BROWSER=none opens nothing.
func OpenBrowser(url string) error {
	name, args, ok := userBrowser(os.Getenv("BROWSER"), url, exec.LookPath)
	if ok && name == "" {
		return nil
	}
	if !ok {
		name, args = browserCommand(runtime.GOOS, os.Getenv("SystemRoot"), url)
	}
	return startBrowser(Command(name, args...))
}

// userBrowser is the program and arguments that open url in the browser
// BROWSER names, read as xdg-open and Python's webbrowser read it: a list
// split as PATH is, each a command whose %s is the url (else the url goes
// last), the first one found tried. "none" is no browser, an empty name.
// False when BROWSER is unset or names nothing found here.
func userBrowser(env, url string, look func(string) (string, error)) (string, []string, bool) {
	for _, c := range filepath.SplitList(env) {
		c = strings.TrimSpace(c)
		if strings.EqualFold(c, "none") {
			return "", nil, true
		}
		if c == "" {
			continue
		}
		// a program's path with spaces in it, as Windows' are
		if p := strings.Trim(c, `"`); !strings.Contains(p, "%s") {
			if _, err := look(p); err == nil {
				return p, []string{url}, true
			}
		}
		f := strings.Fields(c)
		if _, err := look(strings.Trim(f[0], `"`)); err != nil {
			continue
		}
		args, put := []string{}, false
		for _, a := range f[1:] {
			if strings.Contains(a, "%s") {
				a, put = strings.ReplaceAll(a, "%s", url), true
			}
			args = append(args, a)
		}
		if !put {
			args = append(args, url)
		}
		return strings.Trim(f[0], `"`), args, true
	}
	return "", nil, false
}

// startBrowser starts cmd and reaps it once it ends; tests stand in for it.
var startBrowser = func(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	ClearProcessEfficiencyMode(cmd.Process.Pid)
	go cmd.Wait() //nolint:errcheck
	return nil
}

// browserCommand is the program and arguments that open url on goos. On
// Windows rundll32 is named by its path in the system folder: by its bare
// name Go looks it up with PATHEXT's extensions, and a PATHEXT without
// .EXE (one WSL passed on as ".CPL", #2043) finds none, though it is there.
func browserCommand(goos, systemRoot, url string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{url}
	case "windows":
		exe := "rundll32"
		if systemRoot != "" {
			exe = filepath.Join(systemRoot, "System32", "rundll32.exe")
		}
		return exe, []string{"url.dll,FileProtocolHandler", url}
	case "android":
		return "termux-open-url", []string{url}
	default:
		return "xdg-open", []string{url}
	}
}
