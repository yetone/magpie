package clientapp

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// appOfExe on Windows: the name of the Start menu shortcut to exe, which
// is what the Start menu shows (TJHHHH on Discord), else the one the
// program's version information gives; the program's own icon.
func appOfExe(exe string) (App, bool) {
	a, ok := exeApp(exe)
	if n := shortcuts()[strings.ToLower(filepath.Clean(exe))]; n != "" {
		a.Name, ok = n, true
	}
	return a, ok
}

// shortcuts is startMenu of the user's and everyone's Programs folders,
// read again every keepFor.
var shortcuts = func() func() map[string]string {
	var mu sync.Mutex
	var m map[string]string
	var at time.Time
	return func() map[string]string {
		mu.Lock()
		defer mu.Unlock()
		if m == nil || time.Since(at) > keepFor {
			var roots []string
			for _, env := range []string{"APPDATA", "ProgramData"} {
				if d := os.Getenv(env); d != "" {
					roots = append(roots, filepath.Join(d, "Microsoft", "Windows", "Start Menu", "Programs"))
				}
			}
			m, at = startMenu(roots), time.Now()
		}
		return m
	}
}()
