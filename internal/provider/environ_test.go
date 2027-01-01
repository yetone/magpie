package provider

import (
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// environSum, taken by every StampNow, changes with the environment and
// back, and on Windows hashes the system's block in place: os.Environ
// made a string of each variable there, some 60 allocations a stamp, and
// a Grok model list looked at again went over its budget on Windows
// alone. Elsewhere os.Environ's one copy of the list stays.
func TestEnvironSumAllocatesNothing(t *testing.T) {
	t.Setenv("MAGPIE_ENVIRON_SUM_TEST", "a")
	a := environSum()
	if environSum() != a {
		t.Fatal("the same environment summed two ways")
	}
	t.Setenv("MAGPIE_ENVIRON_SUM_TEST", "b")
	if environSum() == a {
		t.Fatal("a changed variable left the sum as it was")
	}
	t.Setenv("MAGPIE_ENVIRON_SUM_TEST", "a")
	if environSum() != a {
		t.Fatal("the variable put back gave another sum")
	}
	want := 1.0
	if runtime.GOOS == "windows" {
		want = 0
	}
	if n := testenv.AllocsPerRun(50, func() { environSum() }); n > want {
		t.Fatalf("a sum allocates %v times, want at most %v", n, want)
	}
}

// BenchmarkEnvironSum is the environment's part of StampNow.
func BenchmarkEnvironSum(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		environSum()
	}
}
