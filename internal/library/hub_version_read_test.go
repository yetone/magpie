package library

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
)

// TestHubVersionReadsLibraryOnlyWhenChanged: the Version reads
// library.json again only when it is another file (a save renames one
// over it) or its size or time changed, and still changes with every
// save and every hubGen.
func hubMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestHubVersionReadsLibraryOnlyWhenChanged(t *testing.T) {
	sandbox(t)
	p := path()
	hubMust(t, os.MkdirAll(filepath.Dir(p), 0o755))
	hubMust(t, edit.WriteAtomic(p, []byte(`{"servers":[]}`+"\n")))
	v := (theHub{}).Version()
	if (theHub{}).Version() != v {
		t.Fatal("the Version changed with nothing changed")
	}
	if runtime.GOOS != "windows" {
		// unreadable but the same file: a Version that read it again
		// would hash nothing
		hubMust(t, os.Chmod(p, 0))
		got := (theHub{}).Version()
		hubMust(t, os.Chmod(p, 0o644))
		if got != v {
			t.Fatalf("an unchanged library.json was read again: %q, was %q", got, v)
		}
	}

	hubMust(t, edit.WriteAtomic(p, []byte(`{"servers":[1]}`+"\n"))) // same size, another file
	v2 := (theHub{}).Version()
	if v2 == v {
		t.Fatal("the Version didn't change with a save of the same size")
	}

	f, err := os.OpenFile(p, os.O_WRONLY|os.O_TRUNC, 0)
	hubMust(t, err)
	_, err = f.WriteString(`{"servers":[2]}` + "\n") // in place, same size
	hubMust(t, err)
	hubMust(t, f.Close())
	later := time.Now().Add(time.Minute)
	hubMust(t, os.Chtimes(p, later, later))
	v3 := (theHub{}).Version()
	if v3 == v2 {
		t.Fatal("the Version didn't change with an edit in place")
	}

	hubGen.Add(1)
	if (theHub{}).Version() == v3 {
		t.Fatal("the Version didn't change with hubGen")
	}

	hubMust(t, os.Remove(p))
	if (theHub{}).Version() == v3 {
		t.Fatal("the Version didn't change with library.json gone")
	}
}

// BenchmarkHubVersion is the Version asked every 2 s while a client
// holds the hub's event stream, over a library.json of 7.7 KB.
func BenchmarkHubVersion(b *testing.B) {
	h := b.TempDir()
	b.Setenv("HOME", h)
	b.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	if err := os.MkdirAll(filepath.Dir(path()), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := edit.WriteAtomic(path(), bytes.Repeat([]byte("x"), 7700)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		(theHub{}).Version()
	}
}
