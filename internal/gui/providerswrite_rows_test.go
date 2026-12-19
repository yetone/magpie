package gui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"unsafe"
)

const rowsWriteAllocEnv = "MAGPIE_TEST_ROWS_WRITE_ALLOC"

// Writing the Providers page's answer took what is kept of it
// (keptProviders) with every row still in it, a copy of each
// providerJSON, and threw the copy away at once: rows are encoded one by
// one below it. Each row kept without its proxy or headers was copied
// again, to the heap, for the kept copy's encoder. The rows are taken out
// first now, and one copy serves every such row.
func TestProvidersWriteCopiesNoRow(t *testing.T) {
	if raceOn {
		t.Skip("-race: sync.Pool drops what it holds, so allocations are not what a build allocates")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), self, "-test.run=^$", "-test.count=1")
	cmd.Env = append(os.Environ(), rowsWriteAllocEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("allocating the answer in its own process: %v\n%s", err, out)
	}
}

// Measure before the package's fixtures and background tasks start.
func rowsWriteAllocChild() int {
	const n = 400
	s := providersJSON{Movable: []string{"x"}, Presets: []presetJSON{}}
	for i := range n {
		p := providerJSON{ID: fmt.Sprintf("p%d", i), Name: "R", Chat: "https://a.example/v1"}
		if i%2 == 0 {
			p.Proxy = "socks5://127.0.0.1:1080" // kept without it: a row of its own for the kept copy
		}
		s.Providers = append(s.Providers, p)
	}
	writeProvidersJSON(&sinkWriter{}, s) // json's encoders, warmed
	const runs = 5
	var all uint64
	for range runs {
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		writeProvidersJSON(&sinkWriter{}, s)
		runtime.ReadMemStats(&m1)
		all += m1.TotalAlloc - m0.TotalAlloc
	}
	row := int(unsafe.Sizeof(providerJSON{}))
	per := int(all) / runs
	fmt.Fprintf(os.Stderr, "ROWSWRITE %d bytes a write of %d rows (a row is %d bytes)\n", per, n, row)
	// a copy of the rows alone is n rows' size
	if per >= n*row/2 {
		fmt.Fprintf(os.Stderr, "writing %d rows allocated %d bytes, want under half a copy of them (%d)\n", n, per, n*row/2)
		return 1
	}
	return 0
}
