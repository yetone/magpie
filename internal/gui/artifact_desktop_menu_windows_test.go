//go:build windows && !nogui

package gui

import (
	"context"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// menusOpen are the menus this process has on the screen.
func menusOpen() (open []w32.HWND) {
	w32.EnumWindows(windows.NewCallback(func(hwnd w32.HWND, _ uintptr) uintptr {
		_, pid := w32.GetWindowThreadProcessId(hwnd)
		if pid == int(windows.GetCurrentProcessId()) && w32.GetClassName(hwnd) == "#32768" && w32.IsWindowVisible(hwnd) {
			open = append(open, hwnd)
		}
		return 1
	}), 0)
	return open
}

// A page's popup menu opens, says what was picked, and closes when its context
// ends: a question of the shell's isn't asked under a page's menu.
func TestDesktopPopupMenuWindows(t *testing.T) {
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil || session == 0 {
		t.Skipf("no screen to open a menu on (session %d, %v)", session, err)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for by := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(by) {
				t.Fatalf("the menu %s", what)
			}
		}
	}
	items := []map[string]any{{"label": "Copy", "click": "c1"}, {"label": "Paste", "click": "c2"}}
	show := func(ctx context.Context) (picked chan string, ended chan struct{}) {
		picked, ended = make(chan string, 1), make(chan struct{})
		go func() {
			defer close(ended)
			_ = nativePopupMenu(ctx, "m", items, func(_, _ string, data any) {
				picked <- data.(map[string]any)["item"].(string)
			})
		}()
		until("never opened", func() bool { return len(menusOpen()) > 0 })
		return picked, ended
	}

	picked, ended := show(t.Context())
	for _, key := range []uintptr{w32.VK_DOWN, w32.VK_DOWN, w32.VK_RETURN} {
		w32.PostMessage(menusOpen()[0], w32.WM_KEYDOWN, key, 0)
	}
	select {
	case got := <-picked:
		if got != "c2" {
			t.Errorf("%s was picked, not c2", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was picked")
	}
	<-ended

	ctx, cancel := context.WithCancel(t.Context())
	picked, ended = show(ctx)
	cancel()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("it didn't end with its context")
	}
	if n := len(menusOpen()); n != 0 {
		t.Errorf("%d menus are still open", n)
	}
	if len(picked) != 0 {
		t.Errorf("%s was picked", <-picked)
	}

	// one that ends as it opens leaves none either
	for range 20 {
		ctx, cancel := context.WithCancel(t.Context())
		go cancel()
		_ = nativePopupMenu(ctx, "m", items, nil)
		if n := len(menusOpen()); n != 0 {
			t.Fatalf("%d menus are still open", n)
		}
	}
}
