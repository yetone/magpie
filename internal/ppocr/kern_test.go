package ppocr

import (
	"math/rand/v2"
	"testing"
)

// TestKernMatchesGo holds the kernel in use (assembly where the CPU has
// it) to the Go one, at depths up to a block's, over a C wider than a tile.
func TestKernMatchesGo(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, k := range []int{1, 2, 3, 7, 64, 255, 256} {
		a := make([]float32, mr*k)
		b := make([]float32, nr*k)
		for i := range a {
			a[i] = r.Float32()*2 - 1
		}
		for i := range b {
			b[i] = r.Float32()*2 - 1
		}
		const ldc = 37
		c1 := make([]float32, (mr-1)*ldc+nr+5)
		for i := range c1 {
			c1[i] = r.Float32()
		}
		c2 := append([]float32(nil), c1...)
		kern(a, b, c1, k, ldc)
		kernGo(a, b, c2, k, ldc)
		for i := range c1 {
			if d := c1[i] - c2[i]; d > 1e-4 || d < -1e-4 {
				t.Fatalf("k=%d: c[%d] = %v, want %v", k, i, c1[i], c2[i])
			}
		}
	}
}
