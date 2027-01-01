package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// codexAppCLI is the codex the Codex desktop app carries for itself, "" when
// there is none: what a computer with the app and no codex CLI resumes a
// session with (sessions.CodexApp, #11950).
//
//   - Windows: the copy the Store app makes and runs in
//     %LOCALAPPDATA%\OpenAI\Codex\bin\<hash>\codex.exe, the newest when an
//     update left an older one. The package's own under WindowsApps can't be
//     started from a terminal.
//   - macOS: Contents/Resources/codex-cli/bin/codex of the app's bundle.
//   - Linux: resources/codex of the official package.
func codexAppCLI() string {
	app := desktopApps["codex"]
	switch runtime.GOOS {
	case "windows":
		return codexAppCopy(os.Getenv("LOCALAPPDATA"))
	case "darwin":
		for _, bundle := range macBundles(app) {
			if bin := codexInBundle(bundle); bin != "" {
				return bin
			}
		}
	case "linux":
		if dir := app.linuxDir(); dir != "" {
			if bin := filepath.Join(dir, "resources", "codex"); isFile(bin) {
				return bin
			}
		}
	}
	return ""
}

// codexInBundle is the codex a Mac Codex app's bundle ships, "" for a bundle
// without one.
func codexInBundle(bundle string) string {
	if bin := filepath.Join(bundle, "Contents", "Resources", "codex-cli", "bin", "codex"); isFile(bin) {
		return bin
	}
	return ""
}

// codexAppCopy is the newest codex.exe of OpenAI\Codex\bin\<hash> in local,
// Windows' %LOCALAPPDATA%.
func codexAppCopy(local string) string {
	if local == "" {
		return ""
	}
	dir := filepath.Join(local, "OpenAI", "Codex", "bin")
	kept, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var newest string
	var at time.Time
	for _, e := range kept {
		bin := filepath.Join(dir, e.Name(), "codex.exe")
		st, err := os.Stat(bin)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if newest == "" || st.ModTime().After(at) {
			newest, at = bin, st.ModTime()
		}
	}
	return newest
}
