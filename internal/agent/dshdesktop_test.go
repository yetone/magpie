package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// dshDesktopAppPlist is DataElement DSH Desktop's Info.plist (0.12.1:
// appId io.dsh.desktop, productName DSH Desktop).
const dshDesktopAppPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDisplayName</key>
	<string>DSH Desktop</string>
	<key>CFBundleExecutable</key>
	<string>DSH Desktop</string>
	<key>CFBundleIdentifier</key>
	<string>io.dsh.desktop</string>
	<key>CFBundleName</key>
	<string>DSH Desktop</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>0.12.1</string>
</dict>
</plist>
`

func dshDesktopSandbox(t *testing.T) (home, dshDir, harnessDir, apps string) {
	t.Helper()
	home, dshDir, _ = dshRouteHome(t)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("PATH", t.TempDir())
	apps = t.TempDir()
	was := appFolders
	appFolders = func() []string { return []string{apps} }
	t.Cleanup(func() { appFolders = was })
	wasReg := windowsRegisteredApp
	windowsRegisteredApp = func(string) (string, string) { return "", "" }
	t.Cleanup(func() { windowsRegisteredApp = wasReg })
	var ok bool
	harnessDir, ok = dshDesktopHome()
	if !ok {
		t.Fatal("dshDesktopHome returned !ok")
	}
	return home, dshDir, harnessDir, apps
}

func TestDshDesktopWired(t *testing.T) {
	judgeFor(t, "darwin")
	home, dshDir, data, apps := dshDesktopSandbox(t)
	if err := os.RemoveAll(dshDir); err != nil {
		t.Fatal(err)
	}
	file := dshDesktopFile(data)
	env := filepath.Join(data, ".env")
	creds := filepath.Join(data, ".credentials.yaml")

	// Neither bundle installed: neither agent detected.
	if dshDesktop(home).Detected() {
		t.Fatal("detected with no app and no data folder")
	}
	// anywhere-labs's DSH Desktop.app belongs to dsh, NOT dsh-desktop.
	installApp(t, apps, "DSH Desktop.app", strings.Replace(dshDesktopAppPlist, "io.dsh.desktop", "ai.deepseek.dsh.desktop", 1))
	if dshDesktop(home).Detected() {
		t.Fatal("anywhere-labs DSH Desktop.app misdetected as dsh-desktop")
	}
	if !dsh(home).Detected() {
		t.Fatal("anywhere-labs DSH Desktop.app should still be detected as dsh")
	}
	if err := os.RemoveAll(filepath.Join(apps, "DSH Desktop.app")); err != nil {
		t.Fatal(err)
	}

	// DataElement's DSH Desktop.app belongs to dsh-desktop, NOT dsh.
	installApp(t, apps, "DSH Desktop.app", dshDesktopAppPlist)
	a := dshDesktop(home)
	if !a.Detected() || !a.HasApp() || a.AppVersion() != "0.12.1" {
		t.Fatalf("dsh-desktop: detected=%v hasApp=%v version=%q", a.Detected(), a.HasApp(), a.AppVersion())
	}
	if dsh(home).HasApp() {
		t.Fatal("DataElement DSH Desktop.app misdetected as dsh")
	}

	// Pick before first launch writes profile, .credentials.yaml and .env
	// under <userConfigDir>/dsh-desktop/harness with magpie-dsh-desktop key,
	// leaving ~/.dsh untouched.
	if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if got := dsbotRead(file); !strings.Contains(got, "provider: "+dshRoute) || !strings.Contains(got, "apiKeyEnv: "+dshKeyRef) {
		t.Fatalf("patch missing route/start:\n%s", got)
	}
	if got, _ := edit.GetEnvFile(env, dshKeyRef); got != "magpie-dsh-desktop" {
		t.Fatalf("env key = %q, want magpie-dsh-desktop", got)
	}
	if got, _ := edit.GetYAML(creds, "refs."+dshKeyRef); got != "magpie-dsh-desktop" {
		t.Fatalf("creds key = %q, want magpie-dsh-desktop", got)
	}
	if _, err := os.Stat(dshDir); !os.IsNotExist(err) {
		t.Fatalf("~/.dsh created by dsh-desktop wiring: %v", err)
	}
	if d := dshDesktop(home).Check(); d != "" {
		t.Fatalf("Check = %q", d)
	}
	if n := dshDesktop(home).Notice(); !strings.Contains(n, noticeDshDesktopUnopened.String()) {
		t.Fatalf("unopened notice = %q", n)
	}

	// Disconnect before first launch tidies the magpie-created profile & keys.
	if err := dshDesktop(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("unopened profile outlived disconnect: %v", err)
	}
	if _, ok := edit.GetYAML(creds, "refs."+dshKeyRef); ok {
		t.Fatal("creds key outlived disconnect")
	}
	if _, ok := edit.GetEnvFile(env, dshKeyRef); ok {
		t.Fatal("env key outlived disconnect")
	}

	// Once the app boots (package.json exists), notice switches to sessions note
	// and KeepDshWired keeps its routes up to date independently of dsh.
	writeT(t, filepath.Join(data, "profiles", "desktop", "package.json"), `{"dsh":{"profile":{"bundles":["@deepseek-ai/dsh-base"]}}}`)
	if err := dshDesktop(home).Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if n := dshDesktop(home).Notice(); !strings.Contains(n, noticeDshDesktopSessions.String()) || strings.Contains(n, noticeDshDesktopUnopened.String()) {
		t.Fatalf("booted notice = %q", n)
	}
	if err := provider.SetHiddenModels(dshDesktopID, []string{"deepseek/flash"}); err != nil {
		t.Fatal(err)
	}
	if trouble := dshWiredOnce(); trouble != "" {
		t.Fatalf("dshWiredOnce: %s", trouble)
	}
	got := dsbotRead(file)
	if strings.Contains(got, "deepseek/flash") || !strings.Contains(got, "deepseek/pro") {
		t.Fatalf("KeepDshWired did not keep dsh-desktop's own model list:\n%s", got)
	}
}

func TestDshDesktopWindowsAndLinuxDisambiguation(t *testing.T) {
	home, dshDir, _, apps := dshDesktopSandbox(t)
	if err := os.RemoveAll(dshDir); err != nil {
		t.Fatal(err)
	}

	// Windows default install directory: distinguished by resources/dsh-desktop.patch.yml.
	exe := filepath.Join(apps, "DSH Desktop", "DSH Desktop.exe")
	marker := filepath.Join(apps, "DSH Desktop", "resources", "dsh-desktop.patch.yml")
	writeT(t, exe, "MZ")
	if !dsh(home).HasApp() {
		t.Fatal("Windows anywhere-labs DSH Desktop.exe (no marker) not detected as dsh")
	}
	if dshDesktop(home).HasApp() {
		t.Fatal("Windows anywhere-labs DSH Desktop.exe (no marker) misdetected as dsh-desktop")
	}

	writeT(t, marker, "- id: ui-brand-official\n  disabled: true\n")
	if !dshDesktop(home).HasApp() {
		t.Fatal("Windows DataElement DSH Desktop.exe (with marker) not detected as dsh-desktop")
	}
	if dsh(home).HasApp() {
		t.Fatal("Windows DataElement DSH Desktop.exe (with marker) misdetected as dsh")
	}
	if err := os.RemoveAll(filepath.Join(apps, "DSH Desktop")); err != nil {
		t.Fatal(err)
	}

	// Windows custom install directory registered under DataElement's NSIS GUID.
	custom := filepath.Join(t.TempDir(), "custom-dsh")
	writeT(t, filepath.Join(custom, "DSH Desktop.exe"), "MZ")
	windowsRegisteredApp = func(guid string) (string, string) {
		if guid == "63aba052-5613-58ee-9049-667734229a73" {
			return custom, "0.12.1"
		}
		return "", ""
	}
	if !dshDesktop(home).HasApp() || dshDesktop(home).AppVersion() != "0.12.1" {
		t.Fatalf("Windows registered custom dir: hasApp=%v version=%q", dshDesktop(home).HasApp(), dshDesktop(home).AppVersion())
	}
	if dsh(home).HasApp() {
		t.Fatal("Windows registered DataElement GUID misdetected as dsh")
	}
	windowsRegisteredApp = func(string) (string, string) { return "", "" }

	// Linux /opt/DSH Desktop: distinguished by resources/dsh-desktop.patch.yml.
	wasOS := linuxAppOS
	linuxAppOS = "linux"
	t.Cleanup(func() { linuxAppOS = wasOS })
	optDir := proc.SystemDirs("/opt/DSH Desktop")[0]
	writeT(t, filepath.Join(optDir, "dsh-desktop"), "#!/bin/sh\n")
	writeT(t, filepath.Join(optDir, "resources", "app.asar"), "asar")
	if !dsh(home).HasApp() {
		t.Fatal("Linux anywhere-labs /opt/DSH Desktop (no marker) not detected as dsh")
	}
	if dshDesktop(home).HasApp() {
		t.Fatal("Linux anywhere-labs /opt/DSH Desktop (no marker) misdetected as dsh-desktop")
	}

	writeT(t, filepath.Join(optDir, "resources", "dsh-desktop.patch.yml"), "- id: ui-brand-official\n  disabled: true\n")
	if !dshDesktop(home).HasApp() {
		t.Fatal("Linux DataElement /opt/DSH Desktop (with marker) not detected as dsh-desktop")
	}
	if dsh(home).HasApp() {
		t.Fatal("Linux DataElement /opt/DSH Desktop (with marker) misdetected as dsh")
	}
}
