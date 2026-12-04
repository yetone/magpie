package pii

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// pickDevice saves d as the user's pick for the test.
func pickDevice(t *testing.T, d string) {
	t.Helper()
	if err := settings.SetRedactModelDevice(d); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.SetRedactModelDevice("") })
}

// The GPU the user picked reaches pf-serve as PF_DEVICE, and the status
// says the one it runs on (gunmu0721 on X: it ran on his display's small
// card).
func TestPickedGPUReachesPfServe(t *testing.T) {
	log, _ := gpuInstall(t, "ok")
	pickDevice(t, "Vulkan1")
	if _, err := Find([]string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	starts := fakeLines(t, log, "start")
	if len(starts) != 1 || starts[0] != "start "+filepath.Base(gpuName())+" Vulkan1" {
		t.Fatalf("starts = %q, want one on Vulkan1", starts)
	}
	if st := Now(); !st.GPU || st.Device != "Vulkan1" || st.DeviceID != "Vulkan1" {
		t.Fatalf("Now = %+v, want on Vulkan1", st)
	}
}

// Nothing picked, pf-serve is given no PF_DEVICE and picks itself, as
// before.
func TestNoPickLeavesPfServeItsOwn(t *testing.T) {
	log, gpu := gpuInstall(t, "ok")
	if _, err := Find([]string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	if starts := fakeLines(t, log, "start"); !reflect.DeepEqual(starts, []string{gpu}) {
		t.Fatalf("starts = %q, want %q", starts, gpu)
	}
}

// The CPU the user picked is where pf-serve runs: no GPU is tried, then
// or when a GPU lost before would be tried again.
func TestPickedCPUNeverTriesTheGPU(t *testing.T) {
	log, _ := gpuInstall(t, "ok")
	pickDevice(t, CPU)
	srv.mu.Lock()
	srv.cpu, srv.gpuAgain = true, time.Now().Add(-time.Minute)
	srv.mu.Unlock()
	if _, err := Find([]string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	if starts := fakeLines(t, log, "start"); !reflect.DeepEqual(starts, []string{"start pf-serve CPU"}) {
		t.Fatalf("starts = %q, want the CPU alone", starts)
	}
	if st := Now(); st.GPU || st.Device != "CPU" || st.GPUError != "" {
		t.Fatalf("Now = %+v, want on the CPU with no GPU error", st)
	}
}

// A pick moves the pf-serve that runs at once, onto the new device, and
// forgets a GPU the old one lost.
func TestSetDeviceMovesTheRunningModel(t *testing.T) {
	log, gpu := gpuInstall(t, "ok")
	t.Cleanup(func() { settings.SetRedactModelDevice("") })
	if _, err := Find([]string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	srv.gpuLost, srv.gpuFails = "earlier", 2
	srv.mu.Unlock()
	if err := SetDevice("Vulkan1"); err != nil {
		t.Fatal(err)
	}
	if settings.Load().RedactModelDevice != "Vulkan1" {
		t.Fatalf("not saved: %q", settings.Load().RedactModelDevice)
	}
	deadline := time.Now().Add(20 * time.Second)
	for Now().DeviceID != "Vulkan1" {
		if time.Now().After(deadline) {
			t.Fatalf("Now = %+v, want moved to Vulkan1", Now())
		}
		time.Sleep(10 * time.Millisecond)
	}
	want := []string{gpu, "start " + filepath.Base(gpuName()) + " Vulkan1"}
	if starts := fakeLines(t, log, "start"); !reflect.DeepEqual(starts, want) {
		t.Fatalf("starts = %q, want %q", starts, want)
	}
	srv.mu.Lock()
	lost, fails := srv.gpuLost, srv.gpuFails
	srv.mu.Unlock()
	if lost != "" || fails != 0 {
		t.Fatalf("the old GPU's loss kept: %q %d", lost, fails)
	}
	for _, bad := range []string{"Vulkan", "--devices", "cpu\nX", "Vulkan1;rm"} {
		if SetDevice(bad) == nil {
			t.Fatalf("SetDevice(%q) taken", bad)
		}
	}
	if settings.Load().RedactModelDevice != "Vulkan1" {
		t.Fatalf("a bad pick saved: %q", settings.Load().RedactModelDevice)
	}
}

// The GPUs are what pf-serve --devices lists, read once in the
// background; an older pf-serve, which can't list them, lists none.
func TestDevicesAreWhatPfServeLists(t *testing.T) {
	gpuInstall(t, "ok")
	if _, known := Devices(); known {
		t.Fatal("known before pf-serve was asked")
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		l, known := Devices()
		if known {
			if !reflect.DeepEqual(l, fakeDevices) {
				t.Fatalf("Devices = %+v, want %+v", l, fakeDevices)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("never listed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// only an older tag's pf-serve on disk
	old := tagDir(oldTags[0])
	if err := os.Rename(serveDir(), old); err != nil {
		t.Fatal(err)
	}
	if l, known := Devices(); l != nil || !known {
		t.Fatalf("Devices from %s = %+v %v, want none, known", oldTags[0], l, known)
	}
}

// gpuName is the program gpuInstall's GPU runs.
func gpuName() string {
	p, _ := gpuProgram()
	return trimExe(p)
}

func trimExe(p string) string {
	if filepath.Ext(p) == ".exe" {
		return p[:len(p)-4]
	}
	return p
}
