//go:build !darwin && !nogui

package gui

import "github.com/wailsapp/wails/v3/pkg/application"

// mainAreas is the work areas of the screens there now, as openAt takes
// them.
func mainAreas(app *application.App) []area {
	return workAreas(app.Screen.GetAll())
}

// workAreas is the screens' work areas as openAt takes them.
func workAreas(screens []*application.Screen) []area {
	var out []area
	for _, sc := range screens {
		if sc != nil && sc.WorkArea.Width > 0 && sc.WorkArea.Height > 0 {
			out = append(out, area{sc.WorkArea.X, sc.WorkArea.Y, sc.WorkArea.Width, sc.WorkArea.Height})
		}
	}
	return out
}
