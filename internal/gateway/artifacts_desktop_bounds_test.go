package gateway

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/artifact"
)

// hugeMenu is a menu of n items with one of its own under its first, deep
// times over.
func hugeMenu(n, deep int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = map[string]any{"label": "one\nline", "click": "c1", "x": "x"}
	}
	out[1].(map[string]any)["label"] = strings.Repeat("標", 5000)
	if deep > 1 {
		out[0].(map[string]any)["submenu"] = hugeMenu(3, deep-1)
	}
	return out
}

// checkMenu says what of a menu the system is given is past its bounds.
func checkMenu(t *testing.T, what string, items []map[string]any) {
	t.Helper()
	n, deepest := 0, 0
	var walk func(items []map[string]any, deep int)
	walk = func(items []map[string]any, deep int) {
		deepest = max(deepest, deep)
		for _, it := range items {
			n++
			if l, _ := it["label"].(string); utf8.RuneCountInString(l) > 200 || strings.Contains(l, "\n") {
				t.Fatalf("%s: a label of %d characters", what, utf8.RuneCountInString(l))
			}
			if it["x"] != nil {
				t.Fatalf("%s: an item with what no menu's has", what)
			}
			var sub []map[string]any
			arr, _ := it["submenu"].([]any)
			for _, s := range arr {
				sub = append(sub, s.(map[string]any))
			}
			if len(sub) > 0 {
				walk(sub, deep+1)
			}
		}
	}
	walk(items, 1)
	if n == 0 || n > 256 || deepest > 5 {
		t.Errorf("%s: %d items, %d deep", what, n, deepest)
	}
}

// A page needs no approval to have the system build a menu, on the app's main
// thread: what it is given has a size.
func TestDesktopMenusAreBounded(t *testing.T) {
	id, _, call := deskPage(t)
	bridge := &fakeDesktopBridge{}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })
	win := &fakeExtrasWindow{}
	SetDesktopWindowOpener(func(string, string, string, int, int) (DesktopWindowController, error) { return win, nil })
	t.Cleanup(func() { SetDesktopWindowOpener(nil) })
	setTier(t, id, artifact.DesktopTierApp)
	if code, _ := call("install", "request"); code != "" {
		t.Fatal(code)
	}
	for _, huge := range [][]any{hugeMenu(3000, 2), hugeMenu(2, 40)} {
		if code, _ := call("Menu", "popup", "m", huge); code != "" {
			t.Fatal(code)
		}
		checkMenu(t, "a popup menu", bridge.popupItems)
		if code, _ := call("Menu", "setApplicationMenu", "m", huge); code != "" {
			t.Fatal(code)
		}
		checkMenu(t, "the application menu", win.menuItems)
		if code, _ := call("tray", "set", "t", map[string]any{"title": strings.Repeat("t", 9000), "tooltip": strings.Repeat("t", 9000), "menu": huge}); code != "" {
			t.Fatal(code)
		}
		bridge.mu.Lock()
		opts := bridge.trayOpts
		bridge.mu.Unlock()
		var items []map[string]any
		for _, x := range opts["menu"].([]any) {
			items = append(items, x.(map[string]any))
		}
		checkMenu(t, "the tray icon's menu", items)
		if a, b := len(opts["title"].(string)), len(opts["tooltip"].(string)); a > 48 || b > 300 {
			t.Errorf("a tray icon's title of %d and tooltip of %d", a, b)
		}
	}
	if code, _ := call("app", "setDockBadge", strings.Repeat("9", 9000)); code != "" {
		t.Fatal(code)
	}
	bridge.mu.Lock()
	defer bridge.mu.Unlock()
	if n := len(bridge.dockBadge); n == 0 || n > 16 {
		t.Errorf("a Dock badge of %d", n)
	}
}

// Menus one after another would keep the user in them, and notifications one
// after another cover the screen's corner.
func TestDesktopMenusAndNotificationsArePaced(t *testing.T) {
	_, _, call := deskPage(t)
	bridge := &fakeDesktopBridge{}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })
	for _, c := range []struct {
		module, method string
		most           int
		args           []any
	}{
		{"Menu", "popup", 20, []any{"m", []any{map[string]any{"label": "Copy", "click": "c2"}}}},
		{"notification", "show", 30, []any{map[string]any{"title": "Hi"}}},
	} {
		code, n := "", 0
		for ; n < c.most && code == ""; n++ {
			code, _ = call(c.module, c.method, c.args...)
		}
		if code != "EBUSY" || n < 3 {
			t.Errorf("%s: %q after %d in a row", c.module, code, n)
		}
	}
	p := &desktopPace{burst: 2, every: time.Second}
	now := time.Now()
	for i, want := range []bool{true, true, false} {
		if p.take(now) != want {
			t.Errorf("take %d at once: %v", i, !want)
		}
	}
	if !p.take(now.Add(time.Second)) || p.take(now.Add(time.Second)) {
		t.Error("one more is due after every, and only one")
	}
}

// A menu the page has open is in the app's main thread, which a question of
// the shell's needs: the question closes it. And the page's own dialogs wait
// for it.
func TestDesktopQuestionClosesAMenu(t *testing.T) {
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierApp)
	opened, closed := make(chan struct{}), make(chan struct{})
	bridge := &fakeDesktopBridge{popping: func(ctx context.Context) {
		close(opened)
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Second):
		}
		close(closed)
	}}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })
	answered := make(chan string, 1)
	go func() {
		code, _ := call("Menu", "popup", "m", []any{map[string]any{"label": "Copy", "click": "c2"}})
		answered <- code
	}()
	<-opened
	if _, _, busy := openDesktopDialog(context.Background()); busy == "" {
		t.Error("a dialog opened over the menu")
	}
	closeDesktopDialog()
	select {
	case <-closed:
	default:
		t.Error("the question is up with the page's menu still open")
	}
	select {
	case <-answered:
	case <-time.After(20 * time.Second):
		t.Fatal("the menu's call never ended")
	}
}
