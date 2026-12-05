package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The quit of the Antigravity app for a switch of agy's account the user
// picked (provider.AgyAppQuit): on a Mac it is quit as ⌘Q does and opened
// again once agy is switched; one that doesn't end (it may be asking
// something) is an error and is never opened a second time; one not
// running is nothing to do.
func TestAgyAppQuitOnMac(t *testing.T) {
	if runtime.GOOS == "windows" {
		// findRestartable matches the bundle's executable by filepath.Join,
		// which is "\" here, against a Mac's "/" command line; the Mac path
		// never runs on Windows (restartOnMac is darwin's alone)
		t.Skip("a Mac bundle's paths")
	}
	home := restartSandbox(t)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "Antigravity.app", "com.google.antigravity", "Electron")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	alive := true
	running = func(pat string) []runningProc {
		if p := (runningProc{time.Hour, bundle + "/Contents/MacOS/Electron"}); alive && regexp.MustCompile(pat).MatchString(p.cmd) {
			return []runningProc{p}
		}
		return nil
	}
	var did []string
	appQuit = func(_ context.Context, b string) error { did = append(did, "quit "+b); alive = false; return nil }
	appOpen = func(_ context.Context, b string) error { did = append(did, "open "+b); alive = true; return nil }
	reopen, err := agyAppQuit(context.Background())
	if err != nil || alive || !slices.Equal(did, []string{"quit " + bundle}) {
		t.Fatalf("agyAppQuit = %v; alive %v, did %q", err, alive, did)
	}
	if err := reopen(context.Background()); err != nil || !alive || !slices.Equal(did, []string{"quit " + bundle, "open " + bundle}) {
		t.Fatalf("reopen = %v; did %q", err, did)
	}

	did = nil
	appQuit = func(_ context.Context, b string) error { did = append(did, "quit "+b); return nil }
	appQuitWait = 50 * time.Millisecond
	if reopen, err := agyAppQuit(context.Background()); err == nil || reopen != nil || !strings.Contains(err.Error(), "still open") || !slices.Equal(did, []string{"quit " + bundle}) {
		t.Fatalf("agyAppQuit of an app that stays = %v; did %q", err, did)
	}

	did, alive = nil, false
	reopen, err = agyAppQuit(context.Background())
	if err != nil || len(did) != 0 {
		t.Fatalf("agyAppQuit with no app = %v; did %q", err, did)
	}
	if err := reopen(context.Background()); err != nil || len(did) != 0 {
		t.Fatalf("reopen with no app = %v; did %q", err, did)
	}
}

// On Windows its windows are asked to close; one gone to the tray is
// ended, and opened again from its own exe; one still showing a window is
// never ended.
func TestAgyAppQuitOnWindows(t *testing.T) {
	const exe = `C:\Users\u\AppData\Local\Programs\antigravity\Antigravity.exe`
	for _, c := range []struct {
		name  string
		shown bool
		want  []string
		err   string
	}{
		{"tray", false, []string{"close 10 11", "end 10", "open " + exe}, ""},
		{"asking", true, []string{"close 10 11"}, "still open"},
	} {
		t.Run(c.name, func(t *testing.T) {
			restartSandbox(t)
			restartOnWindows = true
			appCloseWait, appBackWait = 100*time.Millisecond, time.Second
			alive := true
			start := time.Now().Add(-time.Hour)
			winProcs = func(name string) []winProc {
				if !alive || !strings.EqualFold(name, "Antigravity.exe") {
					return nil
				}
				return []winProc{
					{pid: 10, parent: 4, image: exe, start: start},
					{pid: 11, parent: 10, image: exe, start: start.Add(time.Second)},
				}
			}
			winShown = func([]int) bool { return c.shown }
			var did []string
			winClose = func(pids []int) error {
				slices.Sort(pids)
				did = append(did, "close "+strings.Trim(fmt.Sprint(pids), "[]"))
				return nil
			}
			winEnd = func(pid int) error { did = append(did, fmt.Sprint("end ", pid)); alive = false; return nil }
			winLaunch = func(p winProc) error { did = append(did, "open "+p.image); alive = true; return nil }
			reopen, err := agyAppQuit(context.Background())
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) || reopen != nil {
					t.Fatalf("agyAppQuit = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			} else if err := reopen(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(did, c.want) {
				t.Fatalf("did %q, want %q", did, c.want)
			}
		})
	}
}
