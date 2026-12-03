package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

// A plugin of the user's own has the version its package.json says, for
// its row and its page (L_8ang on X: neither showed one): a folder's, and
// a file's in a folder with one, as Version and PackageName read it. A
// version that isn't one short line is none.
func TestInstalledFolderVersion(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("retry/package.json", `{"name":"magpie-retry","version":"0.3.1","main":"index.js"}`)
	write("retry/index.js", "export default {}")
	write("odd/package.json", "{\"version\":\"1.0.0\\n\\u001b[2J\"}")
	write("none/package.json", `{"name":"x"}`)
	file := write("one/plugin.js", "export default {}")
	write("one/package.json", `{"version":"9.9.9"}`)
	for spec, want := range map[string]string{
		filepath.Join(dir, "retry"):             "0.3.1",
		"file://" + filepath.Join(dir, "retry"): "0.3.1",
		filepath.Join(dir, "odd"):               "",
		filepath.Join(dir, "none"):              "",
		filepath.Join(dir, "gone"):              "",
		file:                                    "9.9.9",
	} {
		if got := Installed(spec); got != want {
			t.Errorf("Installed(%q) = %q, want %q", spec, got, want)
		}
	}
}
