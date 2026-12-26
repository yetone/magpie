//go:build windows && (amd64 || arm64)

package levelzero

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A Level Zero driver made of Go callbacks (syscall.NewCallback), reached
// through the same zeCall and SyscallN the real ze_loader.dll is, that
// keeps the rules Intel's driver crashed on in #9335: an object is used or
// destroyed only while it lives, a command list goes before the graph
// appended to it, a graph before the memory its arguments point at,
// everything before its context, and nothing while the queue still runs.
// Each broken rule is a fault, where the real driver read freed memory.

type fakeZe struct {
	mu       sync.Mutex
	next     uintptr
	live     map[uintptr]string  // handle or memory: what it is
	ctxOf    map[uintptr]uintptr // object: its context
	appended map[uintptr]uintptr // command list: the graph appended to it
	args     map[uintptr]map[uintptr]uintptr
	mem      map[uintptr][]float32
	running  map[uintptr]bool // queue: executing, not yet synchronized
	faults   []string
	destroys []string

	compileResult uintptr
	returnGraph   bool
	builds        []string

	allocs    int
	failAlloc int           // the nth zeMemAllocHost fails (1-based), 0 none
	syncHeld  chan struct{} // closed by Synchronize when it begins to wait
	syncHold  chan struct{} // Synchronize waits for it while non-nil
}

const fakeS, fakeH, fakeK = 4, 3, 2

var (
	fakeMu  sync.Mutex
	fake    *fakeZe
	fakeFns struct {
		once sync.Once
		d    driverState
		ddi  zeGraphDDI
	}
)

func cur() *fakeZe {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return fake
}

// at is the memory at the address p a callback was given.
func at[T any](p uintptr) *T { return (*T)(*(*unsafe.Pointer)(unsafe.Pointer(&p))) }

func (f *fakeZe) fault(format string, a ...any) {
	f.faults = append(f.faults, fmt.Sprintf(format, a...))
}

func (f *fakeZe) make(kind string, ctx uintptr) uintptr {
	f.next += 0x10
	h := 0x40000000 + f.next
	f.live[h] = kind
	if ctx != 0 {
		f.ctxOf[h] = ctx
	}
	return h
}

func (f *fakeZe) use(h uintptr, kind, call string) bool {
	if f.live[h] != kind {
		f.fault("%s on a %s %#x that isn't live", call, kind, h)
		return false
	}
	return true
}

func (f *fakeZe) busy(h uintptr, what string) {
	for q, r := range f.running {
		if r && f.ctxOf[q] == f.ctxOf[h] {
			f.fault("%s destroyed while queue %#x still runs", what, q)
		}
	}
}

func (f *fakeZe) destroy(h uintptr, kind, call string) uintptr {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.use(h, kind, call) {
		return 0x78000004 // ZE_RESULT_ERROR_INVALID_NULL_HANDLE, near enough
	}
	switch kind {
	case "graph":
		for l, g := range f.appended {
			if g == h && f.live[l] == "list" {
				f.fault("graph %#x destroyed before command list %#x, which has it appended", h, l)
			}
		}
		f.busy(h, "graph")
	case "list":
		if g := f.appended[h]; g != 0 && f.live[g] != "graph" {
			f.fault("command list %#x destroyed after its graph %#x", h, g)
		}
		f.busy(h, "command list")
	case "queue":
		if f.running[h] {
			f.fault("queue %#x destroyed while it runs", h)
		}
	case "context":
		for o, c := range f.ctxOf {
			if c == h && f.live[o] != "" {
				f.fault("context %#x destroyed before its %s %#x", h, f.live[o], o)
			}
		}
	}
	delete(f.live, h)
	f.destroys = append(f.destroys, kind)
	return 0
}

func newFake() *fakeZe {
	return &fakeZe{
		live: map[uintptr]string{}, ctxOf: map[uintptr]uintptr{}, appended: map[uintptr]uintptr{},
		args: map[uintptr]map[uintptr]uintptr{}, mem: map[uintptr][]float32{}, running: map[uintptr]bool{},
	}
}

