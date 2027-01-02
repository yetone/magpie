package ownenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// secret is a file holding s, as /run/secrets/<name> is in a container.
func secret(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(p, []byte(s), 0o400); err != nil {
		t.Fatal(err)
	}
	return p
}

// fresh has Take start from nothing, as a process does.
func fresh(t *testing.T) {
	t.Helper()
	old := kept.Load()
	kept.Store(nil)
	t.Cleanup(func() { kept.Store(old) })
	for _, name := range Names {
		for _, n := range []string{name, name + fileSuffix} {
			t.Setenv(n, "") // put back as the test ends
			os.Unsetenv(n)
		}
	}
}

// A value can stand in a file, as Docker gives its secrets: magpie's own
// code is told it, and what magpie starts neither it nor the file (#12249,
// issenn).
func TestValueFromAFile(t *testing.T) {
	for _, name := range []string{WebKey, UpdateHook, UpdateHookToken, OTelHeaders} {
		for _, end := range []string{"", "\n", "\r\n"} {
			fresh(t)
			path := secret(t, "a-value-of-its-own"+end)
			t.Setenv(name+"_FILE", path)
			if err := Take(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got, ok := Lookup(name); got != "a-value-of-its-own" || !ok {
				t.Errorf("%s_FILE ending in %q: %s is %q, %v", name, end, name, got, ok)
			}
			for _, e := range os.Environ() {
				if strings.Contains(e, path) || strings.Contains(e, "a-value-of-its-own") {
					t.Errorf("%s_FILE: what magpie starts inherits %s", name, e)
				}
			}
			// the magpie that goes on in this one's place keeps the value
			if env := With(nil); len(env) != 1 || env[0] != name+"=a-value-of-its-own" {
				t.Errorf("%s_FILE: the next magpie gets %q", name, env)
			}
		}
	}
}

// Set to nothing is not set, whichever of the two it is: a compose file's
// ${VAR:-} leaves that.
func TestFileBesideNothing(t *testing.T) {
	fresh(t)
	t.Setenv(WebKey, "")
	t.Setenv(WebKey+"_FILE", secret(t, "0123456789abcdef\n"))
	t.Setenv(OTelHeaders, "a=b")
	t.Setenv(OTelHeaders+"_FILE", "")
	if err := Take(); err != nil {
		t.Fatal(err)
	}
	if got := Get(WebKey); got != "0123456789abcdef" {
		t.Errorf("%s is %q", WebKey, got)
	}
	if got := Get(OTelHeaders); got != "a=b" {
		t.Errorf("%s is %q", OTelHeaders, got)
	}
}

// What can't be read is said, with the variable and never with a value.
// Going on without it would have `magpie web` make up another key.
func TestFileThatCannotBeRead(t *testing.T) {
	for _, c := range []struct {
		name, value, path, says string
	}{
		{"none there", "", filepath.Join(t.TempDir(), "nothing"), "MAGPIE_WEB_KEY_FILE: open "},
		{"a folder", "", t.TempDir(), "MAGPIE_WEB_KEY_FILE: "},
		{"empty", "", secret(t, ""), " is empty"},
		{"a line end alone", "", secret(t, "\n"), " is empty"},
		{"too large", "", secret(t, strings.Repeat("k", fileMost+1)), " is larger than 64 KB"},
		{"both set", "the-key-in-the-variable", secret(t, "the-key-in-the-file"),
			"MAGPIE_WEB_KEY and MAGPIE_WEB_KEY_FILE are both set: set one of them"},
	} {
		fresh(t)
		if c.value != "" {
			t.Setenv(WebKey, c.value)
		}
		t.Setenv(WebKey+"_FILE", c.path)
		err := Take()
		if err == nil {
			t.Errorf("%s: no error, and the key is %q", c.name, Get(WebKey))
			continue
		}
		if !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %q doesn't say %q", c.name, err, c.says)
		}
		if strings.Contains(err.Error(), "the-key-in") {
			t.Errorf("%s: the error holds a key: %q", c.name, err)
		}
	}
}

// Every variable that can't be read is named at once, not one a start.
func TestEveryFileThatCannotBeReadIsSaid(t *testing.T) {
	fresh(t)
	gone := filepath.Join(t.TempDir(), "nothing")
	t.Setenv(WebKey+"_FILE", gone)
	t.Setenv(OTelHeaders+"_FILE", gone)
	err := Take()
	if err == nil {
		t.Fatal("no error")
	}
	for _, name := range []string{WebKey, OTelHeaders} {
		if !strings.Contains(err.Error(), name+"_FILE") {
			t.Errorf("%q doesn't name %s_FILE", err, name)
		}
	}
}

// A run's own key is magpie's to hand on, never a file's.
func TestRunKeyIsNotReadFromAFile(t *testing.T) {
	fresh(t)
	t.Setenv(WebRunKey+"_FILE", secret(t, strings.Repeat("a", 32)))
	if err := Take(); err != nil {
		t.Fatal(err)
	}
	if got, ok := Lookup(WebRunKey); ok {
		t.Errorf("%s is %q", WebRunKey, got)
	}
}
