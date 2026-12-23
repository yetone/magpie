//go:build darwin && cgo && !nogui

package gui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// A page's popup menu keeps the app's main thread for as long as it is open.
// Its context's end closes it: a question of the shell's needs that thread to
// make the page's windows plain.
func TestDesktopPopupMenuCloses(t *testing.T) {
	out, err := runAppKit(t, 60*time.Second, []string{"MAGPIE_TEST_POPUP_MENU=1"})
	if strings.Contains(string(out), "popup menu: skip") {
		t.Skipf("this session can't open a menu:\n%s", out)
	}
	if err != nil || !strings.Contains(string(out), "popup menu: ok") {
		t.Fatalf("popup menu: %v\n%s", err, out)
	}
}

func init() {
	if os.Getenv("MAGPIE_TEST_POPUP_MENU") != "1" {
		return
	}
	app := application.New(application.Options{
		Name: "magpie popup menu regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyAccessory},
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			const open = 1500 * time.Millisecond
			ctx, cancel := context.WithTimeout(context.Background(), open)
			defer cancel()
			start := time.Now()
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				_ = nativePopupMenu(ctx, "m", []map[string]any{{"label": "Copy", "click": "c1"}}, nil)
			}()
			select {
			case <-ended:
				if took := time.Since(start); took < open {
					fmt.Printf("popup menu: skip, closed by itself after %s\n", took)
				} else {
					fmt.Println("popup menu: ok")
				}
			case <-time.After(20 * time.Second):
				fmt.Println("popup menu: still open 20s on")
			}
			os.Exit(0)
		}()
	})
	if err := app.Run(); err != nil {
		fmt.Println("popup menu:", err)
	}
	os.Exit(1)
}
