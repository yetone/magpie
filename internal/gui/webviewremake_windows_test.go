//go:build windows && !nogui

package gui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// #10776 (china-ztl; the case is szoxidy's): WebView2's browser process
// ends and every window tells of it. They are let go together, once; what
// is opened meanwhile is kept, and a second end within mendGap waits until
// a window is asked for. The windows here have no webview, so it runs
// without a desktop, over ssh too; TestWebViewComesBackFromEachProcessEnd
// does it with real ones.
const testRemakeEnv = "MAGPIE_TEST_WEBVIEW_REMAKE"

func TestBrowserEndedLetsEveryWindowGoOnce(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, self, "-test.run=^$")
	cmd.Env = append(os.Environ(), testRemakeEnv+"=1", "XDG_CONFIG_HOME="+filepath.Join(home, "config"), "LOCALAPPDATA="+filepath.Join(home, "local"), "APPDATA="+filepath.Join(home, "roaming"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "remake: ok") {
		t.Fatalf("%v\n%s", err, out)
	}
	if n := strings.Count(string(out), "were let go"); n != 2 {
		t.Fatalf("the windows were let go %d times for two ends of the browser process\n%s", n, out)
	}
}

func init() {
	if os.Getenv(testRemakeEnv) == "" {
		return
	}
	fail := func(format string, a ...any) {
		fmt.Printf("remake: "+format+"\n", a...)
		os.Exit(1)
	}
	app := application.New(application.Options{Name: "magpie webview remake", Windows: windowsOptions()})
	h := &host{app: app}
	onMain := func(f func() bool) bool { return application.InvokeSyncWithResult(f) }
	waitFor := func(what string, max time.Duration, ok func() bool) {
		for deadline := time.Now().Add(max); !onMain(ok); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				fail("timed out waiting until %s", what)
			}
		}
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			main, panel := &application.WebviewWindow{}, &application.WebviewWindow{}
			application.InvokeSync(func() {
				h.main, h.panel = main, panel
				h.mend(panel, mendRemake)
				b := h.browserDown
				if b == nil {
					fail("the browser process's end wasn't taken up")
				}
				h.mend(main, mendRemake)
				if h.browserDown != b {
					fail("the second window's word of it started another")
				}
				// opened before the windows are even gone: kept, none made
				h.openMain("/?view=usage")
				h.togglePanelNow()
				if h.main != main || h.panel != panel || h.makingPanel || h.mainMake.making {
					fail("a window was made while the browser process is down")
				}
				if !h.mainHeld.making || h.mainHeld.url != "/?view=usage" || h.mainHeld.quiet || !h.panelHeld || len(b.asked) != 1 {
					fail("what was opened isn't kept: %+v panel=%v asked=%d", h.mainHeld, h.panelHeld, len(b.asked))
				}
				h.mainHeld.cancel() // a real window needs a desktop
				h.panelHeld = false
			})
			waitFor("both windows are let go", 5*time.Second, func() bool { return h.main == nil && h.panel == nil })
			waitFor("the first is over", 30*time.Second, func() bool { return h.browserDown == nil })
			if !onMain(func() bool { return h.main == nil && h.panel == nil }) {
				fail("a window nobody had open was made")
			}
			// late words of windows already let go
			application.InvokeSync(func() { h.mend(main, mendRemake); h.mend(panel, mendReload) })
			if !onMain(func() bool { return h.browserDown == nil }) {
				fail("a window let go started another")
			}
			// again within the gap: waits, until a window is asked for
			again := &application.WebviewWindow{}
			application.InvokeSync(func() { h.main = again; h.mend(again, mendRemake) })
			waitFor("the window is let go again", 5*time.Second, func() bool { return h.main == nil })
			time.Sleep(3 * time.Second) // awaitBrowserGone's one, and some
			if !onMain(func() bool { return h.browserDown != nil }) {
				fail("the second end within %s didn't wait", mendGap)
			}
			application.InvokeSync(h.askWindow)
			waitFor("the second is over", 5*time.Second, func() bool { return h.browserDown == nil })
			fmt.Println("remake: ok")
			app.Quit()
		}()
	})
	if err := app.Run(); err != nil {
		panic(err)
	}
	os.Exit(0)
}
