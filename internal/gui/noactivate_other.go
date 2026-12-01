//go:build !windows && !darwin && !nogui

package gui

import "github.com/wailsapp/wails/v3/pkg/application"

// showQuietly shows w without taking focus from the app the user is in;
// on the main thread. On Linux gtk_window_present still asks for focus
// (#6634), so a restart by itself brings no window back there
// (bySelfWindow).
func showQuietly(w *application.WebviewWindow) { showWebview(w) }

func unhookNoActivate() {}
