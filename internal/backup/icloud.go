package backup

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/usage"
)

// Backups in iCloud Drive (iTialx on X: 配置备份能支持 iCloud 吗). On a Mac
// with iCloud Drive on, Settings offers it as the backup folder in one
// click: a folder for this computer in a "magpie" folder there.
//
// What iCloud does to a folder it syncs, and what is done about it:
//   - Optimize Mac Storage takes a file's bytes off the disk. Since macOS 14
//     it stays at its name with no data (dataless); on macOS 12 and 13 it
//     becomes ".<name>.icloud". Either is a backup not read yet: counted as
//     unknown, never "no backups", its download asked for (autoDownload)
//     instead of a read that would wait on the network, read at a later
//     look, and pruned by its name as any other. A read that fails
//     (offline) is unknown too and tried again (scanAuto doesn't keep it).
//   - A conflict copy ("magpie-…-auto 2.json") is at no backup's name, so it
//     is never listed, put back or removed (autoName).
//   - Two Macs on one iCloud account: each has a folder of its own, named for
//     the computer, so one's schedule, list and pruning never take the
//     other's backups for its own (all three go by the folder's files).

// icloudOS is the system iCloud Drive is looked for on: a var so a test
// on any system can stand for a Mac.
var icloudOS = runtime.GOOS

// iCloudRoot is where iCloud Drive's folder is on a Mac, there or not; ""
// elsewhere.
func iCloudRoot() string {
	if icloudOS != "darwin" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs")
}

// ICloudDrive is iCloud Drive's folder when it is on this Mac, else "".
func ICloudDrive() string {
	r := iCloudRoot()
	if r == "" {
		return ""
	}
	if fi, err := os.Stat(r); err != nil || !fi.IsDir() {
		return ""
	}
	return r
}

// ICloudDir is the folder the backups of this computer go in in iCloud
// Drive: magpie/<this computer's name>. "" when iCloud Drive isn't here.
func ICloudDir() string {
	r := ICloudDrive()
	if r == "" {
		return ""
	}
	return filepath.Join(r, "magpie", computerFolder())
}

// computerFolder is this computer's name as a folder name: the one sync
// shows it by (usage.Computer), with what a Mac's file names can't hold
// taken out, or its id.
func computerFolder() string {
	id, name := usage.Computer()
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == ':' || r == '\\' || r < ' ' {
			return '-'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" {
		name = id
	}
	return name
}

// errNoICloud is a folder in iCloud Drive with iCloud Drive not on: the
// backups there can't be read or written, which is unknown, not "none".
var errNoICloud = errors.New("iCloud Drive isn't on on this Mac: turn it on, or pick another folder")

// ICloudGone says dir is in iCloud Drive while iCloud Drive isn't here
// (signed out, or turned off), so nothing makes a plain folder in its place.
func ICloudGone(dir string) bool {
	r := iCloudRoot()
	return r != "" && inside(dir, r) && ICloudDrive() == ""
}

// inICloud is dir's path under iCloud Drive, "." for iCloud Drive itself,
// when it is in it; "" when not.
func inICloud(dir string) string {
	r := iCloudRoot()
	if r == "" || !inside(dir, r) {
		return ""
	}
	rel, err := filepath.Rel(filepath.Clean(r), filepath.Clean(dir))
	if err != nil || strings.HasPrefix(rel, "..") {
		return "." // inside by letter case alone
	}
	return filepath.ToSlash(rel)
}

// UseICloud makes iCloud Drive's folder for this computer the backup
// folder, made if it isn't there.
func UseICloud() error {
	dir := ICloudDir()
	if dir == "" {
		return errNoICloud
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	c, err := LoadAuto()
	if err != nil {
		return err
	}
	c.Dir = dir
	return SaveAuto(c)
}

// icloudStub is the name macOS 12 and 13 give a file Optimize Mac Storage
// took off the disk: ".<name>.icloud".
var icloudStub = lazyre.New(`^\.(.+)\.icloud$`)

// stubOf is the backup name an iCloud placeholder stands for, or "".
func stubOf(file string) string {
	if icloudOS != "darwin" {
		return ""
	}
	m := icloudStub.FindStringSubmatch(file)
	if m == nil || !autoName.MatchString(m[1]) {
		return ""
	}
	return m[1]
}

// autoDownload asks iCloud for the file at path, which a placeholder
// stands for; it comes down in the background, read at a later look. A
// var so tests see what is asked and nothing is run.
var autoDownload = func(path string) {
	cmd := proc.Command("/usr/bin/brctl", "download", path)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// autoDataless says a file's bytes aren't on the disk: a var so a test can
// stand for iCloud's eviction, which no test can make.
var autoDataless = dataless

var (
	askedMu sync.Mutex
	asked   = map[string]time.Time{} // when each placeholder's download was last asked for
)

// askDownload asks for path's download, at most every ten minutes.
func askDownload(path string) {
	askedMu.Lock()
	if t, ok := asked[path]; ok && time.Since(t) < 10*time.Minute {
		askedMu.Unlock()
		return
	}
	if len(asked) > 1000 {
		clear(asked)
	}
	asked[path] = time.Now()
	askedMu.Unlock()
	autoDownload(path)
}
