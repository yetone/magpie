package pii

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own; the test binary started again
// with fakeVar set is a stand-in pf-serve (fakeServe).
func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeVar); mode != "" {
		fakeServe(mode)
		return
	}
	testenv.Main(m)
}

// fakeDevices are the GPUs the stand-in sees: a display's small card
// first, as gunmu0721's was, and a big one.
var fakeDevices = []Device{
	{ID: "Vulkan0", Description: "NVIDIA GeForce GT 1030", Type: "gpu", Memory: 2 << 30},
	{ID: "Vulkan1", Description: "NVIDIA GeForce RTX 4090", Type: "gpu", Memory: 24 << 30},
}

const (
	fakeVar = "PII_FAKE_SERVE"
	// fakeLog is a file the stand-in appends what it did to, a line each
	fakeLog = "PII_FAKE_LOG"
	// fakeLabel is the label the stand-in gives each "Alice"
	fakeLabel = "PII_FAKE_LABEL"
)

// fakeServe speaks pf-serve's protocol and finds each "Alice" as a
// person. mode says how else it behaves:
//
//	ok           as pf-serve does
//	gpudies      on the GPU, ends at its first request
//	gpudiesleft  as gpudies, and leaves a process running that holds
//	             its stderr (startLeft); else ok
//	badhello     says something that isn't its greeting, and why on
//	             stderr
//	hang         never answers a request
//	loadhang     never says the model is loaded
//	loaddies     ends while it loads the model, and why on stderr
//	gpulostload  on the GPU, ends while it loads the model, its device
//	             lost; else ok
//	gpulostloadleft  as gpulostload, and leaves a process running that
//	             holds its stderr (startLeft); else ok
//	longhello    says a line longer than a greeting may be, and runs on
//	shuthello    closes its stdout before a greeting, and runs on
//	slow         answers each request after 300ms
//	noload       says it couldn't load the model
//	badmodel     says it couldn't read the model's file, by the name
//	             it was given
//	novulkan     as pf-serve-vulkan, says Vulkan is missing; else ok
//	noavx2       as pf-serve, ends at once as on a CPU (or an emulation)
//	             without AVX2, SIGILL; else ok
//	gpuloadhang  on the GPU, never says the model is loaded; else ok
//	asserts      fails a ggml assert at its first request
//	gpuhang      on the GPU, never answers a request; else ok
//	gpuhangonce  on the GPU, never answers the first request of the
//	             test; else ok
//	gpudiestwice on the GPU, ends at the first two requests of the
//	             test; else ok
//	gpulostidle  on the GPU, answers the first request of the test and
//	             ends at the second, its device lost as Vulkan's is
//	             after an idle spell (plugins#853); else ok
//
// Like pf-serve, it first writes ggml's startup lines to stderr. It
// runs on MTL0, or on the GPU PF_DEVICE names (fakeDevices), and with
// --devices lists fakeDevices.
func fakeServe(mode string) {
	if mode == "left" {
		time.Sleep(time.Hour)
	}
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if len(os.Args) > 1 && os.Args[1] == "--devices" {
		fmt.Fprintln(os.Stderr, "ggml_vulkan: Found 2 Vulkan devices:")
		json.NewEncoder(os.Stdout).Encode(map[string]any{"devices": fakeDevices})
		return
	}
	gpu := os.Getenv("PF_DEVICE") != "cpu"
	device := "MTL0"
	if !gpu {
		device = "CPU"
	}
	for _, d := range fakeDevices {
		if gpu && d.ID == os.Getenv("PF_DEVICE") {
			device = d.ID
		}
	}
	logf := func(format string, a ...any) {
		if p := os.Getenv(fakeLog); p != "" {
			f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err == nil {
				fmt.Fprintf(f, format+"\n", a...)
				f.Close()
			}
		}
	}
	logf("start %s %s", name, device)
	// as ggml_metal writes them on an M2, GPU or CPU alike
	fmt.Fprintln(os.Stderr, "ggml_metal_device_init: tensor API disabled for pre-M5 and pre-A19 devices")
	fmt.Fprintln(os.Stderr, "ggml_metal_library_init: using embedded metal library")
	fmt.Fprintln(os.Stderr, "ggml_metal_device_init: GPU name:   MTL0 (Apple M2)")
	fmt.Fprintln(os.Stderr, "ggml_metal_device_init: recommendedMaxWorkingSetSize  = 12713.12 MB")
	logf("path %s", filepath.Base(filepath.Dir(os.Args[0])))
	logf("residency %s", os.Getenv("GGML_METAL_NO_RESIDENCY"))
	logf("moechunk %s %s", name, os.Getenv("PF_MOE_CHUNK"))
	// as pf-serve on Windows, whose argv is in the ANSI code page and
	// whose ggml reads it as UTF-8: a model path with a byte outside
	// ASCII can't be opened. And it opens the file from where it runs.
	model := ""
	if len(os.Args) > 1 {
		model = os.Args[1]
	}
	logf("model %s", model)
	_, err := os.Stat(model)
	if !strings.HasPrefix(mode, "rules") && (strings.IndexFunc(model, func(r rune) bool { return r > 0x7f }) >= 0 || err != nil || mode == "badmodel") {
		json.NewEncoder(os.Stdout).Encode(map[string]string{"error": "failed to read GGUF: " + model})
		os.Exit(1)
	}
	if mode == "noavx2" && name == "pf-serve" {
		os.Exit(132)
	}
	if mode == "noload" || mode == "novulkan" && name == "pf-serve-vulkan" {
		json.NewEncoder(os.Stdout).Encode(map[string]string{"error": "can't load " + mode})
		os.Exit(1)
	}
	switch {
	case mode == "loaddies":
		fmt.Fprintln(os.Stderr, "ggml_backend_alloc_buffer: failed to allocate 2.31 GB")
		os.Exit(4)
	case strings.HasPrefix(mode, "gpulostload") && gpu:
		// as pf-serve-vulkan on Windows (MinGW) ends with it
		fmt.Fprintln(os.Stderr, "terminate called after throwing an instance of 'vk::DeviceLostError'")
		fmt.Fprintln(os.Stderr, "  what():  vk::Device::waitForFences: ErrorDeviceLost")
		if mode == "gpulostloadleft" {
			logf("left %d", startLeft())
		}
		os.Exit(3)
	case mode == "longhello":
		fmt.Println(strings.Repeat("x", maxHelloLine+1))
		time.Sleep(time.Hour)
	case mode == "shuthello":
		os.Stdout.Close()
		time.Sleep(time.Hour)
	}
	if mode == "badhello" {
		fmt.Fprintln(os.Stderr, "no kernel for this device")
		fmt.Println("hello")
		time.Sleep(time.Hour)
	}
	if mode == "loadhang" || mode == "rulesloadhang" || mode == "gpuloadhang" && gpu {
		time.Sleep(time.Hour)
	}
	id := device
	if !gpu {
		id = ""
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"device": device, "id": id, "gpu": gpu, "ms": 7})
	in := bufio.NewReader(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	u32 := func() (uint32, error) {
		var b [4]byte
		_, err := io.ReadFull(in, b[:])
		return binary.LittleEndian.Uint32(b[:]), err
	}
	put := func(v any) { binary.Write(out, binary.LittleEndian, v) }
	for {
		n, err := u32()
		if err != nil {
			if mode == "rulesstubborn" {
				time.Sleep(time.Hour)
			}
			os.Exit(0) // stdin ended: magpie let it go
		}
		texts := make([]string, n)
		for i := range texts {
			l, _ := u32()
			b := make([]byte, l)
			io.ReadFull(in, b)
			texts[i] = string(b)
		}
		logf("request %d %q", n, texts)
		// nth: which request of the test this is on the GPU, counted
		// across the pf-serves the test starts
		nth := 0
		if p := os.Getenv(fakeLog); p != "" && gpu {
			for nth = 1; ; nth++ {
				f, err := os.OpenFile(fmt.Sprintf("%s.gpu%d", p, nth), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
				if err == nil {
					f.Close()
					break
				}
			}
		}
		once := strings.HasSuffix(mode, "once") && nth == 1
		switch {
		case mode == "gpudies" && gpu, mode == "gpudiestwice" && gpu && nth <= 2:
			fmt.Fprintln(os.Stderr, "ggml_metal: device lost")
			os.Exit(3)
		case mode == "gpudiesleft" && gpu:
			fmt.Fprintln(os.Stderr, "ggml_metal: device lost")
			logf("left %d", startLeft())
			os.Exit(3)
		case mode == "gpulostidle" && nth == 2:
			// as pf-serve-vulkan on Windows (MinGW) ends with it
			fmt.Fprintln(os.Stderr, "terminate called after throwing an instance of 'vk::DeviceLostError'")
			fmt.Fprintln(os.Stderr, "  what():  vk::Device::waitForFences: ErrorDeviceLost")
			os.Exit(3)
		case mode == "hang", mode == "gpuhang" && gpu, mode == "gpuhangonce" && once:
			time.Sleep(time.Hour)
		case mode == "asserts":
			fmt.Fprintln(os.Stderr, "ggml_metal_library_compile_pipeline: compiling pipeline: base = 'kernel_add_id'")
			fmt.Fprintln(os.Stderr, "/ggml/src/ggml-metal/ggml-metal-ops.cpp:1234: GGML_ASSERT(ne00 % 4 == 0) failed")
			os.Exit(3)
		case mode == "slow":
			time.Sleep(300 * time.Millisecond)
		}
		put(uint32(0))
		for _, t := range texts {
			var at []int
			for i := 0; ; {
				j := strings.Index(t[i:], "Alice")
				if j < 0 {
					break
				}
				at = append(at, i+j)
				i += j + 5
			}
			put(uint32(len(at)))
			label := "private_person"
			if v := os.Getenv(fakeLabel); v != "" {
				label = v
			}
			for _, a := range at {
				put(int32(a))
				put(int32(a + 5))
				put(float32(0.98))
				put(uint8(len(label)))
				out.WriteString(label)
			}
		}
		out.Flush()
		if mode == "rulesonce" {
			os.Exit(0)
		}
		if mode == "rulesoncewait" {
			time.Sleep(500 * time.Millisecond)
			os.Exit(0)
		}
	}
}

// startLeft starts a process that outlives the stand-in and holds its
// stderr, and answers its pid (serve_left_other_test.go).
var startLeft func() int

// fakeInstall puts the stand-in where pf-serve goes (and as
// pf-serve-vulkan too, with vulkan), and a model file, in a folder of the
// test's own; it gives the file the stand-in logs to.
func fakeInstall(t *testing.T, mode string, vulkan bool) string {
	t.Helper()
	return fakeInstallAt(t, mode, vulkan, t.TempDir())
}

// fakeInstallAt is fakeInstall in folder d.
func fakeInstallAt(t *testing.T, mode string, vulkan bool, d string) string {
	t.Helper()
	upgrades.Wait() // one started before reads dir
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	was, wasSize, wasIdle := dir, modelSize, idleAfter
	dir, modelSize = func() string { return d }, 4
	t.Cleanup(func() {
		Stop()
		// a request Stop failed lets its turn go
		turn <- struct{}{}
		<-turn
		upgrades.Wait()
		disk.mu.Lock()
		if disk.timer != nil && disk.timer.Stop() {
			disk.saves.Done()
		}
		disk.timer = nil
		disk.loaded = ""
		disk.mu.Unlock()
		disk.saves.Wait() // a write under way reads dir
		srv.mu.Lock()
		srv.cpu, srv.gpuLost, srv.failed = false, "", ""
		srv.gpuFails, srv.gpuAgain = 0, time.Time{}
		srv.lastErr, srv.fails, srv.retryAt = nil, 0, time.Time{}
		srv.mu.Unlock()
		cache.mu.Lock()
		cache.reset()
		cache.mu.Unlock()
		dir, modelSize, idleAfter = was, wasSize, wasIdle
	})
	if err := os.WriteFile(modelPath(), []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(serveDir(), 0o755)
	names := []string{"pf-serve"}
	if vulkan {
		names = append(names, "pf-serve-vulkan")
	}
	for _, n := range names {
		if err := os.WriteFile(exe(n), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(d, "fake.log")
	t.Setenv(fakeVar, mode)
	t.Setenv(fakeLog, log)
	return log
}

// gpuInstall is fakeInstall with a GPU's pf-serve to start first:
// macOS's own, which runs on Metal, or elsewhere pf-serve-vulkan, as a
// computer with no Vulkan loader has none (#3741: these tests took
// macOS's for every system, and were red on Linux). It answers the line
// the stand-in logs as it starts there.
func gpuInstall(t *testing.T, mode string) (log, gpuStart string) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		return fakeInstall(t, mode, false), "start pf-serve MTL0"
	}
	return fakeInstall(t, mode, true), "start pf-serve-vulkan MTL0"
}

// fakeLines are the lines the stand-in logged that start with prefix.
func fakeLines(t *testing.T, log, prefix string) []string {
	t.Helper()
	b, _ := os.ReadFile(log)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return out
}
