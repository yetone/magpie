package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// presetsAnswer is the Providers page's answer as a user with a few
// providers gets it: the add sheet's presets are most of it.
func presetsAnswer() providersJSON {
	s := providersJSON{Providers: []providerJSON{{ID: "p0", Name: "Relay", Chat: "https://api.example.com/v1", Headers: map[string]string{"X-Key": "k"}}}}
	for i := range 240 {
		s.Presets = append(s.Presets, presetJSON{
			PresetDef: provider.PresetDef{ID: fmt.Sprintf("preset-%d", i), Name: fmt.Sprintf("Preset <%d> & co", i), Icon: "icon", Kind: "relay", Chat: "https://api.example.com/v1", Website: "https://example.com"},
			Added:     i%7 == 0,
			Notes:     map[string]string{"en": "a tagline", "zh": "一句话"},
			Langs:     []string{"en", "zh"},
			New:       i%5 == 0,
		})
	}
	s.Movable = []string{"x"}
	return s
}

// The presets are written and summed as the answer encoded whole has
// them.
func TestProvidersPresetsWrittenAsEncoded(t *testing.T) {
	s := presetsAnswer()
	w := &sinkWriter{keep: true}
	sum, ok := writeProvidersJSON(w, s)
	var want bytes.Buffer
	if err := json.NewEncoder(&want).Encode(s); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.body.Bytes(), want.Bytes()) {
		t.Fatalf("the answer was written as\n%.300s\nwant\n%.300s", w.body.Bytes(), want.Bytes())
	}
	wantSum, err := encodedSum(keptProviders(s))
	if err != nil {
		t.Fatal(err)
	}
	if !ok || sum != wantSum {
		t.Fatalf("summed %x (ok %v), want %x", sum[:4], ok, wantSum[:4])
	}
}

const presetsWriteAllocEnv = "MAGPIE_TEST_PRESETS_WRITE_ALLOC"

// The presets were encoded twice a poll, into the answer and into the
// copy kept of it, each into a buffer grown to their size and copied
// out: six times the answer's size allocated by each poll of a page
// whose answer is mostly presets. Each is encoded alone now, once.
func TestProvidersPresetsEncodedOnce(t *testing.T) {
	if raceOn {
		t.Skip("-race: sync.Pool drops what it holds, so allocations are not what a build allocates")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), self, "-test.run=^$", "-test.count=1")
	cmd.Env = append(os.Environ(), presetsWriteAllocEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("allocating the answer in its own process: %v\n%s", err, out)
	}
}

// Measure before the package's fixtures and background tasks start.
func presetsWriteAllocChild() int {
	s := presetsAnswer()
	w := &sinkWriter{}
	writeProvidersJSON(w, s) // json's encoders, warmed
	size := w.n
	const runs = 5
	var all uint64
	for range runs {
		// polls are seconds apart, and a GC between them empties the
		// pools (twice: a pool keeps a GC's victims once)
		runtime.GC()
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		writeProvidersJSON(&sinkWriter{}, s)
		runtime.ReadMemStats(&m1)
		all += m1.TotalAlloc - m0.TotalAlloc
	}
	// each preset's notes are a map, sorted as it is encoded: what is
	// left is that, not a copy of the list (six times the answer's size
	// when it was encoded twice)
	if per := int(all) / runs; per > 2*size {
		fmt.Fprintf(os.Stderr, "writing a %d-byte answer of presets allocated %d bytes, want under twice its size\n", size, per)
		return 1
	}
	return 0
}
