// Package autostart opens magpie when the user logs in, in the tray with
// no window, so the gateway every agent is pointed at is there from the
// start. Whether it does is the system's own record — a launch agent on
// the Mac, a Run value on Windows, an autostart entry on Linux — not a
// setting of magpie's, so it can't say one thing while the system does
// another.
package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
)

// Arg is what magpie is started with at login: the tray, no window.
const Arg = "tray"

// State is whether magpie opens at login, as the system will act on it.
type State string

const (
	// Off: no record, so nothing opens magpie at login.
	Off State = "off"
	// On: the record is there, and nothing the system says holds it back.
	On State = "on"
	// NeedsAllowing: the record is there, but the user switched it off in
	// the system's own settings (on the Mac, System Settings › General ›
	// Login Items › Allow in the Background), so it opens nothing until
	// it is allowed there again; writing the record anew doesn't do that.
	NeedsAllowing State = "allow"
)

// LoginItemsURL opens System Settings' Login Items pane, where a record
// that NeedsAllowing is allowed again.
const LoginItemsURL = "x-apple.systempreferences:com.apple.LoginItems-Settings.extension"

// Enabled reports whether magpie opens at login. A system that can't be
// asked, or that answers something else, is not taken for a no: the
// record's own word stands (On).
func Enabled() State {
	if !enabled() {
		return Off
	}
	if heldBack() {
		return NeedsAllowing
	}
	return On
}

// Set has magpie open at login, or not, as this copy of it; on Linux,
// where a package's own autostart entry starts magpie, as that package's.
// A copy with no GUI (magpie-cli) names the app it goes with, since the
// record opens the tray, which it has none of; with no app to name, it
// says so and writes nothing.
func Set(on bool) error {
	if !on {
		return disable()
	}
	exe, err := atLogin()
	if err != nil {
		return err
	}
	return enable(exe)
}

// ErrNoApp: `magpie autostart on` from a copy with no GUI, with no magpie
// app found to open at login in its place.
var ErrNoApp = errors.New("this magpie has no GUI, so it can't open in the tray at login, and no magpie app was found to open instead: install the magpie app, then turn on Open at login in its Settings")

// atLogin is what opens at login: this program when it has a GUI. A build
// without one (magpie-cli, #5308) exits at once when started with Arg,
// so the record names the app it goes with (appFor), or none is written.
// Android's record starts `serve`, which needs no GUI.
func atLogin() (string, error) {
	exe, err := self()
	if err != nil || guiBuild || runtime.GOOS == "android" {
		return exe, err
	}
	if app := appFor(exe); app != "" {
		return app, nil
	}
	return "", ErrNoApp
}

// executable is this program's path; a var for the tests.
var executable = os.Executable

// Refresh brings the system's record up to date when magpie opens at
// login, for a record an older version wrote; it never turns it on.
func Refresh() error { return refresh() }

// self is the program to start: this one, where it will be at login.
func self() (string, error) {
	// an AppImage runs from a folder mounted anew each time; the file
	// itself is where it's kept
	if p := os.Getenv("APPIMAGE"); p != "" {
		return p, nil
	}
	// a Nix or Guix package: its wrapper, by the profile's link
	if p := appdir.Launcher(); p != "" {
		return p, nil
	}
	exe, err := executable()
	if err != nil {
		return "", err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	// a Mac app opened where it was downloaded runs from a copy the system
	// makes somewhere random, gone at the next login
	if strings.Contains(exe, "/AppTranslocation/") {
		return "", errors.New("move magpie to Applications first, then turn this on")
	}
	return exe, nil
}

// Repoint has the record that opens magpie at login open to instead, when
// it opens from: the Windows app installed itself from where it was
// downloaded (update.Settle). Nothing else in it changes, so a record the
// user switched off in Task Manager stays off, and none is made when there
// was none.
func Repoint(from, to string) error { return repoint(from, to) }

// repointed is the Windows Run value v opening to in place of from, with
// its arguments kept; ok is false when v doesn't open from.
func repointed(v, from, to string) (string, bool) {
	exe, rest := runExe(v)
	if exe == "" || !strings.EqualFold(filepath.Clean(exe), filepath.Clean(from)) {
		return "", false
	}
	return `"` + to + `"` + rest, true
}

// runExe splits a Windows Run value into the program it opens and the rest,
// which keeps its leading space; exe is "" when v names none.
func runExe(v string) (exe, rest string) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, `"`) {
		i := strings.Index(v[1:], `"`)
		if i < 0 {
			return "", ""
		}
		return v[1 : 1+i], v[2+i:]
	}
	exe, rest, _ = strings.Cut(v, " ")
	if rest != "" {
		rest = " " + rest
	}
	return exe, rest
}