// useFake points the package's driver at the fake for the test.
func useFake(t *testing.T) *fakeZe {
	t.Helper()
	fakeFns.once.Do(func() {
		cb := syscall.NewCallback
		d := &fakeFns.d
		d.zeContextCreate = cb(func(drvH, desc, out uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			*at[uintptr](out) = f.make("context", 0)
			return 0
		})
		d.zeContextDestroy = cb(func(h uintptr) uintptr { return cur().destroy(h, "context", "zeContextDestroy") })
		d.zeCommandQueueCreate = cb(func(ctx, dev, desc, out uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.use(ctx, "context", "zeCommandQueueCreate") {
				return 1
			}
			*at[uintptr](out) = f.make("queue", ctx)
			return 0
		})
		d.zeCommandQueueDestroy = cb(func(h uintptr) uintptr { return cur().destroy(h, "queue", "zeCommandQueueDestroy") })
		d.zeCommandListCreate = cb(func(ctx, dev, desc, out uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.use(ctx, "context", "zeCommandListCreate") {
				return 1
			}
			*at[uintptr](out) = f.make("list", ctx)
			return 0
		})
		d.zeCommandListDestroy = cb(func(h uintptr) uintptr { return cur().destroy(h, "list", "zeCommandListDestroy") })
		d.zeCommandListClose = cb(func(h uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			f.use(h, "list", "zeCommandListClose")
			return 0
		})
		d.zeCommandListReset = cb(func(h uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			f.use(h, "list", "zeCommandListReset")
			delete(f.appended, h)
			return 0
		})
		d.zeCommandQueueExecuteCommandLists = cb(func(q, n, lists, fence uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.use(q, "queue", "zeCommandQueueExecuteCommandLists") {
				return 1
			}
			l := *at[uintptr](lists)
			if !f.use(l, "list", "zeCommandQueueExecuteCommandLists") {
				return 1
			}
			if g := f.appended[l]; g != 0 {
				if !f.use(g, "graph", "executing a command list") {
					return 1
				}
				x, out := f.mem[f.args[g][0]], f.mem[f.args[g][2]]
				for i := range out {
					out[i] = x[0] + float32(i)
				}
			}
			f.running[q] = true
			return 0
		})
		d.zeCommandQueueSynchronize = cb(func(q, timeout uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			f.use(q, "queue", "zeCommandQueueSynchronize")
			held, hold := f.syncHeld, f.syncHold
			if f.running[q] && hold != nil {
				f.syncHeld, f.syncHold = nil, nil
			} else {
				hold = nil
			}
			f.mu.Unlock()
			if hold != nil {
				close(held)
				<-hold
			}
			f.mu.Lock()
			f.running[q] = false
			f.mu.Unlock()
			return 0
		})
		d.zeMemAllocHost = cb(func(ctx, desc, size, align, out uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.use(ctx, "context", "zeMemAllocHost") {
				return 1
			}
			f.allocs++
			if f.allocs == f.failAlloc {
				return 0x70000002 // ZE_RESULT_ERROR_OUT_OF_HOST_MEMORY
			}
			b := make([]float32, size/4)
			p := uintptr(unsafe.Pointer(&b[0]))
			f.mem[p] = b
			f.live[p] = "memory"
			f.ctxOf[p] = ctx
			*at[*float32](out) = &b[0]
			return 0
		})
		d.zeMemFree = cb(func(ctx, p uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			if !f.use(ctx, "context", "zeMemFree") {
				f.mu.Unlock()
				return 1
			}
			for g, a := range f.args {
				for _, mp := range a {
					if mp == p && f.live[g] == "graph" {
						f.fault("memory %#x freed while graph %#x has it as an argument", p, g)
					}
				}
			}
			f.mu.Unlock()
			return cur().destroy(p, "memory", "zeMemFree")
		})

		g := &fakeFns.ddi
		g.pfnCreate = cb(func(ctx, dev, desc, out uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.use(ctx, "context", "pfnCreate") {
				return 1
			}
			if d := at[zeGraphDesc](desc); d.format == zeGraphFormatNGraphLite {
				f.builds = append(f.builds, windows.BytePtrToString(d.pBuildFlags))
				if f.returnGraph {
					*at[uintptr](out) = f.make("graph", ctx)
				}
				return f.compileResult
			}
			h := f.make("graph", ctx)
			f.args[h] = map[uintptr]uintptr{}
			*at[uintptr](out) = h
			return 0
		})
		g.pfnDestroy = cb(func(h uintptr) uintptr { return cur().destroy(h, "graph", "pfnDestroy") })
		g.pfnGetProperties = cb(func(h, props uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			f.use(h, "graph", "pfnGetProperties")
			at[zeGraphProperties](props).numGraphArgs = 3
			return 0
		})
		g.pfnGetArgumentProperties = cb(func(h, i, props uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			f.use(h, "graph", "pfnGetArgumentProperties")
			ap := at[zeGraphArgumentProperties](props)
			ap.devicePrecision = zeGraphPrecFP32
			switch i {
			case 0:
				copy(ap.name[:], "x\x00")
				ap.argType, ap.dims = zeGraphArgInput, [5]uint32{1, fakeS, fakeH}
			case 1:
				copy(ap.name[:], "mask\x00")
				ap.argType, ap.dims = zeGraphArgInput, [5]uint32{1, 1, 1, fakeS}
			default:
				copy(ap.name[:], "logits\x00")
				ap.argType, ap.dims = zeGraphArgOutput, [5]uint32{1, fakeS, fakeK}
			}
			return 0
		})
		g.pfnGraphInitialize = cb(func(h uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			f.use(h, "graph", "pfnGraphInitialize")
			return 0
		})
		g.pfnSetArgumentValue = cb(func(h, i, p uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.use(h, "graph", "pfnSetArgumentValue") {
				f.args[h][i] = p
			}
			return 0
		})
		g.pfnAppendGraphExecute = cb(func(l, h, a, b, c, d uintptr) uintptr {
			f := cur()
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.use(l, "list", "pfnAppendGraphExecute") && f.use(h, "graph", "pfnAppendGraphExecute") {
				f.appended[l] = h
			}
			return 0
		})
		d.ddi = g
		d.extVer = 1<<16 | 8
		d.found = true
		d.hDriver, d.hDevice = 0x1000, 0x2000
		d.info.Device = "fake NPU"
	})
	drvOnce.Do(func() {}) // the real loader isn't probed
	was := drv
	drv = fakeFns.d
	f := newFake()
	fakeMu.Lock()
	fake = f
	fakeMu.Unlock()
	t.Cleanup(func() { drv = was })
	return f
}

