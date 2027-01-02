package update

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// retiredName is the folder beside the app where Install moves the copy
// it replaces. It is kept while any process still runs from it: the magpie
// that installed the update until it has quit, and a `magpie web` or
// `magpie serve` started from the same app, which go on running the old
// version until they restart. On macOS 13 a process whose program file is
// gone is refused every program it starts after (syspolicyd: "Unable
// (errno: 2) to read file", "Security policy would not allow process"),
// the child ended before its first instruction: the open of the new
// version, the shell that relaunches it, and the agents and plugin hosts
// a `magpie web` starts (#2362, #4983). Outside stageDir, so a download
// starting over (Stage) never clears it.
const retiredName = ".magpie-old"

// retiredDir is the folder of the copies Install moved aside from bundle.
func retiredDir(bundle string) string {
	return filepath.Join(filepath.Dir(bundle), retiredName)
}

// retiredSlots is how many numbered places retiredPath looks through
// before it gives up on a steady name.
const retiredSlots = 64

// retiredPath is a place of its own in retiredDir for the copy an install
// moves aside now: on the app's volume, so the move is a rename and the
// running program's file stays the same file, and not named like an app
// (#3965). It is the first free one of "0", "1", …, so the old magpie
// finishing its requests after an update runs from the same path each
// update, where it was `<pid>-<random>`, a path never seen before, every
// time (leon38998 on Discord, #8280: macOS asked again for the local
// network after each update). Install frees the ones nothing runs from
// first (RemoveRetired), so that is "0" but while an older copy still
// runs. Only past retiredSlots taken, which nothing but a stuck removal
// makes, is it a name of its own as before.
func retiredPath(bundle string) string {
	dir := retiredDir(bundle)
	for n := range retiredSlots {
		p := filepath.Join(dir, strconv.Itoa(n))
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%d-%s", os.Getpid(), rand.Text()[:10]))
}

// RemoveRetired removes the copies Install moved aside from bundle that no
// process runs from any more, and their folder once it is empty. One in
// use, or that can't be told, is left for the next time; so is one the
// administrator moved, which only InstallAsAdmin's script can remove.
func RemoveRetired(bundle string) {
	for _, p := range unusedRetired(bundle) {
		if err := os.RemoveAll(p); err != nil && !errors.Is(err, os.ErrPermission) {
			log.Println("update: the app an update replaced is kept:", err)
		}
	}
	os.Remove(retiredDir(bundle)) // only when empty
}

// unusedRetired is the copies in bundle's retiredDir no process runs from,
// another user's (fast user switching) no more than this one's.
func unusedRetired(bundle string) []string {
	if runtime.GOOS != "darwin" || bundle == "" {
		return nil
	}
	entries, err := os.ReadDir(retiredDir(bundle))
	if err != nil {
		return nil
	}
	var unused []string
	for _, e := range entries {
		if !e.IsDir() { // a link is never followed to what it names
			continue
		}
		p := filepath.Join(retiredDir(bundle), e.Name())
		if !runFrom(p) {
			unused = append(unused, p)
		}
	}
	if len(unused) == 0 {
		return nil
	}
	// lsof, asked as this user, doesn't see what another user's processes
	// have open (#12222)
	exes, err := exePaths()
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(unused, func(p string) bool { return anyIn(exes, p) })
}

// exePaths is proc.ExePaths, a variable so tests can have it fail.
var exePaths = proc.ExePaths

// stageInUse says whether the app in the stage folder dir, one an Install
// replaced and couldn't move away, has a process running from it, this
// user's or another's; true when that can't be told.
func stageInUse(dir string) bool {
	app := filepath.Join(dir, stagedName)
	if runtime.GOOS != "darwin" {
		return false
	}
	if _, err := os.Lstat(app); errors.Is(err, os.ErrNotExist) {
		return false
	}
	exes, err := exePaths()
	return err != nil || anyIn(exes, app)
}

// anyIn says whether one of exes, files as the system names them, lies in
// app, a retired or staged copy; true when app can't be looked at.
func anyIn(exes []string, app string) bool {
	want, err := os.Stat(app)
	if err != nil {
		return true
	}
	in := "/" + filepath.Base(filepath.Dir(app)) + "/" + filepath.Base(app) + "/"
	for _, exe := range exes {
		i := strings.LastIndex(exe, in)
		if i < 0 {
			continue
		}
		if fi, err := os.Stat(exe[:i+len(in)-1]); err == nil && os.SameFile(want, fi) {
			return true
		}
	}
	return false
}

// runFrom says whether a process may be running a program in app's
// Contents/MacOS: true unless lsof, asked about each of them, finds none
// open. The process table holds the path a program was started at, which
// the move aside doesn't change, so it is asked by the file itself.
var runFrom = func(app string) bool {
	dir := filepath.Join(app, "Contents", "MacOS")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false // nothing to run: a copy cut short
	}
	if err != nil {
		return true
	}
	args := []string{"-F", "p", "--"}
	for _, e := range entries {
		if e.Type().IsRegular() {
			args = append(args, filepath.Join(dir, e.Name()))
		}
	}
	if len(args) == 3 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := proc.Ask(ctx, "/usr/sbin/lsof", args...)
	// lsof exits 1, saying nothing, when no process has any of them open;
	// anything else (one found, a time out, a warning) keeps the copy
	var exit *exec.ExitError
	return ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 1 || len(out) != 0
}

// retiredEvery is how often a running app removes the copies an update
// replaced (KeepRetiredClear): the one the magpie before ran from is in use
// until it has finished its requests and quit, up to about 18 minutes after
// it handed the gateway over.
const retiredEvery = 30 * time.Minute

// KeepRetiredClear removes what RemoveRetired removes for bundle now and
// every retiredEvery, until ctx ends.
func KeepRetiredClear(ctx context.Context, bundle string) {
	for {
		RemoveRetired(bundle)
		select {
		case <-ctx.Done():
			return
		case <-time.After(retiredEvery):
		}
	}
}
