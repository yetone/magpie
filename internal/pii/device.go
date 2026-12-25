package pii

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// Where Privacy Filter runs (gunmu0721 on X: on the small card his
// display is on, it filled its memory and the screen lagged). The user
// picks one of the GPUs pf-serve sees (pf-serve --devices), or the CPU, in
// Settings › Privacy & Security › Advanced; settings.RedactModelDevice keeps it. Left
// unset, pf-serve picks: since serveTag pf-v5 the discrete GPU with the
// most memory, where before it was the first in Vulkan's order.

// Device is a GPU pf-serve can run on, as it lists it.
type Device struct {
	// ID is ggml's name for it ("Vulkan1", "MTL0"), what PF_DEVICE takes
	ID          string `json:"id"`
	Description string `json:"description"`
	// Type is "gpu" for a discrete GPU, "igpu" for one in the CPU
	Type string `json:"type"`
	// Memory is its own, in bytes; an integrated GPU's is the system's
	Memory int64 `json:"memory,omitempty"`
}

// CPU is the device that keeps pf-serve on the CPU.
const CPU = "cpu"

// deviceID is a GPU's id as ggml names it: a backend and a number.
var deviceID = lazyre.New(`^[A-Za-z][A-Za-z_-]{0,31}[0-9]{1,3}$`)

// chosenDevice is where the user wants Privacy Filter run: "" for
// pf-serve's own pick, CPU, or a GPU's id. A var for tests.
var chosenDevice = func() string { return settings.Shared().RedactModelDevice }

// SetDevice keeps d as where Privacy Filter runs, and moves a pf-serve
// that runs, or loads, there: it is ended and started again. A GPU lost
// before is the old device's, so the new one is tried at once.
func SetDevice(d string) error {
	if d != "" && d != CPU && !deviceID.MatchString(d) {
		return fmt.Errorf("the device is \"\", %q or a GPU's id like Vulkan0, not %q", CPU, d)
	}
	if err := settings.SetRedactModelDevice(d); err != nil {
		return err
	}
	srv.mu.Lock()
	was := srv.h != nil || srv.loading
	srv.cpu, srv.gpuLost, srv.gpuFails, srv.gpuAgain = false, "", 0, time.Time{}
	srv.mu.Unlock()
	if was {
		Stop()
		Warm()
	}
	return nil
}

// gpuProgram is the pf-serve that runs on a GPU here (candidates), and
// whether it can list the GPUs: one of serveTag's, as an older one
// knows no --devices.
func gpuProgram() (string, bool) {
	for _, c := range candidates(false) {
		if !c.cpu {
			return c.path, filepath.Dir(c.path) == serveDir()
		}
	}
	return "", false
}

// devices caches what each pf-serve listed: the GPUs don't change while
// magpie runs, short of a new driver, and Vulkan takes a second or more
// to start on some.
var devices struct {
	mu   sync.Mutex
	by   map[string][]Device
	busy map[string]bool
}

// listTimeout is how long pf-serve --devices may take.
var listTimeout = 30 * time.Second

// Devices are the GPUs Privacy Filter can run on here, and whether they
// are known yet: the first ask lists them in the background, and says
// not yet; none known is a system with no GPU pf-serve can use (or no
// pf-serve that can say), where it runs on the CPU.
func Devices() ([]Device, bool) {
	path, ok := gpuProgram()
	if !ok || !Installed() {
		return nil, true
	}
	devices.mu.Lock()
	defer devices.mu.Unlock()
	if l, ok := devices.by[path]; ok {
		return l, true
	}
	if !devices.busy[path] {
		if devices.busy == nil {
			devices.busy, devices.by = map[string]bool{}, map[string][]Device{}
		}
		devices.busy[path] = true
		go func() {
			l := listDevices(path)
			devices.mu.Lock()
			devices.by[path] = l
			delete(devices.busy, path)
			devices.mu.Unlock()
		}()
	}
	return nil, false
}

// listDevices runs path --devices. One that fails, as pf-serve-vulkan
// does with no Vulkan loader, lists none.
func listDevices(path string) []Device {
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	cmd := proc.CommandContext(ctx, path, "--devices")
	cmd.Dir = filepath.Dir(path)
	cmd.Env = os.Environ()
	out, err := proc.OutputOf(cmd)
	if err != nil {
		return nil
	}
	// ggml may write a line of its own first
	var l struct {
		Devices []Device `json:"devices"`
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, `{"devices":`) && json.Unmarshal([]byte(line), &l) == nil {
			break
		}
	}
	return l.Devices
}
