//go:build (windows || linux) && !nogui

package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/testenv"
)

// ZacLille on X (Windows): Pause Gateway from the tray, then Resume
// Gateway, and the menu said Resume Gateway for good; Pause Gateway never
// came back. relabel set each item's label and then called Menu.Update,
// which on Windows and Linux builds a menu of its own for the items and
// points them at it, while the tray shows the one it built at SetMenu (a
// Win32 popup, a dbusmenu): the relabel after the pause still reached the
// tray, every later one didn't (labelTray). This pauses and resumes a real
// gateway twice, as the tray's item does, and reads each line of the menu
// the tray shows after each (trayLines: the popup's HMENU on Windows, the
// dbusmenu's layout on Linux, as a panel asks for it).
//
// The tray is Wails' own, in a child, as the app makes it. The Mac's
// Menu.Update rebuilt the tray's own NSMenu, so it was never wrong there.
const testTrayLabelsEnv = "MAGPIE_TEST_TRAY_LABELS"

// trayTicked begins a ticked line trayLines reads.
const trayTicked = "✓ "

func TestTrayMenuFollowsPauseAndResume(t *testing.T) {
	if why := trayLinesSkip(); why != "" {
		t.Skip(why)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-test.run=^$")
	cmd.Env = append(os.Environ(), testTrayLabelsEnv+"=1",
		"HOME="+h, "USERPROFILE="+h,
		"APPDATA="+filepath.Join(h, "AppData", "Roaming"),
		"LOCALAPPDATA="+filepath.Join(h, "AppData", "Local"),
		"XDG_CONFIG_HOME="+filepath.Join(h, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(h, ".cache"),
		"XDG_DATA_HOME="+filepath.Join(h, ".local", "share"),
		"MAGPIE_ADDR=127.0.0.1:"+strconv.Itoa(freePort(t)),
		testenv.Marker+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "tray labels: ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func init() {
	if os.Getenv(testTrayLabelsEnv) == "" {
		return
	}
	fail := func(format string, a ...any) {
		fmt.Printf("tray labels: "+format+"\n", a...)
		os.Exit(1)
	}
	testenv.Offline()
	// the app's: no agents connected, so a pause and a resume are the
	// gateway's alone
	pausable.Store(true)
	pauseWired = func() []*agent.Agent { return nil }
	pauseFind = func(id string) (*agent.Agent, error) { return nil, errors.New("no agent " + id) }

	const lang, version = "zh", "0.1.0"
	app := application.New(application.Options{
		Name:    "magpie tray labels regression",
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
		Linux:   application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
	})
	menu := app.NewMenu()
	items := layTrayMenu(menu, trayMenuLabels(lang, version, "", pausedNow()), false)
	tray := app.SystemTray.New()
	tray.SetMenu(menu)
	// Run's relabel, as onPaused calls it
	onPaused = func() {
		application.InvokeSync(func() { labelTray(items, trayMenuLabels(lang, version, "", pausedNow())) })
	}

	ticked := false // lightweight mode's line
	expect := func(when string, paused bool) {
		l := trayMenuLabels(lang, version, "", paused)
		want := []string{l.open, l.light, l.pause, l.version, l.restart, l.quit}
		if ticked {
			want[1] = trayTicked + l.light
		}
		var got []string
		for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			var err error
			got, err = trayLines(tray)
			if err != nil {
				fail("%s: %v", when, err)
			}
			if got != nil || time.Now().After(deadline) {
				break
			}
		}
		if !reflect.DeepEqual(got, want) {
			fail("%s: the tray's menu reads %q, want %q", when, got, want)
		}
	}
	port, _ := strconv.Atoi(strings.TrimPrefix(os.Getenv("MAGPIE_ADDR"), "127.0.0.1:"))

	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			gatewayMu.Lock()
			out := startHere()
			gatewayMu.Unlock()
			if !out.OK {
				fail("gateway not served: %+v", out)
			}
			expect("at start", false)
			for i := 1; i <= 2; i++ {
				if r := pauseGateway(); !r.Paused || r.Error != "" {
					fail("pause %d: %+v", i, r)
				}
				if answers(port) {
					fail("pause %d: the gateway still answers", i)
				}
				expect(fmt.Sprintf("after pause %d", i), true)
				if r := resumeGateway(); r.Paused || r.Error != "" || r.Fix != nil {
					fail("resume %d: %+v", i, r)
				}
				if !answers(port) {
					fail("resume %d: the gateway doesn't answer", i)
				}
				expect(fmt.Sprintf("after resume %d", i), false)
			}
			// lightweight mode's tick, as onLight sets it, twice over, and
			// kept by a relabel after it
			for i := 1; i <= 2; i++ {
				for _, ticked = range []bool{true, false} {
					application.InvokeSync(func() { items.light.SetChecked(ticked) })
					expect(fmt.Sprintf("lightweight mode %v, %d", ticked, i), false)
					onPaused()
					expect(fmt.Sprintf("lightweight mode %v, %d, relabelled", ticked, i), false)
				}
			}
			gatewayMu.Lock()
			stopServedLocked()
			gatewayMu.Unlock()
			fmt.Println("tray labels: ok")
			app.Quit()
		}()
	})
	if err := app.Run(); err != nil {
		fail("%v", err)
	}
	os.Exit(0)
}
