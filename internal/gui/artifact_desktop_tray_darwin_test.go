//go:build darwin && cgo && !nogui

package gui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// A page's menu bar icon is one item, and goes when the page takes it away.
// Wails runs an item made while the app runs, and magpie ran it once more:
// the first, with the title and the menu, stayed until magpie quit, beside
// an empty one that took its clicks.
func TestPageTrayIsOneMenuBarItem(t *testing.T) {
	out, err := runAppKit(t, 30*time.Second, []string{"MAGPIE_TEST_PAGE_TRAY=1"})
	if err != nil || !strings.Contains(string(out), "page tray: ok") {
		t.Fatalf("page tray: %v\n%s", err, out)
	}
}

func init() {
	if os.Getenv("MAGPIE_TEST_PAGE_TRAY") != "1" {
		return
	}
	app := application.New(application.Options{
		Name: "magpie page tray regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyAccessory},
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			ok := true
			items := func(when string, want int) {
				mainSettled()
				mainSettled() // what those asked the main thread for in turn
				if n := trayItems(); n != want {
					ok = false
					fmt.Printf("page tray: %d items %s, want %d\n", n, when, want)
				}
			}
			opts := map[string]any{"title": "Probe", "menu": []any{map[string]any{"label": "Go", "click": "c1"}}}
			emit := func(string, string, any) {}
			d := &wailsDesktopHost{app: app, trays: map[string]*application.SystemTray{}}
			items("before a page asks", 0)
			_ = d.SetTray("a", "t1", opts, emit)
			items("for a page's icon", 1)
			_ = d.SetTray("a", "t2", opts, emit)
			items("for the icon it was changed to", 1)
			_ = d.SetTray("b", "t1", opts, emit)
			items("for two pages' icons", 2)
			d.RemoveTray("a")
			items("with the first page's taken away", 1)
			d.RemoveTray("b")
			items("with both taken away", 0)
			// asked for as its window closes
			(&wailsArtifactWindow{app: app}).SetTray(opts)
			items("for a page whose window is closed", 0)
			if ok {
				fmt.Println("page tray: ok")
			}
			os.Exit(0)
		}()
	})
	if err := app.Run(); err != nil {
		fmt.Println("page tray:", err)
	}
	os.Exit(1)
}
