package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
)

// fakeICloud makes the test's home a Mac's, its computer named name, and
// gives iCloud Drive's folder when on (a fake: nothing reaches iCloud).
// Placeholders' downloads asked for are recorded, never run.
func fakeICloud(t *testing.T, on bool, name string) (root string, asks *[]string) {
	t.Helper()
	old := icloudOS
	icloudOS = "darwin"
	var got []string
	autoDownload = func(p string) { got = append(got, p) }
	askedMu.Lock()
	clear(asked)
	askedMu.Unlock()
	t.Cleanup(func() {
		icloudOS = old
		autoDownload = func(string) {}
	})
	nameComputer(t, name)
	h, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(h, "Library", "Mobile Documents", "com~apple~CloudDocs")
	if on {
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, &got
}

// nameComputer names this computer as Settings › Sync does
// (usage-computer.json, beside the providers).
func nameComputer(t *testing.T, name string) {
	t.Helper()
	p := filepath.Join(filepath.Dir(provider.Path()), "usage-computer.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, fmt.Appendf(nil, `{"id":"0123456789abcdef","name":%q}`, name), 0o600); err != nil {
		t.Fatal(err)
	}
}

// iTialx on X (配置备份能支持 iCloud 吗): on a Mac with iCloud Drive on, it
// is offered, and picked it is a folder for this computer in a magpie
// folder there, made then, where the backups go. Without iCloud Drive, or
// off a Mac, it isn't offered and can't be picked.
func TestAutoBackupToICloud(t *testing.T) {
	autoHome(t)
	root, _ := fakeICloud(t, false, "Studio")
	if v := AutoStatus(); v.ICloud || v.ICloudPath != "" {
		t.Fatalf("no iCloud Drive: offered %+v", v)
	}
	if err := UseICloud(); !errors.Is(err, errNoICloud) {
		t.Fatalf("picked with no iCloud Drive: %v", err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("iCloud Drive's folder made without it: %v", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if v := AutoStatus(); !v.ICloud || v.ICloudPath != "" {
		t.Fatalf("iCloud Drive on: %+v", v)
	}
	if err := UseICloud(); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "magpie", "Studio")
	if fi, err := os.Stat(want); err != nil || !fi.IsDir() {
		t.Fatalf("the folder in iCloud Drive: %v", err)
	}
	v := AutoStatus()
	if v.Dir != want || !v.Custom || v.ICloudPath != "magpie/Studio" || v.Inside {
		t.Fatalf("in iCloud Drive: %+v", v)
	}
	b, err := AutoTick(t0, "test")
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	if _, err := os.Stat(filepath.Join(want, b.Name)); err != nil {
		t.Fatal(err)
	}
	if l := autoList(t); len(l) != 1 || l[0].Name != b.Name {
		t.Fatalf("listed %+v", l)
	}

	// the same folder anywhere but a Mac is no iCloud Drive
	icloudOS = "linux"
	if v := AutoStatus(); v.ICloud || v.ICloudPath != "" {
		t.Fatalf("off a Mac: %+v", v)
	}
	if err := UseICloud(); !errors.Is(err, errNoICloud) {
		t.Fatalf("picked off a Mac: %v", err)
	}
}

// Two Macs on one iCloud account each keep their backups in a folder of
// their own: a newer pile of the other's neither puts off this one's
// schedule nor is pruned by it, nor is it listed here. A computer's name
// that a folder can't hold is made one that it can.
func TestAutoICloudEachMacItsOwn(t *testing.T) {
	autoHome(t)
	root, _ := fakeICloud(t, true, "Work: Mac/2")
	if err := UseICloud(); err != nil {
		t.Fatal(err)
	}
	if v := AutoStatus(); v.ICloudPath != "magpie/Work- Mac-2" {
		t.Fatalf("folder %q", v.ICloudPath)
	}
	if err := SaveAuto(AutoConfig{Dir: AutoStatus().Dir, Keep: 3, Hours: 24}); err != nil {
		t.Fatal(err)
	}
	first, err := AutoTick(t0, "test")
	if err != nil || first == nil {
		t.Fatal(first, err)
	}
	whole, err := os.ReadFile(filepath.Join(AutoStatus().Dir, first.Name))
	if err != nil {
		t.Fatal(err)
	}
	// the other Mac backs up every hour after this one's first
	other := filepath.Join(root, "magpie", "Home")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	var theirs []string
	for i := range 10 {
		at := t0.Add(time.Duration(i+1) * time.Hour)
		name := "magpie-" + at.Format("20060102-150405") + "-auto.json"
		var f autoFile
		if err := json.Unmarshal(whole, &f); err != nil {
			t.Fatal(err)
		}
		f.Made = at
		data, _ := json.Marshal(f)
		if err := os.WriteFile(filepath.Join(other, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		theirs = append(theirs, name)
	}
	for i := range 4 {
		if err := profile.Save("work", profile.Profile{Fields: map[string]string{"claude.model": fmt.Sprint("acme/m", i)}}); err != nil {
			t.Fatal(err)
		}
		at := t0.Add(time.Duration(i+1) * 24 * time.Hour)
		if b, err := AutoTick(at, "test"); err != nil || b == nil {
			t.Fatalf("day %d: %+v %v", i+1, b, err)
		}
	}
	if l := autoList(t); len(l) != 3 || l[0].Made.Before(t0.Add(4*24*time.Hour)) {
		t.Fatalf("this Mac's: %+v", l)
	}
	for _, n := range theirs {
		if _, err := os.Stat(filepath.Join(other, n)); err != nil {
			t.Fatalf("the other Mac's %s: %v", n, err)
		}
	}
}

// A backup iCloud hasn't brought down, or can't just now (offline), is a
// file that can't be read: it is unknown, counted, not listed and not
// "none", and read again at the next look, not remembered as damaged.
func TestAutoUnreadIsUnknown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file's mode doesn't stop a read on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of any mode")
	}
	autoHome(t)
	fakeICloud(t, true, "Studio")
	if err := UseICloud(); err != nil {
		t.Fatal(err)
	}
	b, err := AutoTick(t0, "test")
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	p := filepath.Join(AutoStatus().Dir, b.Name)
	clear(autoSeen) // a fresh start: nothing read yet
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(p, 0o600) })
	v := AutoStatus()
	if len(v.Backups) != 0 || v.Unread != 1 || v.Error != "" {
		t.Fatalf("not readable: %d listed, %d unread, %q", len(v.Backups), v.Unread, v.Error)
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	v = AutoStatus()
	if len(v.Backups) != 1 || v.Backups[0].Name != b.Name || v.Unread != 0 {
		t.Fatalf("readable again: %+v, %d unread", v.Backups, v.Unread)
	}
	// one damaged stays out, as before, and isn't unknown
	if err := os.WriteFile(filepath.Join(AutoStatus().Dir, "magpie-20261101-000000-auto.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := AutoStatus(); len(v.Backups) != 1 || v.Unread != 0 {
		t.Fatalf("with a damaged one: %+v, %d unread", v.Backups, v.Unread)
	}
}

// On macOS 12 and 13 Optimize Mac Storage leaves ".<name>.icloud" where a
// backup was: it is a backup not read yet, its download asked for (once
// in a while, not at every look), pruned by its name as any other when
// older than what is kept, and kept when newer. One whose file is there
// too is the file.
func TestAutoICloudPlaceholder(t *testing.T) {
	autoHome(t)
	_, asks := fakeICloud(t, true, "Studio")
	if err := UseICloud(); err != nil {
		t.Fatal(err)
	}
	dir := AutoStatus().Dir
	if err := SaveAuto(AutoConfig{Dir: dir, Keep: 1, Hours: 24}); err != nil {
		t.Fatal(err)
	}
	stub := func(name string) string {
		p := filepath.Join(dir, "."+name+".icloud")
		if err := os.WriteFile(p, []byte("bplist00"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	newer := "magpie-20261201-000000-auto.json"
	stub(newer)
	v := AutoStatus()
	if len(v.Backups) != 0 || v.Unread != 1 {
		t.Fatalf("a placeholder: %+v, %d unread", v.Backups, v.Unread)
	}
	AutoStatus()
	if want := []string{filepath.Join(dir, newer)}; !slices.Equal(*asks, want) {
		t.Fatalf("downloads asked for %v, want %v once", *asks, want)
	}

	older := stub("magpie-20261001-000000-auto.json")
	b, err := AutoTick(t0, "test")
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	if _, err := os.Stat(older); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a placeholder older than what is kept stays: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "."+newer+".icloud")); err != nil {
		t.Fatalf("a placeholder newer than what is kept: %v", err)
	}
	if v := AutoStatus(); len(v.Backups) != 1 || v.Unread != 1 {
		t.Fatalf("after a backup: %+v, %d unread", v.Backups, v.Unread)
	}
	// its file come down beside it: the file, read
	stub(b.Name)
	if v := AutoStatus(); len(v.Backups) != 1 || v.Backups[0].Name != b.Name || v.Unread != 1 {
		t.Fatalf("a file and its placeholder: %+v, %d unread", v.Backups, v.Unread)
	}
	// anywhere but a Mac it is a file of the user's
	icloudOS = "linux"
	if v := AutoStatus(); v.Unread != 0 {
		t.Fatalf("off a Mac: %d unread", v.Unread)
	}
}

// iCloud's conflict copy, "<name> 2.json", is at no backup's name: never
// listed, put back or removed, and the backups beside it work as before.
func TestAutoICloudConflictCopy(t *testing.T) {
	autoHome(t)
	fakeICloud(t, true, "Studio")
	if err := UseICloud(); err != nil {
		t.Fatal(err)
	}
	dir := AutoStatus().Dir
	if err := SaveAuto(AutoConfig{Dir: dir, Keep: 1, Hours: 1}); err != nil {
		t.Fatal(err)
	}
	b, err := AutoTick(t0, "test")
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	whole, err := os.ReadFile(filepath.Join(dir, b.Name))
	if err != nil {
		t.Fatal(err)
	}
	copied := strings.TrimSuffix(b.Name, ".json") + " 2.json"
	if err := os.WriteFile(filepath.Join(dir, copied), whole, 0o600); err != nil {
		t.Fatal(err)
	}
	setTheme(t, "light")
	next, err := AutoTick(t0.Add(2*time.Hour), "test")
	if err != nil || next == nil {
		t.Fatal(next, err)
	}
	if l := autoList(t); len(l) != 1 || l[0].Name != next.Name {
		t.Fatalf("listed %+v", l)
	}
	if _, err := os.Stat(filepath.Join(dir, copied)); err != nil {
		t.Fatalf("the conflict copy: %v", err)
	}
	if _, _, err := AutoRestore(copied, "test"); err == nil {
		t.Fatal("a conflict copy put back")
	}
}

// Backups kept in iCloud Drive with iCloud Drive then turned off (signed
// out): unknown, said, and no plain folder made where iCloud Drive's was.
func TestAutoICloudSignedOut(t *testing.T) {
	autoHome(t)
	root, _ := fakeICloud(t, true, "Studio")
	if err := UseICloud(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	v := AutoStatus()
	if v.Error != errNoICloud.Error() || v.ICloud || v.ICloudPath != "magpie/Studio" {
		t.Fatalf("signed out: %+v", v)
	}
	if b, err := AutoTick(t0, "test"); !errors.Is(err, errNoICloud) {
		t.Fatalf("backed up signed out: %+v %v", b, err)
	}
	if _, err := AutoNow("test"); !errors.Is(err, errNoICloud) {
		t.Fatalf("Back up now signed out: %v", err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a folder made where iCloud Drive's was: %v", err)
	}
}

// From macOS 14 an evicted backup stays at its name with its bytes off the
// disk: it isn't read (that would wait on iCloud under the lock every look
// takes), its download is asked for, and once it is down it is listed.
func TestAutoICloudDataless(t *testing.T) {
	autoHome(t)
	_, asks := fakeICloud(t, true, "Studio")
	if err := UseICloud(); err != nil {
		t.Fatal(err)
	}
	b, err := AutoTick(t0, "test")
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	p := filepath.Join(AutoStatus().Dir, b.Name)
	clear(autoSeen) // a fresh start: nothing read yet
	autoDataless = func(fi fs.FileInfo) bool { return fi.Name() == b.Name }
	t.Cleanup(func() { autoDataless = dataless })
	if v := AutoStatus(); len(v.Backups) != 0 || v.Unread != 1 {
		t.Fatalf("evicted: %+v, %d unread", v.Backups, v.Unread)
	}
	if want := []string{p}; !slices.Equal(*asks, want) {
		t.Fatalf("downloads asked for %v, want %v", *asks, want)
	}
	if _, ok := autoSeen[p]; ok {
		t.Fatal("an evicted backup was read")
	}
	autoDataless = dataless // come down
	if v := AutoStatus(); len(v.Backups) != 1 || v.Backups[0].Name != b.Name || v.Unread != 0 {
		t.Fatalf("downloaded: %+v, %d unread", v.Backups, v.Unread)
	}
}