func fakeBlob(t *testing.T) string {
	t.Helper()
	blob := make([]byte, 64)
	sum := sha256.Sum256(blob)
	data := append(append(append([]byte{}, blobMagic[:]...), sum[:]...), blob...)
	path := filepath.Join(t.TempDir(), "fake.blob")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func (f *fakeZe) check(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.faults {
		t.Error(e)
	}
}

func (f *fakeZe) leftLive() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, k := range f.live {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Close destroys every object once, each before the one it refers to, and
// a Run after it is ErrClosed, with no call into the driver.
func TestCloseDestroysInOrderOnce(t *testing.T) {
	f := useFake(t)
	m, err := Open(fakeBlob(t), fakeS, fakeH, fakeK)
	if err != nil {
		t.Fatal(err)
	}
	x := make([]float32, fakeS*fakeH)
	x[0] = 5
	out := make([]float32, fakeS*fakeK)
	err = m.Run(out, x, make([]float32, fakeS), fakeS, fakeH, fakeK)
	if err != nil || out[0] != 5 || out[3] != 8 {
		t.Fatalf("Run = %v, %v", out, err)
	}
	m.Close()
	m.Close()
	if left := f.leftLive(); len(left) != 0 {
		t.Errorf("left live after Close: %v", left)
	}
	want := []string{"list", "queue", "graph", "memory", "memory", "memory", "context"}
	if !slices.Equal(f.destroys, want) {
		t.Errorf("destroyed %v, want %v", f.destroys, want)
	}
	if err := m.Run(out, x, make([]float32, fakeS), fakeS, fakeH, fakeK); !errors.Is(err, ErrClosed) {
		t.Errorf("Run after Close: %v, want ErrClosed", err)
	}
	f.check(t)
}

// Open that fails halfway destroys what it made in the same order.
func TestFailedOpenDestroysInOrder(t *testing.T) {
	f := useFake(t)
	f.failAlloc = 3
	if _, err := Open(fakeBlob(t), fakeS, fakeH, fakeK); err == nil || !strings.Contains(err.Error(), "logits") {
		t.Fatalf("Open = %v, want the logits allocation's failure", err)
	}
	if left := f.leftLive(); len(left) != 0 {
		t.Errorf("left live: %v", left)
	}
	f.check(t)
}

// Close while a Run is on the NPU waits for it: nothing is destroyed under
// a queue that runs.
func TestCloseWaitsForRun(t *testing.T) {
	f := useFake(t)
	m, err := Open(fakeBlob(t), fakeS, fakeH, fakeK)
	if err != nil {
		t.Fatal(err)
	}
	held, hold := make(chan struct{}), make(chan struct{})
	f.mu.Lock()
	f.syncHeld, f.syncHold = held, hold
	f.mu.Unlock()
	ran := make(chan error, 1)
	go func() {
		err := m.Run(make([]float32, fakeS*fakeK), make([]float32, fakeS*fakeH), make([]float32, fakeS), fakeS, fakeH, fakeK)
		ran <- err
	}()
	<-held // the Run is in zeCommandQueueSynchronize
	closed := make(chan struct{})
	go func() {
		m.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Error("Close returned while a Run was on the NPU")
	case <-time.After(100 * time.Millisecond):
	}
	f.mu.Lock()
	n := len(f.destroys)
	f.mu.Unlock()
	if n != 0 {
		t.Errorf("%d objects destroyed while a Run was on the NPU", n)
	}
	close(hold)
	if err := <-ran; err != nil {
		t.Errorf("Run: %v", err)
	}
	<-closed
	if left := f.leftLive(); len(left) != 0 {
		t.Errorf("left live after Close: %v", left)
	}
	f.check(t)
}

// Models let go without Close, collected again and again, never reach the
// driver from the garbage collector (#9335: the GC's cleanup destroyed the
// graph, then its command list, and Intel's driver faulted).
func TestCollectedModelsCallNoDriver(t *testing.T) {
	f := useFake(t)
	path := fakeBlob(t)
	const n = 20
	gone := make(chan struct{}, n)
	for range n {
		m, err := Open(path, fakeS, fakeH, fakeK)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Run(make([]float32, fakeS*fakeK), make([]float32, fakeS*fakeH), make([]float32, fakeS), fakeS, fakeH, fakeK); err != nil {
			t.Fatal(err)
		}
		runtime.AddCleanup(m, func(struct{}) { gone <- struct{}{} }, struct{}{})
	}
	deadline := time.Now().Add(30 * time.Second)
	for seen := 0; seen < n; {
		runtime.GC()
		select {
		case <-gone:
			seen++
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d models were collected", seen, n)
		}
	}
	// the models' own cleanups, were there any, ran on the cycles above or
	// run on these
	for range 20 {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	f.mu.Lock()
	d := slices.Clone(f.destroys)
	f.mu.Unlock()
	if len(d) != 0 {
		t.Errorf("the garbage collector destroyed %d driver objects: %v", len(d), d)
	}
	f.check(t)
}

func TestCompileRetriesInvalidArgumentWithLayouts(t *testing.T) {
	for _, tc := range []struct {
		name        string
		result      uintptr
		calls       int
		returnGraph bool
	}{
		{"invalid argument", 0x78000004, 2, false},
		{"invalid argument with graph", 0x78000004, 1, true},
		{"device lost", 0x70000001, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := useFake(t)
			f.compileResult = tc.result
			f.returnGraph = tc.returnGraph
			// Reject every attempt so a second rejection has to reach the CPU fallback.
			if _, err := Compile([]byte("ir")); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%#x", tc.result)) {
				t.Fatalf("Compile error = %v", err)
			}
			if len(f.builds) != tc.calls || strings.Contains(f.builds[0], "_layouts") {
				t.Fatalf("builds = %q", f.builds)
			}
			if tc.calls == 2 {
				for _, flag := range []string{`--inputs_layouts="x:CHW mask:NCHW"`, `--outputs_layouts="logits:CHW"`} {
					if !strings.Contains(f.builds[1], flag) {
						t.Errorf("missing %s in %q", flag, f.builds[1])
					}
				}
			}
			f.check(t)
			if live := f.leftLive(); len(live) != 0 {
				t.Errorf("still live: %v", live)
			}
		})
	}
}
