package provider

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/testenv"
)

func parseGoodWords(b []byte) ([]string, error) {
	s := string(b)
	if !strings.HasSuffix(s, ".") {
		return nil, errors.New("half-written")
	}
	return strings.Fields(strings.TrimSuffix(s, ".")), nil
}

func writeAged(t *testing.T, path, s string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// TestGoodReadKeptWhenParsed: a file read again unchanged costs no more
// than filememo's own read of it; the last good parse is kept when it is
// parsed, so the value isn't boxed and stored again on every read.
func TestGoodReadKeptWhenParsed(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	path := filepath.Join(t.TempDir(), "words")
	writeAged(t, path, "a b c.", time.Now().Add(-time.Hour))
	const kind = "test good words"
	if v, ok := readKeepingGood(kind, path, parseGoodWords); !ok || len(v) != 3 {
		t.Fatalf("first read: %v %v", v, ok)
	}
	plain := testenv.AllocsPerRun(100, func() { filememo.Read(kind, path, parseGoodWords) })
	kept := testenv.AllocsPerRun(100, func() { readKeepingGood(kind, path, parseGoodWords) })
	if kept > plain {
		t.Fatalf("readKeepingGood %v allocations a read, filememo.Read %v", kept, plain)
	}
}

// TestGoodReadAfterGone: a file gone is gone, and one back as it was
// (filememo answering from what it held, nothing parsed) is kept again,
// so a half-written write after it is still what it said last.
func TestGoodReadAfterGone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "words")
	at := time.Now().Add(-time.Hour)
	const kind = "test good words gone"
	writeAged(t, path, "a b.", at)
	if v, ok := readKeepingGood(kind, path, parseGoodWords); !ok || len(v) != 2 {
		t.Fatalf("first read: %v %v", v, ok)
	}
	os.Remove(path)
	if v, ok := readKeepingGood(kind, path, parseGoodWords); ok {
		t.Fatalf("a file gone read as %v", v)
	}
	writeAged(t, path, "a b.", at)
	if v, ok := readKeepingGood(kind, path, parseGoodWords); !ok || len(v) != 2 {
		t.Fatalf("back as it was: %v %v", v, ok)
	}
	writeAged(t, path, "a b c d", at.Add(time.Minute))
	if v, ok := readKeepingGood(kind, path, parseGoodWords); !ok || len(v) != 2 {
		t.Fatalf("half-written after it came back: %v %v", v, ok)
	}
	writeAged(t, path, "x y z.", at.Add(2*time.Minute))
	if v, ok := readKeepingGood(kind, path, parseGoodWords); !ok || len(v) != 3 || v[0] != "x" {
		t.Fatalf("written again: %v %v", v, ok)
	}
	writeAged(t, path, "x y", at.Add(3*time.Minute))
	if v, ok := readKeepingGood(kind, path, parseGoodWords); !ok || len(v) != 3 || v[0] != "x" {
		t.Fatalf("half-written: %v %v, want what it said last", v, ok)
	}
}
