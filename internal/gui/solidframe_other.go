//go:build !darwin && !nogui

package gui

import "github.com/wailsapp/wails/v3/pkg/application"

// solidFrame: only the Mac makes a titled window see-through (Wails'
// setOpaque:NO), which its window server then frames as a rectangle.
func solidFrame(*application.WebviewWindow) {}
