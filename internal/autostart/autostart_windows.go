package autostart

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"github.com/yetone/magpie/internal/update"
)

const name = "magpie"

// Where the Run value and Task Manager's switch for it are kept, under
// HKCU. Vars so the tests keep to keys of their own.
var (
	runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	// where Task Manager's Startup apps keeps an entry switched off: an odd
	// first byte is off
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

// record is where the system keeps it, as a file: none, it's the registry's
func record() string { return "" }

// openRunKey is how the Run key is reached. A test hands back a key the user's
// ACL refuses, which no key this machine's own user has.
var openRunKey = registry.OpenKey

// openApprovedKey is how Task Manager's Startup apps marker is reached, for the
// same reason: read to answer switchedOff, opened for writing to clear it.
var openApprovedKey = registry.OpenKey

// readRunValue is how the magpie Run value is read off a key that opened. A
// test has no Run value to hand back, so it stands in for this too.
var readRunValue = func(k registry.Key) (string, error) {
	s, _, err := k.GetStringValue(name)
	return s, err
}

func enabled() bool {
	k, err := openRunKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		// No Run key at all is off. A Run key that can't be read is not a
		// no: Windows may still be starting magpie, and Set is what says so
		// when it can't reach the key to turn that off.
		return !errors.Is(err, registry.ErrNotExist)
	}
	defer k.Close()
	if _, err = readRunValue(k); err != nil {
		return !errors.Is(err, registry.ErrNotExist)
	}
	return !switchedOff()
}

// switchedOff: turned off in Task Manager, which leaves the Run value be. A
// marker that isn't there, or that can't be read, is not switched off: only a
// marker that says so is, since the Run value is what starts magpie.
func switchedOff() bool {
	k, err := openApprovedKey(registry.CURRENT_USER, approvedKey, registry.QUERY_VALUE)
	if err != nil {
		// No marker at all is not switched off, and neither is one that
		// can't be read: Windows writes this key the first time Startup
		// apps lists an entry, so a machine whose user has never opened it
		// has no key at all while every Run value it has is on. The Run
		// value is what starts magpie, so reporting switched off here
		// would hide a magpie that does start.
		return false
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue(name)
	return err == nil && len(b) > 0 && b[0]&1 == 1
}

// clearApprovedMarker takes Task Manager's Startup apps marker off the Run
// value, so Windows starts magpie again at sign-in. A marker that can't be
// reached or deleted leaves the Run value switched off, so saying nothing
// about it would let Set(true) report on while Windows starts nothing.
func clearApprovedMarker() error {
	a, err := openApprovedKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	if err != nil {
		if !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil // no marker is nothing to clear
	}
	defer a.Close()
	if err := a.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// the user's own Run value, which Windows starts at sign-in (and which
// Task Manager's Startup apps can switch off)
func enable(exe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue(name, `"`+exe+`" `+Arg); err != nil {
		return err
	}
	// switched on here after Task Manager switched it off: on again there
	return clearApprovedMarker()
}

func disable() error {
	k, err := openRunKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	if err != nil {
		return nil // no Run key is nothing to turn off
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// installedApp is the app update.Settle installed, "" when there is none;
// a var for the tests.
var installedApp = update.InstalledApp

// appFor is the app a copy with no GUI at exe names at login: magpie.exe
// beside it (the app's folder, where a magpie-cli.exe is usually put), else
// the copy the app installed (%LOCALAPPDATA%\Programs\magpie, or the folder
// the user chose). Only a program whose headers say it is the app counts,
// so a renamed magpie-cli.exe is never taken for it.
func appFor(exe string) string {
	for _, p := range []string{filepath.Join(filepath.Dir(exe), "magpie.exe"), installedApp()} {
		if p == "" || samePath(p, exe) {
			continue
		}
		if gui, _ := showsTray(p); gui {
			return p
		}
	}
	return ""
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// refresh: the app opening repairs a Run value that opens a magpie with no
// GUI. `magpie autostart on` run from magpie-cli.exe wrote that one before
// it named the app (#5308): it starts `magpie-cli.exe tray`, which exits at
// once, so magpie never opened at sign-in. It opens this app instead, with
// its arguments; the value's name stays, so Task Manager's switch for it
// does too, and none is written where there was none. A value opening
// anything else (this app, another copy of the app, a program that isn't
// there or can't be read) is the user's choice and is left.
func refresh() error {
	if !guiBuild {
		return nil
	}
	k, err := openRunKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	v, err := readRunValue(k)
	k.Close()
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	from, _ := runExe(v)
	if from == "" || !filepath.IsAbs(from) {
		return nil
	}
	if gui, known := showsTray(from); gui || !known {
		return nil
	}
	exe, err := self()
	if err != nil || samePath(exe, from) {
		return err
	}
	return repoint(from, exe)
}

// heldBack: nothing here is switched off apart from the record itself
func heldBack() bool { return false }
