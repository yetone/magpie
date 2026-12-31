//go:build darwin && arm64 && cgo

package guard

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/pii/guard/coreml"
	"github.com/yetone/magpie/internal/proc"
)

// What CoreML keeps of compiling the program stays in the process that
// opened it first, and its device comes from there. Each opening here is
// of a copy of the program of its own, which CoreML hasn't seen.
func TestCoreMLFirstOpenHoldsNothingHere(t *testing.T) {
	src := dir(t)
	if !coreml.Available {
		t.Skip("no CoreML here")
	}
	if _, err := Load(src); err != nil {
		t.Fatal(err)
	}
	made, _ := filepath.Glob(filepath.Join(src, "coreml", "*.mlmodelc"))
	if len(made) != 1 {
		t.Fatalf("compiled programs: %v", made)
	}
	with, run := OpenWith, openFirst
	t.Cleanup(func() { OpenWith, openFirst = with, run; openFirstFailed.Store(false) })
	held := func() int64 {
		hs, err := proc.AppMemory(os.Getpid())
		if err != nil || len(hs) == 0 {
			t.Fatalf("own memory: %v, %v", hs, err)
		}
		return hs[0].Bytes
	}
	open := func(name string) (grew int64, device string) {
		at := filepath.Join(t.TempDir(), name+".mlmodelc")
		if out, err := exec.Command("/bin/cp", "-R", made[0], at).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		before := held()
		m, err := coreml.Open(at, openedBefore(at))
		if err != nil {
			t.Fatal(err)
		}
		if openFirstFailed.Load() {
			t.Fatal("the process of its own failed")
		}
		t.Cleanup(m.Close)
		return held() - before, m.Device
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	OpenWith = exe // TestMain plays OpenCommand
	apart, deviceApart := open("apart")
	OpenWith = ""
	here, deviceHere := open("here")
	t.Logf("opened after a process of its own: %.1f MB more, %q; opened here first: %.1f MB more, %q",
		float64(apart)/(1<<20), deviceApart, float64(here)/(1<<20), deviceHere)
	if deviceApart != deviceHere || deviceApart == "" {
		t.Errorf("device %q after a process of its own, %q here", deviceApart, deviceHere)
	}
	if apart > here/2 {
		t.Errorf("%d bytes held after a process of its own, %d when compiled here", apart, here)
	}
}
