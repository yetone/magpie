package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// While Filtered runs, what this package writes passes through its filter,
// given the file written (a link's target); once it returns, writes are as
// they were.
func TestFilteredWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.json")
	link := filepath.Join(dir, "link.json")
	os.WriteFile(path, []byte(`{"k":"x"}`), 0o644)
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	var seen string
	err := Filtered(func(p string, b []byte) []byte {
		seen = p
		return bytes.ReplaceAll(b, []byte("magpie"), []byte("kept"))
	}, func() error { return SetJSON(link, KV{Path: "k", Value: "magpie"}) })
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := GetJSON(path, "k"); got != "kept" {
		t.Errorf("filtered write: %q", got)
	}
	if want, _ := filepath.EvalSymlinks(path); seen != path && seen != want {
		t.Errorf("filter given %s, not %s", seen, path)
	}
	if err := SetJSON(path, KV{Path: "k", Value: "magpie"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := GetJSON(path, "k"); got != "magpie" {
		t.Errorf("filter still on after Filtered: %q", got)
	}
}

// A Filtered whose fn hasn't returned (an agent's sync stuck on a file
// another program holds) holds up no other: the other's writes pass
// through both filters, and once the second returns only the first's is
// on.
func TestFilteredAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	os.WriteFile(path, []byte(`{"k":"x"}`), 0o644)
	held, on := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		first <- Filtered(func(_ string, b []byte) []byte {
			return bytes.ReplaceAll(b, []byte("one"), []byte("1"))
		}, func() error { close(on); <-held; return nil })
	}()
	<-on
	second := make(chan error, 1)
	go func() {
		second <- Filtered(func(_ string, b []byte) []byte {
			return bytes.ReplaceAll(b, []byte("two"), []byte("2"))
		}, func() error { return SetJSON(path, KV{Path: "k", Value: "one two"}) })
	}()
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		close(held)
		t.Fatal("a Filtered waited on one whose fn hadn't returned")
	}
	if got, _ := GetJSON(path, "k"); got != "1 2" {
		t.Errorf("written through both filters: %q", got)
	}
	if err := SetJSON(path, KV{Path: "k", Value: "one two"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := GetJSON(path, "k"); got != "1 two" {
		t.Errorf("the first's filter alone still on: %q", got)
	}
	close(held)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := SetJSON(path, KV{Path: "k", Value: "one two"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := GetJSON(path, "k"); got != "one two" {
		t.Errorf("a filter still on after both returned: %q", got)
	}
}
