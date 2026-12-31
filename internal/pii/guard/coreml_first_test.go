package guard

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/pii/guard/coreml"
)

// firstOpens is a build of magpie and a compiled program on disk, with
// OpenCommand played: it gives the programs it was asked to open.
func firstOpens(t *testing.T, device string, fail error) (program string, asked *[]string) {
	t.Helper()
	d := t.TempDir()
	program = filepath.Join(d, "coreml", "abc.mlmodelc")
	if err := os.MkdirAll(program, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(d, "magpie")
	for _, f := range []string{exe, filepath.Join(program, "model.mil")} {
		if err := os.WriteFile(f, []byte("one"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	asked = new([]string)
	with, open := OpenWith, openFirst
	t.Cleanup(func() { OpenWith, openFirst = with, open; openFirstFailed.Store(false) })
	OpenWith = exe
	openFirst = func(p string) (string, error) {
		*asked = append(*asked, p)
		return device, fail
	}
	return program, asked
}

// The program is opened by a process of its own once for a build, and
// again only for what CoreML compiles it again for.
func TestCoreMLFirstOpenedElsewhereOncePerBuild(t *testing.T) {
	program, asked := firstOpens(t, "Neural Engine", nil)
	opened := func(after string, want int) {
		t.Helper()
		for range 2 {
			if d := openedBefore(program); d != "Neural Engine" {
				t.Errorf("%s: device %q", after, d)
			}
		}
		if len(*asked) != want || (*asked)[want-1] != program {
			t.Errorf("%s: asked for %q, want %d in all", after, *asked, want)
		}
	}
	opened("a new build", 1)
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(program), "opened")); strings.Count(string(b), "\n") != 1 ||
		!strings.HasSuffix(string(b), "\tNeural Engine\n") {
		t.Errorf("noted %q, want one line", b)
	}

	if err := os.WriteFile(OpenWith, []byte("another"), 0o755); err != nil {
		t.Fatal(err)
	}
	opened("an update", 2)

	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(OpenWith, at, at); err != nil {
		t.Fatal(err)
	}
	opened("an update of the same size", 3)

	if err := os.Chtimes(filepath.Join(program, "model.mil"), at, at); err != nil {
		t.Fatal(err)
	}
	opened("another copy of the program", 4)

	first := OpenWith
	OpenWith += "-dev"
	if err := os.WriteFile(OpenWith, []byte("dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	opened("a second build", 5)
	OpenWith = first
	opened("back at the first", 5)
}

// Not more than openedMost builds are kept, the newest ones.
func TestCoreMLOpenedKeepsTheNewestBuilds(t *testing.T) {
	program, asked := firstOpens(t, "GPU", nil)
	exe := OpenWith
	use := func(i int) {
		OpenWith = fmt.Sprint(exe, i)
		if err := os.WriteFile(OpenWith, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(1_700_000_000, 0)
		if err := os.Chtimes(OpenWith, at, at); err != nil {
			t.Fatal(err)
		}
		openedBefore(program)
	}
	for i := range openedMost + 1 {
		use(i)
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(program), "opened"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "\n"); n != openedMost {
		t.Errorf("%d builds kept, want %d", n, openedMost)
	}
	n := len(*asked)
	for i := 1; i <= openedMost; i++ {
		use(i)
	}
	if len(*asked) != n {
		t.Errorf("%d of the newest builds opened again", len(*asked)-n)
	}
	if use(0); len(*asked) != n+1 {
		t.Error("the oldest build is still kept")
	}
}

// A list that can't be read means the build isn't known: it is opened
// again, and the list is made anew.
func TestCoreMLOpenedUnreadable(t *testing.T) {
	program, asked := firstOpens(t, "CPU", nil)
	file := filepath.Join(filepath.Dir(program), "opened")
	for _, bad := range []string{"", "\x00\x01half a li", "\n\n\t\n"} {
		*asked = nil
		if err := os.WriteFile(file, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if d := openedBefore(program); d != "CPU" {
				t.Errorf("after %q: device %q", bad, d)
			}
		}
		if len(*asked) != 1 {
			t.Errorf("after %q: opened %d times, want 1", bad, len(*asked))
		}
	}
}

// A device the plan doesn't name is remembered as that: the process isn't
// started again, and this one asks the plan.
func TestCoreMLOpenedWithoutADevice(t *testing.T) {
	program, asked := firstOpens(t, "", nil)
	for range 3 {
		if d := openedBefore(program); d != "" {
			t.Errorf("device %q", d)
		}
	}
	if len(*asked) != 1 {
		t.Errorf("opened %d times, want 1", len(*asked))
	}
}

// When the process fails, this one opens the program itself, doesn't try
// again and notes nothing: the next magpie does.
func TestCoreMLFirstOpenFailing(t *testing.T) {
	program, asked := firstOpens(t, "Neural Engine", errors.New("killed"))
	for range 3 {
		if d := openedBefore(program); d != "" {
			t.Errorf("device %q from a process that failed", d)
		}
	}
	if !slices.Equal(*asked, []string{program}) {
		t.Errorf("asked for %q, want the program once", *asked)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(program), "opened")); !os.IsNotExist(err) {
		t.Errorf("a failed opening was noted: %v", err)
	}
}

// Without a program to run (a test's binary, which would run its tests
// again), and with one that is gone, nothing is started.
func TestCoreMLOpenedByNobody(t *testing.T) {
	program, asked := firstOpens(t, "GPU", nil)
	for _, with := range []string{"", OpenWith + "-gone"} {
		if OpenWith = with; openedBefore(program) != "" || len(*asked) != 0 {
			t.Errorf("OpenWith %q: asked for %q", with, *asked)
		}
	}
}

// The model is loaded that way: its program is asked for before magpie
// opens it, compiled as it is or not.
func TestCoreMLLoadOpensElsewhereFirst(t *testing.T) {
	if !coreml.Available {
		t.Skip("no CoreML here")
	}
	_, asked := firstOpens(t, "Neural Engine", nil)
	sum := sha256.New()
	sum.Write(coremlProgram)
	sum.Write(coremlLayout)
	dir := t.TempDir()
	program := filepath.Join(dir, "coreml", hex.EncodeToString(sum.Sum(nil))[:12]+".mlmodelc")
	if err := os.MkdirAll(program, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(program, "model.mil"), []byte("none"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m, err := openCoreML(dir, nil); err == nil {
		m.Close()
		t.Error("opened a program that is none")
	}
	if len(*asked) != 1 || (*asked)[0] != program {
		t.Errorf("asked for %q, want %q once", *asked, program)
	}
}
