//go:build windows

package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// Cursor Private Inference's Windows installer registers it in the list of
// installed programs, in the folder the user picked. 3.33.38's names its
// entry "Grok Build Private Inference (User)" (#9776), which the detection
// missed; an unrelated program's entry isn't taken for it.
func TestCursorLocalInstallsNames(t *testing.T) {
	apps := t.TempDir() // the apps folders, with nothing in them
	at := filepath.Join(t.TempDir(), "Grok Build Private Inference")
	res := filepath.Join(at, "resources", "app")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(res, "product.json"), []byte(`{"nameShort":"Cursor Private Inference","applicationName":"cursor"}`), 0o644)
	os.WriteFile(filepath.Join(at, "Cursor.exe"), nil, 0o755)
	// an unrelated program's folder, which isn't the build
	other := filepath.Join(t.TempDir(), "grok-build")

	was := windowsPrograms
	t.Cleanup(func() { windowsPrograms = was })
	registered := []winProgram{
		{Name: "Grok Build Private Inference (User)", Location: at}, // 3.33.38's
		{Name: "Cursor Private Inference (User)", Location: at},     // before it
		{Name: "Grok Build", Location: other},
		{Name: "Grok Build Private Inference Helper", Location: other},
		{Name: "Not Cursor Private Inference", Location: other},
	}
	windowsPrograms = func() []winProgram { return registered }

	// the renamed entry is read, and the unrelated ones aren't
	dirs := cursorLocalInstalls()
	if len(dirs) != 2 || dirs[0] != at || dirs[1] != at {
		t.Fatalf("cursorLocalInstalls() = %q, want %q twice", dirs, at)
	}
	// a version the entry names beside it, and an install for all users,
	// are the build's too; Grok Build's own entry, and a name that goes on
	// in words, aren't
	for _, c := range []struct {
		name string
		want bool
	}{
		{"Cursor Private Inference 3.24.9", true},
		{"Grok Build Private Inference 3.33.38", true},
		{"Grok Build Private Inference", true},
		{"grok build private inference (user)", true},
		{"Cursor Private Inference (User) 3.24.9", true}, // the old prefix took it
		{"Grok Build Private Inference (User) 3.33.38", true},
		{"Grok Build Private Inference (User) Helper", false},
		{"Grok Build", false},
		{"Grok Build Private Inference Helper", false},
		{"Not Cursor Private Inference", false},
		{"Cursor", false},
	} {
		windowsPrograms = func() []winProgram { return []winProgram{{Name: c.name, Location: at}} }
		if got := len(cursorLocalInstalls()) == 1; got != c.want {
			t.Errorf("%q taken for it: %v, want %v", c.name, got, c.want)
		}
	}
	windowsPrograms = func() []winProgram { return registered }

	// 3.33.38's install alone, outside the apps folders: found
	if got := findCursorLocal([]string{apps}); got != "" {
		t.Fatalf("found %q with nothing in the apps folders", got)
	}
	if got := findCursorLocal([]string{apps}, dirs...); got != filepath.Join(at, "Cursor.exe") {
		t.Fatalf("the renamed entry: found %q, want %q", got, filepath.Join(at, "Cursor.exe"))
	}

	// the unrelated program alone: not found
	windowsPrograms = func() []winProgram {
		return []winProgram{{Name: "Grok Build", Location: other}, {Name: "Not Cursor Private Inference", Location: other}}
	}
	if dirs := cursorLocalInstalls(); len(dirs) != 0 {
		t.Fatalf("an unrelated program taken for it: %q", dirs)
	}
	if got := findCursorLocal([]string{apps}, cursorLocalInstalls()...); got != "" {
		t.Fatalf("an unrelated program found as it: %q", got)
	}
}
