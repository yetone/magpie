package library

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestHooksDshEditedMarkedInsertStaysTheUsers(t *testing.T) {
	for _, layout := range []string{"marked", "reformatted"} {
		for _, change := range []string{"path", "setting", "sibling", "package"} {
			t.Run(layout+"/"+change, func(t *testing.T) {
				dir := t.TempDir()
				file := filepath.Join(dir, "magpie-hooks.json")
				patch := filepath.Join(dir, "cordis.patch.yml")
				row := "- insert: # magpie\n    - id: magpie-hooks\n      name: " + dshScalar(dshHooksPkg) + "\n      config:\n        configPath: " + dshScalar(file) + "\n"
				switch change {
				case "path":
					row = strings.Replace(row, dshScalar(file), dshScalar(filepath.Join(dir, "own.json")), 1)
				case "setting":
					row += "        ownSetting: true\n"
				case "sibling":
					row += "    - id: own-plugin\n      name: other-plugin\n"
				case "package":
					row = strings.Replace(row, dshHooksPkg, "my-hooks-plugin", 1)
				}
				if layout == "reformatted" {
					row = strings.Replace(row, "- insert: # magpie\n", "- insert:\n    # magpie\n", 1)
				}
				write(t, patch, row)
				kept := 0
				keep := func(string) error { kept++; return nil }
				_ = dshPutHooksRow(patch, file, keep)
				if err := dshDelHooksRow(patch, file, keep); err != nil {
					t.Fatal(err)
				}
				if got := read(t, patch); got != row || kept != 0 {
					t.Fatalf("a user-edited insert was rewritten or removed, backups %d:\n%s", kept, got)
				}
			})
		}
	}
}

// A row magpie marked that loads a magpie-hooks.json in another folder is
// magpie's from an older DSH_HOME: the next sync points it at this one, in
// either layout, and removing the hooks takes it out. Unmarked, the same
// row is the user's.
func TestHooksDshMarkedRowFromAnotherHomeIsMagpies(t *testing.T) {
	for _, layout := range []string{"marked", "reformatted", "unmarked"} {
		t.Run(layout, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "home", "magpie-hooks.json")
			old := filepath.Join(dir, "old-home", "magpie-hooks.json")
			patch := filepath.Join(dir, "cordis.patch.yml")
			row := "- insert: # magpie\n    - id: magpie-hooks\n      name: " + dshScalar(dshHooksPkg) + "\n      config:\n        configPath: " + dshScalar(old) + "\n"
			switch layout {
			case "reformatted":
				row = strings.Replace(row, "- insert: # magpie\n", "- insert:\n    # magpie\n", 1)
			case "unmarked":
				row = strings.Replace(row, "- insert: # magpie\n", "- insert:\n", 1)
			}
			write(t, patch, row)
			kept := 0
			keep := func(string) error { kept++; return nil }
			err := dshPutHooksRow(patch, file, keep)
			if layout == "unmarked" {
				if err == nil || read(t, patch) != row || kept != 0 {
					t.Fatalf("the user's row was taken (err %v, backups %d):\n%s", err, kept, read(t, patch))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := read(t, patch)
			if strings.Contains(got, dshScalar(old)) || !strings.Contains(got, "configPath: "+dshScalar(file)) || strings.Count(got, "id: magpie-hooks") != 1 {
				t.Fatalf("the older home's row wasn't pointed here:\n%s", got)
			}
			if err := dshDelHooksRow(patch, file, keep); err != nil {
				t.Fatal(err)
			}
			if got := read(t, patch); strings.Contains(got, "magpie-hooks") {
				t.Fatalf("removing the hooks left magpie's row:\n%s", got)
			}
		})
	}
}
