//go:build (!darwin || !cgo) && !windows && !linux && !nogui

package gui

import (
	"unsafe"

	"github.com/yetone/magpie/internal/gateway"
)

func setArtifactWindowAllWorkspaces(unsafe.Pointer, bool)                          {}
func setArtifactWindowTransparent(unsafe.Pointer, bool)                            {}
func setArtifactWindowOpacity(unsafe.Pointer, float64)                             {}
func setArtifactWindowDragRegions(unsafe.Pointer, []map[string]any)                {}
func clearArtifactWindowDragRegions(unsafe.Pointer)                                {}
func artifactWindowToBack(unsafe.Pointer)                                          {}
func nativeCursorScreenPoint() (int, int, bool)                                    { return 0, 0, false }
func nativeSetDockBadge(string) error                                              { return nil }
func nativeSetDockIcon([]byte) error                                               { return nil }
func nativePopupMenu(string, []map[string]any, gateway.DesktopEventSink) error     { return nil }
func nativeRegisterShortcut(string, string, string, gateway.DesktopEventSink) bool { return false }
func nativeUnregisterShortcut(string, string)                                      {}
func nativeUnregisterAllShortcuts(string)                                          {}
