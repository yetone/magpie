package update

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The app's bundle is swapped for the new one in one step: there is an
// app at bundle after every step of Install, so a Mac shut down while
// magpie quits into an update still opens magpie at login. Ended after
// any step, the bundle is the old version or the new.
func TestInstallKeepsTheBundleAtEveryStep(t *testing.T) {
	setup := func(t *testing.T) (bundle, staged string) {
		dir := t.TempDir()
		bundle = filepath.Join(dir, "magpie.app")
		staged = filepath.Join(dir, ".magpie-update", stagedName)
		for p, v := range map[string]string{bundle: "old version", staged: "new version"} {
			if err := os.MkdirAll(filepath.Join(p, "Contents"), 0o755); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(filepath.Join(p, "Contents", "v"), []byte(v), 0o644)
		}
		return
	}
	version := func(bundle string) string {
		b, err := os.ReadFile(filepath.Join(bundle, "Contents", "v"))
		if err != nil {
			return fmt.Sprint(err)
		}
		return string(b)
	}
	wrap := func(t *testing.T, stop int, seen func(string)) *int {
		rename, swap := renameFile, swapStep
		t.Cleanup(func() { renameFile, swapStep = rename, swap })
		n := 0
		after := func(step string, err error) error {
			n++
			seen(fmt.Sprintf("%d %s (%v)", n, step, err))
			if n == stop {
				panic(cut{})
			}
			return err
		}
		renameFile = func(a, b string) error { return after("rename "+filepath.Base(a), rename(a, b)) }
		swapStep = func(a, b string) error { return after("swap", swap(a, b)) }
		return &n
	}

	real, realSwap := renameFile, swapStep
	bundle, staged := setup(t)
	steps := wrap(t, -1, func(step string) {
		if v := version(bundle); v != "old version" && v != "new version" {
			t.Errorf("after %s: the bundle is %q", step, v)
		}
	})
	if err := Install(staged, bundle); err != nil {
		t.Fatal(err)
	}
	if v := version(bundle); v != "new version" {
		t.Fatalf("installed: %q", v)
	}
	if _, err := os.Stat(filepath.Dir(staged)); !os.IsNotExist(err) {
		t.Errorf("the stage folder is left: %v", err)
	}
	olds, _ := filepath.Glob(filepath.Join(retiredDir(bundle), "*"))
	if len(olds) != 1 || version(olds[0]) != "old version" {
		t.Errorf("the replaced app is not kept aside: %v", olds)
	}

	total := *steps
	renameFile, swapStep = real, realSwap
	for stop := 1; stop <= total; stop++ {
		t.Run(fmt.Sprint("ended after step ", stop), func(t *testing.T) {
			bundle, staged := setup(t)
			wrap(t, stop, func(string) {})
			if !ended(func() { Install(staged, bundle) }) {
				t.Fatalf("not ended after step %d", stop)
			}
			if v := version(bundle); v != "old version" && v != "new version" {
				t.Fatalf("no app at the bundle's place: %s", v)
			}
		})
	}
}

// cut is a swap ended between two of its steps.
type cut struct{}

// ended runs f, a swap that may be cut.
func ended(f func()) (wasCut bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(cut); !ok {
				panic(r)
			}
			wasCut = true
		}
	}()
	f()
	return false
}
