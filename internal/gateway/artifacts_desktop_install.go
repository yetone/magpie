package gateway

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// DesktopInstallRecord persists OS standalone app installation metadata at
// <artifactDir>/<id>/desktop_install.json so install.state() survives restarts
// and uninstall() removes the OS shortcut cleanly.
type DesktopInstallRecord struct {
	Installed   bool      `json:"installed"`
	OS          string    `json:"os"`
	EntryPath   string    `json:"entryPath"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	InstalledAt time.Time `json:"installedAt"`
}

// desktopInstallBaseDir overrides the OS shortcut root in tests (nil uses the
// user-space OS directory, or <artifactDir>/<id>/os-install during go test so
// tests never touch ~/Applications, ~/.local/share/applications, or Start Menu).
var desktopInstallBaseDir func(goos string) string

func desktopInstallMetaPath(artID string) string {
	return filepath.Join(artifact.Dir(), artID, "desktop_install.json")
}

func readDesktopInstallRecord(artID string) (*DesktopInstallRecord, bool) {
	b, err := os.ReadFile(desktopInstallMetaPath(artID))
	if err != nil {
		return nil, false
	}
	var rec DesktopInstallRecord
	if err := json.Unmarshal(b, &rec); err != nil || !rec.Installed {
		return nil, false
	}
	return &rec, true
}

func safeInstallAppName(title, artID string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == ' ':
			b.WriteRune(r)
		}
		if b.Len() >= 48 {
			break
		}
	}
	name := strings.TrimSpace(b.String())
	if name == "" {
		name = "Magpie App"
	}
	short := artID
	if len(short) > 6 {
		short = short[:6]
	}
	return fmt.Sprintf("%s (%s)", name, short)
}

func resolveDesktopInstallRoot(goos, artID string) (string, error) {
	if desktopInstallBaseDir != nil {
		return desktopInstallBaseDir(goos), nil
	}
	if testing.Testing() {
		return filepath.Join(artifact.Dir(), artID, "os-install"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot locate home directory: %w", err)
	}
	switch goos {
	case "darwin":
		return filepath.Join(home, "Applications", "Magpie Apps"), nil
	case "linux":
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Join(xdg, "applications"), nil
		}
		return filepath.Join(home, ".local", "share", "applications"), nil
	case "windows":
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Magpie Apps"), nil
		}
		return filepath.Join(home, "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs", "Magpie Apps"), nil
	default:
		return filepath.Join(artifact.Dir(), artID, "os-install"), nil
	}
}

func validInstallLaunchURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid artifact launch URL")
	}
	s := u.String()
	if strings.ContainsAny(s, "\r\n'\"\\`$;|&<>") {
		return "", fmt.Errorf("unsafe characters in artifact launch URL")
	}
	return s, nil
}

// installDesktopOSShortcut creates a real user-space OS app launcher for artID
// on goos ("darwin", "linux", "windows") and persists desktop_install.json.
func installDesktopOSShortcut(goos, artID, title, rawURL string) (*DesktopInstallRecord, error) {
	launchURL, err := validInstallLaunchURL(rawURL)
	if err != nil {
		return nil, err
	}
	root, err := resolveDesktopInstallRoot(goos, artID)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	appName := safeInstallAppName(title, artID)
	var entryPath string

	switch goos {
	case "darwin":
		bundleDir := filepath.Join(root, appName+".app")
		contentsDir := filepath.Join(bundleDir, "Contents")
		macOSDir := filepath.Join(contentsDir, "MacOS")
		if err := os.MkdirAll(macOSDir, 0o755); err != nil {
			return nil, err
		}
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key><string>en</string>
  <key>CFBundleExecutable</key><string>launch</string>
  <key>CFBundleIdentifier</key><string>ai.usemagpie.artifact.%s</string>
  <key>CFBundleName</key><string>%s</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>1.0</string>
</dict>
</plist>
`, html.EscapeString(artID), html.EscapeString(strings.TrimSpace(title)))
		if err := os.WriteFile(filepath.Join(contentsDir, "Info.plist"), []byte(plist), 0o644); err != nil {
			return nil, err
		}
		script := fmt.Sprintf("#!/bin/sh\nexec /usr/bin/open '%s'\n", launchURL)
		if err := os.WriteFile(filepath.Join(macOSDir, "launch"), []byte(script), 0o755); err != nil {
			return nil, err
		}
		entryPath = bundleDir

	case "linux":
		desktopFile := filepath.Join(root, "magpie-artifact-"+artID+".desktop")
		cleanTitle := strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(title))
		if cleanTitle == "" {
			cleanTitle = appName
		}
		body := fmt.Sprintf("[Desktop Entry]\nType=Application\nVersion=1.0\nName=%s\nExec=xdg-open %s\nTerminal=false\nCategories=Utility;\nStartupNotify=true\n", cleanTitle, launchURL)
		if err := os.WriteFile(desktopFile, []byte(body), 0o644); err != nil {
			return nil, err
		}
		entryPath = desktopFile

	case "windows":
		urlFile := filepath.Join(root, appName+".url")
		body := fmt.Sprintf("[InternetShortcut]\r\nURL=%s\r\n", launchURL)
		if err := os.WriteFile(urlFile, []byte(body), 0o644); err != nil {
			return nil, err
		}
		entryPath = urlFile

	default:
		entryPath = filepath.Join(root, "magpie-artifact-"+artID+".url")
		if err := os.WriteFile(entryPath, []byte(launchURL+"\n"), 0o644); err != nil {
			return nil, err
		}
	}

	rec := &DesktopInstallRecord{
		Installed:   true,
		OS:          goos,
		EntryPath:   entryPath,
		Title:       title,
		URL:         launchURL,
		InstalledAt: time.Now().UTC(),
	}
	metaBytes, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(desktopInstallMetaPath(artID)), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(desktopInstallMetaPath(artID), metaBytes, 0o600); err != nil {
		return nil, err
	}
	return rec, nil
}

// removeDesktopEntry takes away a page's launcher at path, when it is inside
// the artifact install root.
func removeDesktopEntry(goos, artID, path string) {
	if path == "" {
		return
	}
	if root, err := resolveDesktopInstallRoot(goos, artID); err == nil {
		rel, rerr := filepath.Rel(root, path)
		if rerr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			_ = os.RemoveAll(path)
		}
	}
}

func uninstallDesktopOSShortcut(artID string) error {
	rec, ok := readDesktopInstallRecord(artID)
	if ok {
		removeDesktopEntry(rec.OS, artID, rec.EntryPath)
	}
	if err := os.Remove(desktopInstallMetaPath(artID)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func currentDesktopInstallOS() string { return runtime.GOOS }
