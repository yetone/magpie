package usage

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Another computer's session titles are kept beside its days, read by the
// key its calls name the session with, and gone when it shares them no more.
func TestSharedTitles(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", h+"/.config")
	const id = "0123456789abcdef"
	if SharedTitlesOf(id) != nil || len(SharedTitlesKept()) != 0 {
		t.Fatal("titles of a computer that shares none")
	}
	if err := KeepSharedTitles(SharedTitles{Computer: id, Titles: map[string]string{
		"claude:a": "tidy up", "claude:b": "two\nlines\x1b[31m", "claude:c": strings.Repeat("字", 4000), "claude:d": "  "}}); err != nil {
		t.Fatal(err)
	}
	ts := SharedTitlesOf(id)
	if len(ts) != 3 || ts["claude:a"] != "tidy up" || ts["claude:b"] != "two lines [31m" || len([]rune(ts["claude:c"])) != sharedTitleLen+1 {
		t.Fatalf("kept: %q", ts)
	}
	if fi, err := os.Stat(titlesFile(id)); err != nil || fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("readable by others: %v, %v", fi, err)
	}
	if got := SharedTitlesKept(); !slices.Equal(got, []string{id}) {
		t.Fatalf("kept of %q", got)
	}
	// a name that is no computer's names no file
	if KeepSharedTitles(SharedTitles{Computer: "../../x"}) == nil || SharedTitlesOf("../"+id) != nil {
		t.Fatal("a path taken for a computer")
	}
	if err := DropSharedTitles(id); err != nil || SharedTitlesOf(id) != nil || len(SharedTitlesKept()) != 0 {
		t.Fatalf("still there: %v", err)
	}
	if _, err := os.Stat(OthersDir() + "/" + id); !os.IsNotExist(err) {
		t.Fatalf("its empty folder stays: %v", err)
	}
}
