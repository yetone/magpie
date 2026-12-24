package gateway

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestPhase21DesktopOSInstallerDarwinLinuxWindowsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	origDir := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() {
		artifact.CloseDBs()
		artifact.Dir = origDir
	})

	installRoot := t.TempDir()
	origBase := desktopInstallBaseDir
	desktopInstallBaseDir = func(goos string) string { return filepath.Join(installRoot, goos) }
	t.Cleanup(func() { desktopInstallBaseDir = origBase })

	a, err := artifact.PublishPage(artifact.Publish{
		Title:        "Calc Studio",
		Page:         []byte("<p>calc</p>"),
		Capabilities: artifact.Capabilities{"desktop": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Validate URL injection rejection.
	if _, err := installDesktopOSShortcut("darwin", a.ID, "Calc", "http://127.0.0.1:8080/a/x/';rm -rf /"); err == nil {
		t.Fatal("expected unsafe shell metacharacters in launch URL to be rejected")
	}

	// 2. macOS .app bundle creation.
	recMac, err := installDesktopOSShortcut("darwin", a.ID, "Calc Studio", "http://127.0.0.1:8080/a/"+a.ID+"/")
	if err != nil {
		t.Fatalf("darwin install: %v", err)
	}
	if !strings.HasSuffix(recMac.EntryPath, ".app") {
		t.Fatalf("expected .app path, got %s", recMac.EntryPath)
	}
	plistBytes, err := os.ReadFile(filepath.Join(recMac.EntryPath, "Contents", "Info.plist"))
	if err != nil || !strings.Contains(string(plistBytes), "ai.usemagpie.artifact."+a.ID) {
		t.Fatalf("missing/invalid Info.plist: %v %s", err, string(plistBytes))
	}
	launchBytes, err := os.ReadFile(filepath.Join(recMac.EntryPath, "Contents", "MacOS", "launch"))
	if err != nil || !strings.Contains(string(launchBytes), "/usr/bin/open 'http://127.0.0.1:8080/a/"+a.ID+"/'") {
		t.Fatalf("missing/invalid macOS launch script: %v %s", err, string(launchBytes))
	}

	// 3. Linux .desktop creation.
	recLin, err := installDesktopOSShortcut("linux", a.ID, "Calc Studio", "http://127.0.0.1:8080/a/"+a.ID+"/")
	if err != nil {
		t.Fatalf("linux install: %v", err)
	}
	deskBytes, err := os.ReadFile(recLin.EntryPath)
	if err != nil || !strings.Contains(string(deskBytes), "[Desktop Entry]") || !strings.Contains(string(deskBytes), "Exec=xdg-open http://127.0.0.1:8080/a/"+a.ID+"/") {
		t.Fatalf("invalid .desktop file: %v %s", err, string(deskBytes))
	}

	// 4. Windows .url creation.
	recWin, err := installDesktopOSShortcut("windows", a.ID, "Calc Studio", "http://127.0.0.1:8080/a/"+a.ID+"/")
	if err != nil {
		t.Fatalf("windows install: %v", err)
	}
	urlBytes, err := os.ReadFile(recWin.EntryPath)
	if err != nil || !strings.Contains(string(urlBytes), "[InternetShortcut]\r\nURL=http://127.0.0.1:8080/a/"+a.ID+"/") {
		t.Fatalf("invalid .url file: %v %s", err, string(urlBytes))
	}

	// 5. End-to-end RPC persistence across simulated restart + uninstall cleanup.
	stok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	rrReq := postLocalJSON(t, h, "/a/"+a.ID+"/_api/desktop", map[string]any{"t": stok, "module": "install", "method": "request"})
	if rrReq.Code != http.StatusOK || !strings.Contains(rrReq.Body.String(), `"installed"`) {
		t.Fatalf("install.request failed: %d %s", rrReq.Code, rrReq.Body.String())
	}
	rec, ok := readDesktopInstallRecord(a.ID)
	if !ok {
		t.Fatal("expected desktop_install.json persisted")
	}
	if _, err := os.Stat(rec.EntryPath); err != nil {
		t.Fatalf("expected OS shortcut entry at %s: %v", rec.EntryPath, err)
	}

	// Clear in-memory desktopState to simulate Magpie restart -> install.state must STILL report "installed"!
	desktopStatesMu.Lock()
	delete(desktopStates, a.ID)
	desktopStatesMu.Unlock()

	rrState := postLocalJSON(t, h, "/a/"+a.ID+"/_api/desktop", map[string]any{"t": stok, "module": "install", "method": "state"})
	if rrState.Code != http.StatusOK || !strings.Contains(rrState.Body.String(), `"installed"`) {
		t.Fatalf("install.state after restart should persist installed, got %d %s", rrState.Code, rrState.Body.String())
	}

	// Uninstall removes both OS shortcut and persisted JSON.
	rrUn := postLocalJSON(t, h, "/a/"+a.ID+"/_api/desktop", map[string]any{"t": stok, "module": "install", "method": "uninstall"})
	if rrUn.Code != http.StatusOK || !strings.Contains(rrUn.Body.String(), `"available"`) {
		t.Fatalf("install.uninstall failed: %d %s", rrUn.Code, rrUn.Body.String())
	}
	if _, err := os.Stat(rec.EntryPath); !os.IsNotExist(err) {
		t.Fatalf("expected OS shortcut removed on uninstall, stat err=%v", err)
	}
	if _, ok := readDesktopInstallRecord(a.ID); ok {
		t.Fatal("expected desktop_install.json removed on uninstall")
	}
}
