//go:build !nogui

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// The DLLs the window toolkit asks for by name alone: uxtheme.dll as it is
// initialised, the others once a window is made.
var toolkitDLLs = []string{"uxtheme.dll", "dwmapi.dll", "gdiplus.dll", "winbrand.dll"}

// TestPlantedDLLs: magpie is one file, first opened from Downloads. A DLL
// left beside it under the name of one of Windows' own is not loaded.
func TestPlantedDLLs(t *testing.T) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	copyTo := func(from, name string) {
		t.Helper()
		in, err := os.Open(from)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		out, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.Copy(out, in); err != nil {
			t.Fatal(err)
		}
		if err = out.Close(); err != nil {
			t.Fatal(err)
		}
	}
	copyTo(os.Args[0], "magpie.exe")
	for _, name := range toolkitDLLs {
		copyTo(filepath.Join(sys, "version.dll"), name) // any DLL that does nothing
	}
	cmd := exec.Command(filepath.Join(dir, "magpie.exe"), "-test.run=^TestLoadedDLLs$", "-test.v")
	cmd.Env = append(os.Environ(), "MAGPIE_TEST_DLLS=1")
	out, err := cmd.CombinedOutput()
	win, werr := windows.GetWindowsDirectory()
	if werr != nil {
		t.Fatal(werr)
	}
	loaded := strings.ToLower(string(out))
	if err != nil || strings.Contains(loaded, "loaded "+strings.ToLower(dir)) ||
		strings.Count(loaded, "loaded "+strings.ToLower(win)+`\`) != len(toolkitDLLs) {
		t.Errorf("not all are Windows' own: %v\n%s", err, out)
	}
}

// TestLoadedDLLs is the copied program of TestPlantedDLLs: it says where
// the toolkit's DLLs came from.
func TestLoadedDLLs(t *testing.T) {
	if os.Getenv("MAGPIE_TEST_DLLS") == "" {
		t.Skip("run by TestPlantedDLLs")
	}
	// taken out of uxtheme.dll before main, which the planted one lacks
	if w32.AllowDarkModeForWindow == nil {
		t.Errorf("the toolkit was initialised with the uxtheme.dll beside the program")
	}
	for _, name := range toolkitDLLs {
		h, err := windows.LoadLibrary(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var b [windows.MAX_PATH]uint16
		if _, err := windows.GetModuleFileName(h, &b[0], uint32(len(b))); err != nil {
			t.Fatal(err)
		}
		t.Logf("loaded %s", windows.UTF16ToString(b[:]))
	}
}
