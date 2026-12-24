package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin's package.json says that its provider works in a folder on the
// computer magpie runs on with magpie.providers.<id>.localFolder: true.
// Anything but true says nothing.
func TestLocalFolderFromPackage(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	for _, c := range []struct {
		name, magpie, id string
		want             bool
	}{
		{"true", `{"providers":{"cli":{"localFolder":true}}}`, "cli", true},
		{"true among others", `{"providers":{"api":{"risk":true},"cli":{"risk":"may ban","localFolder":true}}}`, "cli", true},
		{"another provider's", `{"providers":{"cli":{"localFolder":true}}}`, "api", false},
		{"false", `{"providers":{"cli":{"localFolder":false}}}`, "cli", false},
		{"a word", `{"providers":{"cli":{"localFolder":"true"}}}`, "cli", false},
		{"a number", `{"providers":{"cli":{"localFolder":1}}}`, "cli", false},
		{"null", `{"providers":{"cli":{"localFolder":null}}}`, "cli", false},
		{"not said", `{"providers":{"cli":{}}}`, "cli", false},
		{"providers a list", `{"providers":["cli"]}`, "cli", false},
		{"no magpie block", ``, "cli", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			pkg := `{"name":"fixture","version":"1.0.0"` + map[bool]string{true: `,"magpie":` + c.magpie, false: ""}[c.magpie != ""] + `}`
			writePackage(t, dir, pkg)
			if got := LocalFolder(dir, c.id); got != c.want {
				t.Fatalf("%s gave %v, want %v", pkg, got, c.want)
			}
		})
	}

	// a plugin that is one file, as a path: its folder's package.json
	t.Run("one file", func(t *testing.T) {
		dir := t.TempDir()
		writePackage(t, dir, `{"magpie":{"providers":{"cli":{"localFolder":true}}}}`)
		file := filepath.Join(dir, "index.js")
		if err := os.WriteFile(file, []byte("export default {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if !LocalFolder(file, "cli") {
			t.Fatal("a one-file plugin's own package.json was not read")
		}
	})

	t.Run("no package.json", func(t *testing.T) {
		if LocalFolder(t.TempDir(), "cli") {
			t.Fatal("a folder with no package.json works in a folder here")
		}
	})
}

// A published plugin worksHere names needs no mark: it is told by its
// package's own name, for every provider it brings.
func TestLocalFolderKnownPackage(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	was := worksHere
	worksHere = map[string]bool{"@someone/opencode-cli-auth": true}
	t.Cleanup(func() { worksHere = was })
	for name, want := range map[string]bool{
		"@someone/opencode-cli-auth":  true,
		"@someone/opencode-cli-auth2": false,
		"opencode-cli-auth":           false,
	} {
		dir := t.TempDir()
		writePackage(t, dir, `{"name":"`+name+`","version":"1.0.0"}`)
		if got := LocalFolder(dir, "cli"); got != want {
			t.Errorf("%s gave %v, want %v", name, got, want)
		}
	}
}

// A package.json that can't be read now says what it said when it was
// last read: npm is putting a new version in its place.
func TestLocalFolderKeptThroughAHalfWrittenPackage(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	dir := t.TempDir()
	writePackage(t, dir, `{"magpie":{"providers":{"cli":{"localFolder":true}}}}`)
	if !LocalFolder(dir, "cli") {
		t.Fatal("the mark was not read")
	}
	writePackage(t, dir, `{"magpie":{"providers":{"cl`)
	if !LocalFolder(dir, "cli") {
		t.Error("a half-written package.json took the mark away")
	}
	writePackage(t, dir, `{"magpie":{"providers":{"cli":{}}}}`)
	if LocalFolder(dir, "cli") {
		t.Error("the mark stayed after the package stopped saying it")
	}
}

func writePackage(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
}
