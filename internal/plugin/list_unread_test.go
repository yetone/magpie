package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/lastgood"
)

// unreadSandbox gives the test its own magpie folders and a plugins.json
// holding specs, and a switch that makes every read of the list fail, as
// one can that the write after it doesn't (too many files open).
func unreadSandbox(t *testing.T, specs ...string) *atomic.Bool {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	var l List
	for _, s := range specs {
		l.Plugins = append(l.Plugins, Entry{Spec: s})
	}
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	failing := &atomic.Bool{}
	old := readListFile
	t.Cleanup(func() { readListFile = old })
	readListFile = func(p string, v lastgood.Valid) ([]byte, error) {
		if failing.Load() {
			return nil, &fs.PathError{Op: "open", Path: p, Err: errors.New("too many open files")}
		}
		return old(p, v)
	}
	t.Cleanup(Settle)
	return failing
}

// listedSpecs is what plugins.json on the disk lists.
func listedSpecs() []string {
	b, err := os.ReadFile(listPath())
	if err != nil {
		return []string{"(" + err.Error() + ")"}
	}
	var l List
	if err := json.Unmarshal(b, &l); err != nil {
		return []string{"(" + err.Error() + ")"}
	}
	var out []string
	for _, e := range l.Plugins {
		out = append(out, e.Spec)
	}
	return out
}

// The reporter's plugins (#8183), and one the add is for.
var lostSpecs = []string{
	"@magpie-community/opencode-qoder-auth@latest",
	"@magpie-community/opencode-minimax-auth@latest",
	"@magpie-community/opencode-sensenova-auth@latest",
	"@magpie-community/opencode-raccoon-auth@latest",
	"@magpie-community/opencode-trae-auth@latest",
	"@magpie-community/opencode-zen-free-auth@latest",
	"@magpie-community/opencode-autoclaw-auth@latest",
}

// An add while plugins.json can't be read is refused, the plugins on it
// kept: made from the list taken as empty, it saved a list of the one
// plugin added, every other the user had installed gone (#8183).
func TestAddKeepsAListItCantRead(t *testing.T) {
	failing := unreadSandbox(t, lostSpecs...)
	abs, err := filepath.Abs("testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	failing.Store(true)
	_, err = Add(context.Background(), abs)
	failing.Store(false)
	if got := listedSpecs(); !slices.Equal(got, lostSpecs) {
		t.Fatalf("after an add made while plugins.json couldn't be read, the list is %q, want %q kept", got, lostSpecs)
	}
	if !errors.Is(err, ErrListUnreadable) {
		t.Fatalf("the add: %v, want ErrListUnreadable", err)
	}

	// read again, the add goes on beside them
	if _, err := Add(context.Background(), abs); err != nil {
		t.Fatal(err)
	}
	if got, want := listedSpecs(), append(slices.Clone(lostSpecs), abs); !slices.Equal(got, want) {
		t.Fatalf("the list is %q, want %q", got, want)
	}
}

// Every other change to the list is refused too: each says why, rather
// than "no plugin", and none writes the list.
func TestListChangesRefuseAListTheyCantRead(t *testing.T) {
	failing := unreadSandbox(t, lostSpecs...)
	before, err := os.ReadFile(listPath())
	if err != nil {
		t.Fatal(err)
	}
	name := "@magpie-community/opencode-trae-auth"
	failing.Store(true)
	defer failing.Store(false)
	for what, change := range map[string]func() error{
		"Remove":         func() error { return Remove(context.Background(), name) },
		"SetOff":         func() error { return SetOff(name, true) },
		"Prefer":         func() error { return Prefer(name, "trae") },
		"SetOptions":     func() error { return SetOptions(name, map[string]any{"a": 1}) },
		"SetPageOptions": func() error { return SetPageOptions(name, map[string]any{"a": 1}) },
	} {
		if err := change(); !errors.Is(err, ErrListUnreadable) {
			t.Errorf("%s: %v, want ErrListUnreadable", what, err)
		}
	}
	if after, _ := os.ReadFile(listPath()); string(after) != string(before) {
		t.Fatalf("plugins.json was written while it couldn't be read:\n%s", after)
	}
	if _, err := LoadNow(); !errors.Is(err, ErrListUnreadable) {
		t.Fatalf("LoadNow: %v, want ErrListUnreadable", err)
	}
	failing.Store(false)
	if l, err := LoadNow(); err != nil || len(l.Plugins) != len(lostSpecs) {
		t.Fatalf("LoadNow read again: %d plugins, %v", len(l.Plugins), err)
	}
}

// A list not there is no plugins, not an error: a first add makes it.
func TestLoadNowWithNoList(t *testing.T) {
	unreadSandbox(t)
	if err := os.Remove(listPath()); err != nil {
		t.Fatal(err)
	}
	if l, err := LoadNow(); err != nil || len(l.Plugins) != 0 {
		t.Fatalf("LoadNow with no plugins.json: %v, %v", l.Plugins, err)
	}
}

// A plugins.json that is valid JSON of the wrong shape must not be read as
// an empty list by a safety decision: doing so would retire every rule pack
// and let requests through without it.
func TestLoadCheckedRejectsWrongShape(t *testing.T) {
	unreadSandbox(t, lostSpecs[0])
	if err := saveUnseen(List{}); err != nil {
		t.Fatal(err)
	}
	if saved, err := LoadChecked(); err != nil || len(saved.Plugins) != 0 {
		t.Fatalf("empty plugin list did not round trip: %+v, %v", saved, err)
	}
	for _, body := range []string{
		`{"plugins":"bad"}`,
		`{"plugins":null}`,
		`{"plugins":[null]}`,
		`{"plugins":[{"spec":null}]}`,
		`{"plugins":[{"spec":"x","off":null}]}`,
		`{"plugins":[{"spec":7}]}`,
		`{"plugins":[{"off":"yes"}]}`,
		`[]`,
	} {
		if err := os.WriteFile(listPath(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadChecked(); !errors.Is(err, ErrListUnreadable) {
			t.Fatalf("LoadChecked(%s): %v, want ErrListUnreadable", body, err)
		}
	}
	if err := os.Remove(listPath()); err != nil {
		t.Fatal(err)
	}
	if l, err := LoadChecked(); err != nil || len(l.Plugins) != 0 {
		t.Fatalf("LoadChecked with no plugins.json: %v, %v", l.Plugins, err)
	}
}
