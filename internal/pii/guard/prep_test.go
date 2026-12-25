package guard

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fillMats lays each matrix out by column, with each column's sum, the
// same whether it writes the file, reads it back, or finds it spoiled.
func TestPrepLaysOutWeights(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	mk := func() []*qmat {
		rng = rand.New(rand.NewPCG(1, 2))
		var ms []*qmat
		for _, d := range [][]int{{8, 4, 2}, {16, 3}, {5, 7}} { // k, then the parts' widths
			m := &qmat{k: d[0]}
			for _, pn := range d[1:] {
				p := make([]byte, d[0]*pn)
				for i := range p {
					p[i] = byte(rng.IntN(256))
				}
				m.src = append(m.src, p)
				m.n += pn
			}
			ms = append(ms, m)
		}
		return ms
	}
	want := func(m *qmat) ([]int8, []int32) {
		w, sum := make([]int8, m.k*m.n), make([]int32, m.n)
		c := 0
		for _, p := range m.src {
			pn := len(p) / m.k
			for pc := 0; pc < pn; pc, c = pc+1, c+1 {
				for r := 0; r < m.k; r++ {
					v := int8(p[r*pn+pc])
					w[c*m.k+r] = v
					sum[c] += int32(v)
				}
			}
		}
		return w, sum
	}
	path := filepath.Join(t.TempDir(), "model.onnx.prep")
	check := func(step string) {
		t.Helper()
		ms := mk()
		var ws [][]int8
		var sums [][]int32
		for _, m := range ms {
			w, s := want(m)
			ws, sums = append(ws, w), append(sums, s)
		}
		fillMats(path, ms)
		for i, m := range ms {
			// by column again, where this CPU's kernel has them packed
			var w, buf []int8
			for c := range m.n {
				buf = m.col(c, buf)
				w = append(w, buf...)
			}
			if !slices.Equal(w, ws[i]) || !slices.Equal(m.sum, sums[i]) || m.src != nil {
				t.Fatalf("%s: matrix %d is %v %v, want %v %v", step, i, w, m.sum, ws[i], sums[i])
			}
		}
	}
	check("written")
	if _, err := os.Stat(path); mapsFiles && err != nil {
		t.Fatal(err)
	}
	check("read back")
	if !mapsFiles {
		return
	}
	b, _ := os.ReadFile(path)
	b[len(b)-100] ^= 1
	if err := os.WriteFile(path+".bad", b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".bad", path); err != nil {
		t.Fatal(err)
	}
	check("spoiled")
	if c, _ := os.ReadFile(path); slices.Equal(c, b) {
		t.Fatal("the spoiled file was kept")
	}
}
