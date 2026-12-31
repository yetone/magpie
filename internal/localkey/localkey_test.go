package localkey

import (
	"os"
	"path/filepath"
	"testing"
)

// Only a file that holds a key of magpie's gives one: what else is in its
// place is no key, and never sent.
func TestRead(t *testing.T) {
	dir := t.TempDir()
	path := File(dir)
	if filepath.Dir(path) != dir {
		t.Fatalf("%s isn't in %s", path, dir)
	}
	if got, err := Read(path); got != "" || err != nil {
		t.Errorf("no file: %q, %v", got, err)
	}
	if got, err := Read(dir); got != "" || err == nil {
		t.Errorf("one it can't read: %q, %v", got, err)
	}
	key := Prefix + "0123456789abcdef0123456789abcdef"
	for text, want := range map[string]string{
		key:                       key,
		key + "\n":                key,
		"":                        "",
		"sk-other\n":              "",
		"sk-" + key[len(Prefix):]: "",
		Prefix:                    "",
		Prefix + "0123":           "",
		"magpie local":            "",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := Read(path); got != want || err != nil {
			t.Errorf("%q gives %q, %v, want %q", text, got, err, want)
		}
	}
}
