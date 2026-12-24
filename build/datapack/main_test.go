package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// Every .gz a packedassets file embeds is one datapack makes, from a file
// in the tree: a snapshot added to a packed file is packed by the release
// build with nothing else to change.
func TestFindsEveryPackedSnapshot(t *testing.T) {
	names, err := packed("../../internal")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"../../internal/codexcat/codex_instructions.json",
		"../../internal/library/market_claude.json",
		"../../internal/library/market_pi.json",
		"../../internal/library/market_servers.json",
		"../../internal/library/market_skills.json",
	} {
		if !slices.Contains(names, filepath.FromSlash(want)) {
			t.Errorf("%s is not packed; found %q", want, names)
		}
	}
	for _, n := range names {
		if _, err := os.Stat(n); err != nil {
			t.Errorf("a packedassets file embeds %s.gz of a file the tree lacks: %v", n, err)
		}
	}
}

// What it writes unpacks to the file, and is the same bytes on every run.
func TestPackRoundTrip(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a.json")
	want := bytes.Repeat([]byte(`{"name":"中文 \"x\"","n":1},`), 5000)
	if err := os.WriteFile(name, want, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pack(name); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(name + ".gz")
	if err != nil {
		t.Fatal(err)
	}
	if err := pack(name); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(name + ".gz")
	if !bytes.Equal(first, second) {
		t.Error("two packs of one file differ")
	}
	zr, err := gzip.NewReader(bytes.NewReader(first))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("unpacked bytes differ from the file")
	}
	if len(first) > len(want)/10 {
		t.Errorf("packed %d of %d bytes", len(first), len(want))
	}
	if _, err := os.Stat(name + ".gz.tmp"); !os.IsNotExist(err) {
		t.Error("the temp file was left behind")
	}
}
