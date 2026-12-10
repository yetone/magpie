package agent

import (
	"path/filepath"
	"testing"
)

// DeepSeek Harness Desktop's own profile takes plugins only from the dsh
// the app carries (eiyuuzaki2333 on X: a hook given to dsh never ran in the
// app). That dsh is found in the official bundle's resources, at the app's
// version, and on Windows beside the exe its installer registered; a
// community shell, or an app without it, carries none.
func TestDshDesktopCLI(t *testing.T) {
	_, _, apps, reg := dshOfficialHome(t)
	if bin, v := DshDesktopCLI(); bin != "" || v != "" {
		t.Fatalf("nothing installed: %q %q", bin, v)
	}

	// a shell around the same dsh carries none
	installApp(t, apps, "DSH NEXT.app", dshNextPlist)
	writeTestFile(t, filepath.Join(apps, "DSH NEXT.app", "Contents", "Resources", "runtime", "cli", "bin", "dsh"), "#!/bin/sh\n", 0o755)
	if bin, _ := DshDesktopCLI(); bin != "" {
		t.Fatalf("DSH NEXT taken for the app's carrier: %s", bin)
	}

	// the official app before it is whole: no carrier
	installApp(t, apps, "DeepSeek Harness.app", dshAppPlist)
	if bin, _ := DshDesktopCLI(); bin != "" {
		t.Fatalf("a carrier the bundle doesn't have: %s", bin)
	}
	carrier := filepath.Join(apps, "DeepSeek Harness.app", "Contents", "Resources", "runtime", "cli", "bin", "dsh")
	writeTestFile(t, carrier, "#!/bin/sh\n", 0o755)
	if bin, v := DshDesktopCLI(); bin != carrier || v != "0.2.0-rc.2" {
		t.Fatalf("the app's carrier: %q %q", bin, v)
	}

	// Windows: beside the exe the installer registered, at its version
	writeTestFile(t, filepath.Join(apps, "DeepSeek Harness.app", "Contents", "Info.plist"), "", 0o644)
	picked := t.TempDir()
	writeTestFile(t, filepath.Join(picked, "DeepSeek Harness.exe"), "MZ", 0o755)
	reg["1bf39983-50d0-5fe0-9ef4-cece76f67c5e"] = [2]string{picked, "0.2.3-alpha.4"}
	if bin, _ := DshDesktopCLI(); bin != "" {
		t.Fatalf("a carrier the install doesn't have: %s", bin)
	}
	cmd := filepath.Join(picked, "resources", "runtime", "cli", "bin", "dsh.cmd")
	writeTestFile(t, cmd, "@echo off\r\n", 0o755)
	if bin, v := DshDesktopCLI(); bin != cmd || v != "0.2.3-alpha.4" {
		t.Fatalf("the Windows app's carrier: %q %q", bin, v)
	}
}
