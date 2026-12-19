package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// OpenCode Desktop's Windows folders are looked in only where the app
// folder has them: on a Mac, every state poll read opencode-cli.version
// from each build's two Windows paths in each app folder, 28 failed
// opens. A Windows install in the same folder is still read.
func TestOpenCodeVersionReadsNoFolderTheAppsHaveNot(t *testing.T) {
	_, apps := openCodeDesktopMac(t)
	if err := os.MkdirAll(filepath.Join(apps, "Safari.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := openCodeVersionReads.Load()
	if v := OpenCodeDesktopCLIVersion(); v != "" {
		t.Fatalf("no OpenCode installed: version %q", v)
	}
	if n := openCodeVersionReads.Load() - before; n != 0 {
		t.Fatalf("with no OpenCode in the app folder %d version files were tried, want 0", n)
	}

	writeTestFile(t, filepath.Join(apps, "ai.opencode.desktop", "resources", "opencode-cli.version"), "2.4.4", 0o644)
	if v := OpenCodeDesktopCLIVersion(); v != "2.4.4" {
		t.Fatalf("Electron's resources: %q, want 2.4.4", v)
	}
	os.RemoveAll(filepath.Join(apps, "ai.opencode.desktop"))
	writeTestFile(t, filepath.Join(apps, "OpenCode Rune", "opencode-cli.version"), "2.5.0", 0o644)
	if v := OpenCodeDesktopCLIVersion(); v != "2.5.0" {
		t.Fatalf("beside Rune's exe: %q, want 2.5.0", v)
	}
}
