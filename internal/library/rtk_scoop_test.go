package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRTKWindowsManagedInstallation(t *testing.T) {
	for _, c := range []struct {
		name, dir, marker, contents string
		managed, linked             bool
	}{
		{"scoop-shim", "scoop/shims", "rtk.shim", `path = "C:\Users\tester\scoop\apps\rtk\current\rtk.exe"`, true, false},
		{"custom-root-shim", "tools/shims", "rtk.shim", `path = "D:\tools\apps\rtk\current\rtk.exe"`, true, false},
		{"empty-shim", "scoop/shims", "rtk.shim", "", true, false},
		{"current-install", "scoop/apps/rtk/current", "scoop-install.json", `{"architecture":"64bit","bucket":"main"}`, true, false},
		{"legacy-install", "scoop/apps/rtk/0.28.2", "install.json", `{"architecture":"64bit","bucket":"main"}`, true, false},
		{"global-install", "ProgramData/scoop/apps/RTK/current", "scoop-install.json", `{"architecture":"64bit","bucket":"main"}`, true, false},
		{"linked-install", "scoop/apps/rtk/current", "scoop-install.json", `{"architecture":"64bit","bucket":"main"}`, true, true},
		{"standalone", ".local/bin", "", "", false, false},
		{"unmanaged-shims-folder", "scoop/shims", "", "", false, false},
		{"unmanaged-apps-folder", "tools/apps/rtk/current", "", "", false, false},
		{"other-package", "scoop/apps/rtk-helper/current", "install.json", `{"bucket":"main"}`, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			bin := filepath.Join(h, filepath.FromSlash(c.dir), "rtk.exe")
			write(t, bin, "rtk shim or binary")
			if c.marker != "" {
				write(t, filepath.Join(filepath.Dir(bin), c.marker), c.contents)
			}
			if c.linked {
				link := filepath.Join(h, "links", "rtk.exe")
				if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(bin, link); err != nil {
					t.Skipf("creating a symlink: %v", err)
				}
				bin = link
			}
			t.Setenv("PATH", filepath.Join(h, "empty"))
			win, arch, records := rtkOnWindows, rtkArch, wingetRecords
			rtkOnWindows, rtkArch = true, "amd64"
			wingetRecords = func() ([]string, bool) { return []string{filepath.Join(h, "winget")}, true }
			forgetWingetOwned()
			t.Cleanup(func() {
				rtkOnWindows, rtkArch, wingetRecords = win, arch, records
				forgetWingetOwned()
			})
			var want []string
			if !c.managed {
				want = []string{rtkWindowsRelease, bin}
			}
			if got := rtkUpgrader(bin); !slices.Equal(got, want) {
				t.Fatalf("upgrader for %s = %q, want %q", c.name, got, want)
			}
			got, err := os.ReadFile(bin)
			if err != nil || string(got) != "rtk shim or binary" {
				t.Fatalf("installed file changed: %q, %v", got, err)
			}
		})
	}
}
