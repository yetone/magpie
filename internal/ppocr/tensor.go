package ppocr

import (
	"runtime"
	"sync"
)

// Tensor is a dense row-major array: float32 values, or int64 ones when
// Int (the shapes and indices a graph computes for itself).
type Tensor struct {
	Shape []int
	F     []float32
	I     []int64
	Int   bool
}

func newTensor(shape ...int) *Tensor {
	return &Tensor{Shape: shape, F: make([]float32, count(shape))}
}

func count(shape []int) int {
	n := 1
	for _, d := range shape {
		n *= d
	}
	return n
}

func (t *Tensor) len() int {
	if t.Int {
		return len(t.I)
	}
	return len(t.F)
}

// ints is an int tensor's values, or a float one's rounded.
func (t *Tensor) ints() []int64 {
	if t.Int {
		return t.I
	}
	out := make([]int64, len(t.F))
	for i, f := range t.F {
		out[i] = int64(f)
	}
	return out
}

// workers is how many goroutines one op splits its work over.
var workers = runtime.GOMAXPROCS(0)

// parallel calls f over [0, n) split into contiguous ranges, on up to
// workers goroutines, when the work (cost units each) is worth the split.
func parallel(n, cost int, f func(lo, hi int)) {
	w := workers
	if w > n {
		w = n
	}
	if total := n * cost; total < 1<<15 || w <= 1 {
		if n > 0 {
			f(0, n)
		}
		return
	} else if most := total >> 14; w > most {
		w = most
	}
	var wg sync.WaitGroup
	step := (n + w - 1) / w
	for lo := 0; lo < n; lo += step {
		hi := min(lo+step, n)
		wg.Add(1)
		go func() {
			defer wg.Done()
			f(lo, hi)
		}()
	}
	wg.Wait()
}
