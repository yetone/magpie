package agent

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

// Discovery asks for a Mac's app folders dozens of times each time the
// agents are listed: the same home's are given without being made again,
// another home gives its own, and an append to them never writes into the
// ones kept.
func TestMacAppFoldersKeptForTheirHome(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	want := func(home string) []string {
		return append(proc.SystemDirs("/Applications"), filepath.Join(home, "Applications"))
	}
	if got := macAppFolders(a); !slices.Equal(got, want(a)) {
		t.Fatal(got)
	}
	if !raceOn {
		if n := testenv.AllocsPerRun(100, func() { _ = macAppFolders(a) }); n != 0 {
			t.Fatalf("the folders made again for the same home: %v allocations a call", n)
		}
	}
	_ = append(macAppFolders(a), "/elsewhere")
	if got := macAppFolders(a); !slices.Equal(got, want(a)) {
		t.Fatalf("an append wrote into the kept folders: %v", got)
	}
	if got := macAppFolders(b); !slices.Equal(got, want(b)) {
		t.Fatal(got)
	}
	if got := macAppFolders(a); !slices.Equal(got, want(a)) {
		t.Fatal(got)
	}
}
