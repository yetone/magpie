package shortcut

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// A shortcut is made, left be while it opens this exe, and pointed at the
// exe again once that was moved.
func TestWrite(t *testing.T) {
	dir := t.TempDir()
	lnk := filepath.Join(dir, Name+".lnk")
	exe := filepath.Join(dir, "a", "magpie.exe")
	moved := filepath.Join(dir, "b", "magpie.exe")
	for _, f := range []string{exe, moved} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("MZ"), 0o755)
	}
	for i, c := range []struct {
		exe     string
		written bool
	}{{exe, true}, {exe, false}, {moved, true}, {moved, false}} {
		written, err := write(lnk, c.exe)
		if err != nil {
			t.Fatal(i, err)
		}
		if written != c.written {
			t.Fatalf("%d: written = %v, want %v", i, written, c.written)
		}
	}
	if _, err := os.Stat(lnk); err != nil {
		t.Fatal("no shortcut:", err)
	}
}

// magpie is in Installed apps (Jevik_AI on X deleted it by hand, which
// runs no code, and Codex kept pointing at a gateway that was gone): the
// entry opens this exe's Uninstall, follows an exe that moved, goes with
// Remove, and one another magpie's exe still holds stays.
func TestInstalledAppsEntry(t *testing.T) {
	read := testKeys(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "a", "magpie.exe")
	other := filepath.Join(dir, "b", "magpie.exe")
	for _, f := range []string{exe, other} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("MZ"), 0o755)
	}
	// written where every installed start writes App Paths
	registerAppPath(exe)
	if got := read("UninstallString"); got != UninstallCommand(exe) {
		t.Fatalf("UninstallString = %q", got)
	}
	if read("DisplayName") != Name || read("InstallLocation") != filepath.Dir(exe) || read("DisplayIcon") != exe+",0" || read("Publisher") != Publisher {
		t.Fatalf("entry: %q %q %q %q", read("DisplayName"), read("InstallLocation"), read("DisplayIcon"), read("Publisher"))
	}
	// another magpie, still there, keeps its entry
	if err := unregisterAppPath(other); err != nil {
		t.Fatal(err)
	}
	if read("UninstallString") == "" {
		t.Fatal("removed another magpie's entry")
	}
	if err := unregisterAppPath(exe); err != nil {
		t.Fatal(err)
	}
	if read("UninstallString") != "" {
		t.Fatal("the entry stayed after Remove")
	}
	// one whose exe is gone goes with any magpie's uninstall
	registerUninstall(other)
	os.Remove(other)
	if err := unregisterUninstall(exe); err != nil {
		t.Fatal(err)
	}
	if read("UninstallString") != "" {
		t.Fatal("an entry for an exe that is gone stayed")
	}
}

// testKeys points the entries, under both names, and App Paths at keys of
// the test's own, and gives a reader of a value of the entry.
func testKeys(t *testing.T) (read func(name string) string) {
	t.Helper()
	root := `Software\magpie-test\` + t.Name()
	was, wasLegacy, wasApp := uninstallKey, legacyUninstallKey, appPath
	uninstallKey = root + `\Uninstall\` + ProductCode
	legacyUninstallKey = root + `\Uninstall\` + LegacyProductCode
	appPath = root + `\App Paths\magpie.exe`
	t.Cleanup(func() {
		for _, k := range []string{uninstallKey, legacyUninstallKey, appPath, root + `\Uninstall`, root + `\App Paths`, root} {
			registry.DeleteKey(registry.CURRENT_USER, k)
		}
		uninstallKey, legacyUninstallKey, appPath = was, wasLegacy, wasApp
	})
	return func(name string) string { return value(uninstallKey, name) }
}

func value(key, name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}

func setValues(t *testing.T, key string, values map[string]string) {
	t.Helper()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	for n, v := range values {
		if err := k.SetStringValue(n, v); err != nil {
			t.Fatal(err)
		}
	}
}

func keyExists(key string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// magpie's entry moves off the name "magpie", which winget took for
// newdee.Magpie, an unrelated app whose installer writes that same key
// (liushiqi on X: `winget upgrade` installed it beside magpie). The
// entry an older magpie wrote there goes at the next start, the one
// that app's installer and then magpie both wrote into goes too (its
// uninstall is magpie's), and that app's own entry stays, through a
// start and magpie's uninstall alike.
func TestInstalledAppsEntryMovesOffTheSharedName(t *testing.T) {
	read := testKeys(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "a", "magpie.exe")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, []byte("MZ"), 0o755)
	// as an older magpie wrote it
	old := map[string]string{
		"DisplayName": Name, "DisplayIcon": exe + ",0", "Publisher": Name,
		"InstallLocation": filepath.Dir(exe), "UninstallString": UninstallCommand(exe),
		"URLInfoAbout": "https://usemagpie.ai",
	}
	setValues(t, legacyUninstallKey, old)
	registerAppPath(exe)
	if keyExists(legacyUninstallKey) {
		t.Fatal("the entry under the old name stayed beside the new one")
	}
	if read("UninstallString") != UninstallCommand(exe) || read("Publisher") != Publisher {
		t.Fatalf("new entry: %q %q", read("UninstallString"), read("Publisher"))
	}

	// newdee.Magpie's installer wrote over the old entry, and magpie
	// wrote over that at its next start
	both := map[string]string{"DisplayVersion": "0.6.12", "MainBinaryName": "magpie.exe"}
	for n, v := range old {
		both[n] = v
	}
	setValues(t, legacyUninstallKey, both)
	registerAppPath(exe)
	if keyExists(legacyUninstallKey) {
		t.Fatal("the entry holding magpie's uninstall stayed under the old name")
	}

	// that app's own entry, as its NSIS installer writes it
	theirs := filepath.Join(dir, "Local", "magpie")
	os.MkdirAll(theirs, 0o755)
	os.WriteFile(filepath.Join(theirs, "magpie.exe"), []byte("MZ"), 0o755)
	setValues(t, legacyUninstallKey, map[string]string{
		"DisplayName": "magpie", "DisplayIcon": `"` + filepath.Join(theirs, "magpie.exe") + `"`,
		"DisplayVersion": "0.6.12", "Publisher": "dfine", "InstallLocation": `"` + theirs + `"`,
		"UninstallString": `"` + filepath.Join(theirs, "uninstall.exe") + `"`,
	})
	registerAppPath(exe)
	if value(legacyUninstallKey, "Publisher") != "dfine" || value(legacyUninstallKey, "DisplayIcon") == exe+",0" {
		t.Fatal("magpie wrote over another app's entry")
	}
	// what Remove does past the Start menu shortcut
	if err := unregisterAppPath(exe); err != nil {
		t.Fatal(err)
	}
	if value(legacyUninstallKey, "Publisher") != "dfine" {
		t.Fatal("magpie's uninstall took another app's entry")
	}
	if keyExists(uninstallKey) {
		t.Fatal("magpie's entry stayed after its uninstall")
	}

	// an older magpie's entry goes with magpie's uninstall too
	registry.DeleteKey(registry.CURRENT_USER, legacyUninstallKey)
	registerAppPath(exe)
	setValues(t, legacyUninstallKey, old)
	if err := unregisterAppPath(exe); err != nil {
		t.Fatal(err)
	}
	if keyExists(legacyUninstallKey) || keyExists(uninstallKey) {
		t.Fatal("an entry stayed after magpie's uninstall")
	}
}
