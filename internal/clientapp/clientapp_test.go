package clientapp

import (
	"errors"
	"testing"
)

func TestWord(t *testing.T) {
	for exe, want := range map[string]string{
		"/usr/bin/python3.12":                       "python",
		`C:\Program Files\nodejs\node.exe`:          "node",
		"/Applications/Cherry Studio.app/x/Cherry":  "cherry",
		"/usr/bin/zsh":                              "zsh",
		`C:\Windows\System32\WindowsPowerShell.EXE`: "windowspowershell",
		"/opt/x/7z": "7z",
	} {
		if got := word(exe); got != want {
			t.Errorf("word(%q) = %q, want %q", exe, got, want)
		}
	}
}

// fakeTree gives Of a tree of processes: pid → its program and the
// process after it, and program → its app.
func fakeTree(t *testing.T, exes map[int]string, parents map[int]int, found map[string]App) *int {
	t.Helper()
	reads := new(int)
	oldExe, oldAfter, oldRead := executable, after, readApp
	executable = func(pid int) (string, error) {
		if e, ok := exes[pid]; ok {
			return e, nil
		}
		return "", errors.New("no such process")
	}
	after = func(pid int) int { return parents[pid] }
	readApp = func(exe string) (App, bool) {
		*reads++
		a, ok := found[exe]
		return a, ok
	}
	apps.Lock()
	apps.m = nil
	apps.Unlock()
	t.Cleanup(func() {
		executable, after, readApp = oldExe, oldAfter, oldRead
		apps.Lock()
		apps.m = nil
		apps.Unlock()
	})
	return reads
}

func TestOfWalksPastRuntimesToTheApp(t *testing.T) {
	cherry := "/Applications/Cherry Studio.app/Contents/MacOS/Cherry Studio"
	py := "/Library/Frameworks/Python.framework/Versions/3.12/Resources/Python.app/Contents/MacOS/Python"
	reads := fakeTree(t,
		map[int]string{
			10: "/opt/homebrew/bin/node", 9: cherry,
			20: "/usr/bin/python3", 19: "/bin/zsh", 18: cherry,
			30: py, 29: "/usr/local/bin/uv", 28: cherry,
			40: "/usr/local/bin/tool", 39: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			50: "/usr/local/bin/node", 49: "/usr/local/bin/node", 48: "/usr/local/bin/node", 47: "/usr/local/bin/node", 46: cherry,
			60: "/Applications/magpie.app/Contents/MacOS/magpie", 59: cherry,
			70: "/usr/local/bin/tool", 69: "/Applications/Arc.app/Contents/MacOS/Browser Helper",
		},
		map[int]int{10: 9, 20: 19, 19: 18, 30: 29, 29: 28, 40: 39, 50: 49, 49: 48, 48: 47, 47: 46, 60: 59, 70: 69},
		map[string]App{
			cherry:                   {Name: "Cherry Studio", Icon: []byte("png")},
			"/opt/homebrew/bin/node": {Name: "Node.js JavaScript Runtime"}, // its version information on Windows
			py:                       {Name: "Python"},
			"/Applications/Arc.app/Contents/MacOS/Browser Helper": {Name: "Arc"},
		})
	for pid, want := range map[int]string{
		10: "Cherry Studio", // node run by the app
		20: "",              // a script run from a terminal's shell is the user's own
		30: "Cherry Studio", // Python.app is a runtime, uv too
		40: "",              // a program started by a browser is the browser's
		50: "",              // four runtimes and no app: past the walk
		60: "",              // magpie's own
		70: "",              // a browser by its app's name
		99: "",              // a process that is gone
		1:  "",
	} {
		a, ok := Of(pid)
		if a.Name != want || ok != (want != "") {
			t.Errorf("Of(%d) = %q, %v; want %q", pid, a.Name, ok, want)
		}
	}
	n := *reads
	Of(10)
	Of(30)
	if *reads != n {
		t.Errorf("an app was read again within keepFor: %d reads, then %d", n, *reads)
	}
}
