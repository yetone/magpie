package gateway

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// A magpie quit or killed while a reply streams, or with calls waiting to be
// archived, removes none of their files: the next one does, once they are a
// day old, and leaves what may still be in use and what isn't its own.
func TestLeftBodiesAreSwept(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	long := time.Now().Add(-tempLongest - time.Hour)
	age := func(path string) string {
		if err := os.Chtimes(path, long, long); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// as the gateway leaves them: made by a spool that is never read
	left := func(pattern string) string {
		s := &spool{limit: -1, pattern: pattern}
		s.add([]byte(strings.Repeat("password: hunter2\n", 2<<10)))
		s.park()
		if s.parked == "" {
			t.Fatalf("%q made no file", pattern)
		}
		s.free()
		return s.parked
	}
	var gone, kept []string
	for _, p := range append([]string{""}, gatewayTemps...) {
		gone = append(gone, age(left(p)))
		kept = append(kept, left(p)) // a request still going
	}
	for _, name := range []string{
		"magpie-archive-", "magpie-archive-1x", "magpie-archive-12.json", "magpie-send-12", "magpie-send-agy-12.txt",
		"magpie-other-12", "my-magpie-archive-12",
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		kept = append(kept, age(path))
	}
	folder := filepath.Join(dir, "magpie-archive-34")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, age(folder))

	// as the gateway does when it starts
	if !slices.ContainsFunc(WhileServing, func(f func(context.Context)) bool {
		return reflect.ValueOf(f).Pointer() == reflect.ValueOf(keepTempsSwept).Pointer()
	}) {
		t.Error("the gateway never sweeps")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	keepTempsSwept(ctx)
	for _, p := range gone {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", filepath.Base(p), err)
		}
	}
	for _, p := range kept {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s should be kept: %v", filepath.Base(p), err)
		}
	}
	sweepGatewayTemps(filepath.Join(dir, "missing")) // nothing to do
}

// Every file the gateway makes in the temporary folder is one the sweep
// knows: a new one is added to gatewayTemps.
func TestEveryGatewayTempIsSwept(t *testing.T) {
	made := regexp.MustCompile(`(?:appdir\.CreateTemp\("",\s*|\bpattern(?:\s*:|\s*=)\s*)"([^"]+)"`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range made.FindAllStringSubmatch(string(b), -1) {
			if !strings.HasPrefix(m[1], "magpie-") {
				continue
			}
			found = append(found, m[1])
			if !slices.Contains(gatewayTemps, m[1]) {
				t.Errorf("%s makes %s in the temporary folder, which gatewayTemps lacks", f, m[1])
			}
		}
	}
	for _, p := range gatewayTemps {
		if !slices.Contains(found, p) {
			t.Errorf("nothing makes %s any more", p)
		}
	}
}
