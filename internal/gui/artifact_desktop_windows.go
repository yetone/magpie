//go:build windows && !nogui

package gui

import (
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/gateway"
)

var (
	user32DesktopDLL = windows.NewLazySystemDLL("user32.dll")
	procGetCursorPos = user32DesktopDLL.NewProc("GetCursorPos")
)

type winPoint struct {
	X, Y int32
}

func setArtifactWindowAllWorkspaces(unsafe.Pointer, bool)                          {}
func setArtifactWindowTransparent(unsafe.Pointer, bool)                            {}
func setArtifactWindowOpacity(unsafe.Pointer, float64)                             {}
func setArtifactWindowDragRegions(unsafe.Pointer, []map[string]any)                {}
func clearArtifactWindowDragRegions(unsafe.Pointer)                                {}
func nativeSetDockBadge(string) error                                              { return nil }
func nativeSetDockIcon([]byte) error                                               { return nil }
func nativePopupMenu(string, []map[string]any, gateway.DesktopEventSink) error     { return nil }
func nativeRegisterShortcut(string, string, string, gateway.DesktopEventSink) bool { return false }
func nativeUnregisterShortcut(string, string)                                      {}
func nativeUnregisterAllShortcuts(string)                                          {}

func nativeCursorScreenPoint() (int, int, bool) {
	var pt winPoint
	r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, false
	}
	return int(pt.X), int(pt.Y), true
}
