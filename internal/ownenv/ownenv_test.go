package ownenv

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// taken sets every variable to its own name in small letters and takes
// them out, as magpie starts; the test's end forgets them.
func taken(t *testing.T) {
	t.Helper()
	for _, name := range Names {
		t.Setenv(name, strings.ToLower(name))
	}
	t.Cleanup(func() {
		for _, name := range Names {
			Drop(name)
		}
	})
	Take()
}

// What magpie starts inherits its environment, so once Take has run none
// of them is in it, and magpie still knows each one (#12057).
func TestTakenOutAndStillKnown(t *testing.T) {
	taken(t)
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); Is(k) {
			t.Errorf("%s is still in the environment", k)
		}
	}
	for _, name := range Names {
		if v, ok := Lookup(name); !ok || v != strings.ToLower(name) || Get(name) != v {
			t.Errorf("%s = %q, %v", name, v, ok)
		}
	}
	// a second Take, with nothing there, forgets nothing
	Take()
	if Get(WebKey) != "magpie_web_key" {
		t.Error("Take forgot what the one before took")
	}
	Drop(WebRunKey)
	if v, ok := Lookup(WebRunKey); ok || v != "" {
		t.Errorf("a dropped one is still %q", v)
	}
	if Get(WebKey) == "" {
		t.Error("dropping one forgot another")
	}
}

// One set to nothing is set: MAGPIE_OTEL_HEADERS= takes the headers of the
// settings away.
func TestEmptyIsSet(t *testing.T) {
	t.Cleanup(func() { Drop(OTelHeaders) })
	if _, ok := Lookup(OTelHeaders); ok {
		t.Fatal("set before the test")
	}
	t.Setenv(OTelHeaders, "")
	for range 2 {
		if v, ok := Lookup(OTelHeaders); !ok || v != "" {
			t.Errorf("= %q, %v", v, ok)
		}
		Take()
	}
}

// Another magpie gets them back. What its environment sets itself stays,
// and the caller's own list isn't written.
func TestWith(t *testing.T) {
	taken(t)
	room := append(make([]string, 0, 16), "PATH=/bin", UpdateHook+"=http://mine")
	got := With(room)
	want := []string{
		"PATH=/bin", UpdateHook + "=http://mine",
		WebKey + "=magpie_web_key", WebRunKey + "=magpie_web_runkey",
		UpdateHookToken + "=magpie_update_hook_token", OTelHeaders + "=magpie_otel_headers",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if past := room[:cap(room)][len(room)]; past != "" {
		t.Errorf("wrote %q into the caller's array", past)
	}
}

func TestIsInAnyCase(t *testing.T) {
	for name, want := range map[string]bool{
		"MAGPIE_WEB_KEY": true, "magpie_web_key": true, "Magpie_Otel_Headers": true,
		"MAGPIE_KEY": false, "MAGPIE_OTEL_ENDPOINT": false, "": false,
	} {
		if Is(name) != want {
			t.Errorf("Is(%q) = %v", name, !want)
		}
	}
}

// After Take, os.Getenv finds none of them: magpie's own code asks here.
func TestNobodyReadsThemFromTheEnvironment(t *testing.T) {
	read := regexp.MustCompile(`os\.(Getenv|LookupEnv)\((ownenv\.|webRunKey|webKeyVar|"(` + strings.Join(Names[:], "|") + `)")`)
	files := 0
	for _, root := range []string{"../../internal", "../../plugins", "../../main.go"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) && p == root {
					return nil
				}
				return err
			}
			if d.IsDir() && (d.Name() == "node_modules" || d.Name() == "testdata") {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			files++
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if m := read.Find(b); m != nil {
				t.Errorf("%s has %s: ask ownenv.Get or ownenv.Lookup", filepath.ToSlash(p), m)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 1000 {
		t.Errorf("read only %d files", files)
	}
}
