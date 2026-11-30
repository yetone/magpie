package agent

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Google's folder is not Android Studio's alone: on a Mac Chrome keeps its
// profiles in Google/Chrome, and an open of that folder that macOS never
// answered held the detection, and the Library tab with it (tburman,
// #8245). The detection opens Android Studio's folders there and no other:
// a watch on a Chrome folder beside one sees no open.
func TestCopilotJetBrainsOpensNoOtherGoogleFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	google := filepath.Join(home, ".local", "share", "Google")
	chrome := filepath.Join(google, "Chrome")
	for _, d := range []string{chrome, filepath.Join(google, "AndroidStudio2025.1", copilotJBPlugin)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		t.Skip("no inotify here:", err)
	}
	defer syscall.Close(fd)
	if _, err := syscall.InotifyAddWatch(fd, chrome, syscall.IN_OPEN); err != nil {
		t.Skip("no watch on the folder:", err)
	}
	opened := func() bool {
		n, _ := syscall.Read(fd, make([]byte, 4096))
		return n > 0
	}
	if !copilotJBInstalled(home) {
		t.Error("Android Studio's plugin beside Chrome's folder is not found")
	}
	if opened() {
		t.Error("the detection opened Google/Chrome, which is no IDE's folder")
	}
	// the watch does see an open of the folder
	f, err := os.Open(chrome)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if !opened() {
		t.Fatal("the watch saw no open of the folder")
	}
}
