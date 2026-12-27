package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/testenv"
)

// A Pi's models.json has the keys of its providers: the copy magpie keeps
// of it, and one magpie makes, are the user's alone, on another drive too.
func TestPiRoamFilesAreTheUsersAlone(t *testing.T) {
	piRoamSandbox(t, nil)
	drive := testenv.OtherDrive(t)
	theirs := piRoamPi{"work", filepath.Join(drive, "work", "models.json")}
	if err := os.Mkdir(filepath.Dir(theirs.path), 0o755); err != nil {
		t.Fatal(err)
	}
	const was = `{"providers": {"mine": {"apiKey": "sk-theirs"}}}`
	if err := edit.WritePrivate(theirs.path, []byte(was)); err != nil {
		t.Fatal(err)
	}
	if made, err := theirs.put(); err != nil || made {
		t.Fatalf("put: %v %v", made, err)
	}
	if got := readFile(theirs.copied()); got != was {
		t.Fatalf("copied: %q", got)
	}
	testenv.OnlyMine(t, theirs.path, theirs.copied())

	fresh := piRoamPi{"default", filepath.Join(drive, "default", "models.json")}
	if made, err := fresh.put(); err != nil || !made {
		t.Fatalf("put: %v %v", made, err)
	}
	testenv.OnlyMine(t, fresh.path)
}
