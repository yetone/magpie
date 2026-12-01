package gui

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// xyxyxy_15591 on Discord: an update put in by itself shouldn't put the
// window up. A restart by itself (Settings' AutoRestart) marks itself, so
// the new version comes back without taking focus; a
// "Restart to update" the user clicked doesn't, and comes to the front as
// it always has. The mark is read once, and one left by a restart that
// never came back (stale) or refused (#894) doesn't make a later start
// quiet.
func TestRestartBySelfComesBackQuietly(t *testing.T) {
	t.Cleanup(func() { restartArranged.Store(false) })
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	mark := filepath.Join(home, "magpie", quietRestartFile)

	exe := filepath.Join(t.TempDir(), "magpie")
	os.WriteFile(exe, []byte("old"), 0o755)
	self, _ := os.Stat(exe)
	os.WriteFile(exe, []byte("newer"), 0o755) // in already: install has nothing to swap
	o := updates
	updates = &updater{exe: exe, self: self, latest: &update.Release{Version: "0.1.9999"}}
	defer func() { updates = o }()
	var refuse bool
	wasRelaunch := relaunchBinary
	relaunchBinary = func(exe, old string, window bool, view string) error {
		if refuse {
			return &update.BlockedError{Err: &os.PathError{Op: "fork/exec", Path: exe, Err: syscall.Errno(4551)}}
		}
		return nil
	}
	defer func() { relaunchBinary = wasRelaunch }()

	// clicked: no mark, the new one comes to the front, even after a
	// restart by itself that left one (it never came back)
	markQuietRestart(false)
	if !restartToUpdate(false, true, "") {
		t.Fatal("restart to update failed")
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatalf("a restart the user asked for is marked quiet: %v", err)
	}
	if quiet, _ := takeQuietRestart(); quiet {
		t.Fatal("the start after a clicked restart is quiet")
	}

	// by itself: marked, read once, not minimised with the window closed
	if !restartBySelf(false, false) {
		t.Fatal("restart by itself failed")
	}
	if quiet, minimised := takeQuietRestart(); !quiet || minimised {
		t.Fatalf("the start after a restart by itself read quiet=%v minimised=%v", quiet, minimised)
	}
	if quiet, _ := takeQuietRestart(); quiet {
		t.Fatal("the mark is read twice")
	}

	// magpie web restarts in place: nothing to mark
	if !restartInto(true, false, "", true) {
		t.Fatal("web restart failed")
	}
	webReexec.Store(false)
	if quiet, _ := takeQuietRestart(); quiet {
		t.Fatal("a web restart marked the app's next start quiet")
	}

	// the new version refused (#894): this one runs on, unmarked
	refuse = true
	if restartBySelf(true, false) {
		t.Fatal("a refused restart said to quit")
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatalf("a refused restart left its mark: %v", err)
	}

	// a mark from a restart that never came back is not this start's
	os.MkdirAll(filepath.Dir(mark), 0o755)
	old := strconv.FormatInt(time.Now().Add(-quietFor-time.Minute).Unix(), 10)
	os.WriteFile(mark, []byte(old+"\n"), 0o644)
	if quiet, _ := takeQuietRestart(); quiet {
		t.Fatal("a stale mark made this start quiet")
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatalf("a stale mark is kept: %v", err)
	}
	for _, bad := range []string{"garbage", quietStampNow() + " junk", quietStampNow() + " minimised more", ""} {
		os.WriteFile(mark, []byte(bad), 0o644)
		if quiet, minimised := takeQuietRestart(); quiet || minimised {
			t.Fatalf("an unreadable mark %q made this start quiet", bad)
		}
	}

	// a mark that says the window was minimised (#3495)
	markQuietRestart(true)
	if quiet, minimised := takeQuietRestart(); !quiet || !minimised {
		t.Fatalf("a minimised mark read quiet=%v minimised=%v", quiet, minimised)
	}
}

// StringKe on X (macOS): after magpie updated itself, its main window was
// gone and only the menu bar icon left. A restart nobody clicked
// (restartBySelf: Settings' AutoRestart, a terminal's magpie update, a
// Remote magpie's ask, another copy's install) asks the new version for
// the window when it was open, minimised on Windows when it was there
// (#3495), and for the tray alone when it was closed. It comes back
// behind the app in front, not over what the user was doing (eating_dream
// on X, showQuietly). Linux brings none back until its quiet show takes
// no focus (#6634). One the user clicked opens the window as it was.
func TestRestartBySelfBringsTheWindowBack(t *testing.T) {
	for _, c := range []struct {
		goos                  string
		open, minimised       bool
		window, backMinimised bool
	}{
		{"darwin", true, false, true, false},
		{"darwin", false, true, false, false}, // #5926
		{"darwin", false, false, false, false},
		{"windows", true, false, true, false},
		{"windows", false, true, true, true},
		{"windows", false, false, false, false},
		{"linux", true, false, false, false}, // #6634
		{"linux", false, true, false, false},
		{"linux", false, false, false, false},
	} {
		if w, m := bySelfWindow(c.goos, c.open, c.minimised); w != c.window || m != c.backMinimised {
			t.Errorf("%s, open %v, minimised %v: asks window=%v minimised=%v, want %v %v", c.goos, c.open, c.minimised, w, m, c.window, c.backMinimised)
		}
	}

	t.Cleanup(func() { restartArranged.Store(false) })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	exe := filepath.Join(t.TempDir(), "magpie")
	os.WriteFile(exe, []byte("old"), 0o755)
	self, _ := os.Stat(exe)
	os.WriteFile(exe, []byte("newer"), 0o755)
	o := updates
	updates = &updater{exe: exe, self: self, latest: &update.Release{Version: "0.1.9999"}}
	defer func() { updates = o }()
	var asked []bool
	wasRelaunch := relaunchBinary
	relaunchBinary = func(exe, old string, window bool, view string) error {
		asked = append(asked, window)
		return nil
	}
	defer func() { relaunchBinary = wasRelaunch }()

	for _, c := range []struct {
		how             string
		open, minimised bool
	}{{"open", true, false}, {"minimised", false, true}, {"closed", false, false}} {
		asked = nil
		if !restartBySelf(c.open, c.minimised) {
			t.Fatalf("%s: restart by itself failed", c.how)
		}
		wantWindow, wantMinimised := bySelfWindow(runtime.GOOS, c.open, c.minimised)
		if len(asked) != 1 || asked[0] != wantWindow {
			t.Fatalf("%s: windows asked for %v, want [%v]", c.how, asked, wantWindow)
		}
		if quiet, minimised := takeQuietRestart(); !quiet || minimised != wantMinimised {
			t.Fatalf("%s: the new version reads quiet=%v minimised=%v, want minimised=%v", c.how, quiet, minimised, wantMinimised)
		}
	}

	// clicked: the window, whatever it was
	asked = nil
	if !restartToUpdate(false, true, "") || len(asked) != 1 || !asked[0] {
		t.Fatalf("clicked: windows asked for %v, want [true]", asked)
	}
}

// markOldQuietRestart writes the mark as a version before this one did,
// minimised when its window was.
func markOldQuietRestart(minimised bool) {
	markQuietRestart(false)
	if minimised {
		f := filepath.Join(settings.Dir(), quietRestartFile)
		b, _ := os.ReadFile(f)
		os.WriteFile(f, []byte(strings.TrimSpace(string(b))+" "+quietMinimisedWord+"\n"), 0o644)
	}
}

func quietStampNow() string { return strconv.FormatInt(time.Now().Unix(), 10) }
