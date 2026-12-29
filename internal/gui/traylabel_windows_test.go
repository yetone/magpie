//go:build windows && !nogui

package gui

import (
	"errors"
	"reflect"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

// The popup is made whether or not the shell takes the icon, so the test
// runs over ssh (session 0) too.
func trayLinesSkip() string { return "" }

var (
	procGetMenuStringW   = windows.NewLazySystemDLL("user32.dll").NewProc("GetMenuStringW")
	procGetMenuItemCount = windows.NewLazySystemDLL("user32.dll").NewProc("GetMenuItemCount")
	procGetMenuState     = windows.NewLazySystemDLL("user32.dll").NewProc("GetMenuState")
)

// trayLines are the lines of the popup Wails' Windows tray shows on a
// right click (windowsSystemTray.menu, a *Win32Menu, and its HMENU),
// separators left out, read on the main thread; nil until the tray has
// built it. A Wails that keeps it elsewhere fails the test, not skips it.
func trayLines(tray *application.SystemTray) (lines []string, err error) {
	application.InvokeSync(func() {
		var hm uintptr
		if hm, err = trayPopup(tray); err != nil || hm == 0 {
			return
		}
		n, _, _ := procGetMenuItemCount.Call(hm)
		for i := 0; i < int(int32(n)); i++ {
			buf := make([]uint16, 256)
			c, _, _ := procGetMenuStringW.Call(hm, uintptr(i), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0x400 /* MF_BYPOSITION */)
			if c > 0 { // a separator has no text
				line := windows.UTF16ToString(buf[:c])
				if st, _, _ := procGetMenuState.Call(hm, uintptr(i), 0x400); st&0x8 /* MF_CHECKED */ != 0 {
					line = trayTicked + line
				}
				lines = append(lines, line)
			}
		}
	})
	return lines, err
}

func trayPopup(tray *application.SystemTray) (uintptr, error) {
	impl := reflect.ValueOf(tray).Elem().FieldByName("impl")
	if !impl.IsValid() {
		return 0, errors.New("Wails' SystemTray has no impl")
	}
	if impl.IsNil() {
		return 0, nil
	}
	m := impl.Elem().Elem().FieldByName("menu")
	if !m.IsValid() || m.Kind() != reflect.Pointer {
		return 0, errors.New("Wails' Windows tray has no menu *Win32Menu")
	}
	if m.IsNil() {
		return 0, nil
	}
	hm := m.Elem().FieldByName("menu")
	if !hm.IsValid() || hm.Kind() != reflect.Uintptr {
		return 0, errors.New("Wails' Win32Menu has no menu HMENU")
	}
	return uintptr(hm.Uint()), nil
}
