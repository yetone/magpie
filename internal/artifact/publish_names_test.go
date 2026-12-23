package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A version's files are links to the ones before, so where names differing
// only by case are one file, a publish under the other name is refused: it
// would write over every version that has the file.
func TestPublishKeepsOldVersionsBytes(t *testing.T) {
	sandbox(t)
	probe := t.TempDir()
	if err := os.WriteFile(filepath.Join(probe, "a"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(probe, "A"))
	folds := err == nil
	src := filepath.Join(probe, "src")
	if err := os.WriteFile(src, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]Publish{
		"a file":          {Files: map[string][]byte{"DATA.json": []byte("new")}},
		"the page":        {Files: map[string][]byte{"INDEX.html": []byte("new")}},
		"a file by path":  {From: map[string]string{"Data.json": src}},
		"with a new page": {Page: []byte("<p>2"), Files: map[string][]byte{"Index.HTML": []byte("new")}},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := PublishPage(Publish{Title: "T", Page: []byte("<p>1"), Files: map[string][]byte{"data.json": []byte("old")}})
			if err != nil {
				t.Fatal(err)
			}
			p.ID = a.ID
			_, err = PublishPage(p)
			if folds && !errors.Is(err, ErrInvalid) || !folds && err != nil {
				t.Errorf("the publish: %v (names fold: %v)", err, folds)
			}
			for f, want := range map[string]string{Page: "<p>1", "data.json": "old"} {
				where, _, err := File(a.ID, 1, f)
				if err != nil {
					t.Fatal(err)
				}
				if got, _ := os.ReadFile(where); string(got) != want {
					t.Errorf("version 1's %s now reads %q", f, got)
				}
			}
		})
	}
}
