package shortcut

import (
	"strings"
	"testing"
)

func TestTarget(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Tools\magpie-windows-amd64.exe`:          `C:\Tools\magpie-windows-amd64.exe`,
		`C:\Tools\magpie.exe.old`:                    `C:\Tools\magpie.exe`,
		`C:\Tools\magpie.exe.old-3`:                  `C:\Tools\magpie.exe`,
		`C:\Tools\magpie.exe.new`:                    `C:\Tools\magpie.exe`,
		`C:\Tools\MAGPIE.EXE.OLD`:                    `C:\Tools\MAGPIE.EXE`,
		`C:\old\magpie.exe`:                          `C:\old\magpie.exe`,
		`C:\Tools\magpie.exe.older`:                  `C:\Tools\magpie.exe.older`,
		`/usr/local/bin/magpie`:                      `/usr/local/bin/magpie`,
		`C:\Users\me\Downloads\magpie (1).exe.old-2`: `C:\Users\me\Downloads\magpie (1).exe`,
	} {
		if got := Target(in); got != want {
			t.Errorf("Target(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStale(t *testing.T) {
	exe := "/tools/magpie.exe"
	for _, c := range []struct {
		target, dir string
		stale       bool
	}{
		{"", "", true},                            // no shortcut yet
		{"/tools/magpie.exe", "/tools", false},    // already this one
		{"/TOOLS/Magpie.EXE", "/Tools/", false},   // the same, in another case
		{"/downloads/magpie.exe", "/tools", true}, // the exe was moved
		{"/tools/magpie.exe", "/downloads", true}, // starts in another folder
		{"/tools/magpie.exe", "", true},           // in no folder
	} {
		if got := Stale(c.target, c.dir, exe); got != c.stale {
			t.Errorf("Stale(%q, %q) = %v, want %v", c.target, c.dir, got, c.stale)
		}
	}
}

// Installed apps runs the exe it names, quoted, with the arguments the
// CLI opens the window on (the path has spaces under a user's name).
func TestUninstallCommand(t *testing.T) {
	got := UninstallCommand(`C:\Users\Ann Lee\AppData\Local\Programs\magpie\magpie.exe`)
	want := `"C:\Users\Ann Lee\AppData\Local\Programs\magpie\magpie.exe" uninstall --window`
	if got != want {
		t.Fatalf("UninstallCommand = %s, want %s", got, want)
	}
}

// An entry is magpie's when its UninstallString is the one magpie writes,
// whatever the path; another app's under the same name is not: Tauri's
// NSIS installer (newdee.Magpie) runs its uninstall.exe.
func TestOwnUninstall(t *testing.T) {
	for cmd, want := range map[string]bool{
		UninstallCommand(`C:\Users\Ann Lee\AppData\Local\Programs\magpie\magpie.exe`): true,
		UninstallCommand(`D:\Tools\magpie-windows-amd64.exe`):                         true,
		`"C:\Users\ann\AppData\Local\magpie\uninstall.exe"`:                           false,
		`"C:\Users\ann\AppData\Local\magpie\uninstall.exe" /S`:                        false,
		`C:\Tools\magpie.exe uninstall --window`:                                      false,
		`"C:\a" "C:\b.exe" uninstall --window`:                                        false,
		`" uninstall --window`:                                                        false,
		"":                                                                            false,
	} {
		if got := OwnUninstall(cmd); got != want {
			t.Errorf("OwnUninstall(%s) = %v, want %v", cmd, got, want)
		}
	}
}

// winget takes an Installed apps entry for the package whose product code
// is the entry's key name, or whose name and publisher are the entry's.
// Under "magpie" it was newdee.Magpie's (product code "magpie"), and
// `winget upgrade` installed that app beside magpie (liushiqi on X). The
// names below are winget's own for packages that aren't magpie, read from
// its index (cdn.winget.microsoft.com/cache/source2.msix, 2026-12-03).
func TestInstalledAppsEntryIsNoOtherPackages(t *testing.T) {
	for _, code := range []string{"magpie"} { // newdee.Magpie
		if strings.EqualFold(ProductCode, code) {
			t.Errorf("ProductCode %q is another package's in winget", ProductCode)
		}
	}
	// name "magpie" with publisher "blinue" (Blinue.Magpie) and "dfine"
	// (newdee.Magpie): the publisher alone tells them apart
	for _, pub := range []string{"blinue", "dfine"} {
		if strings.EqualFold(Publisher, pub) {
			t.Errorf("Publisher %q is another magpie's in winget", Publisher)
		}
	}
	if !strings.EqualFold(LegacyProductCode, "magpie") {
		t.Errorf("LegacyProductCode = %q: the entry older magpies wrote is magpie", LegacyProductCode)
	}
}
