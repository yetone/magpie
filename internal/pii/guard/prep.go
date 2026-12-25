package guard

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"unsafe"
)

// The matmuls read each column of a weight matrix as one run of k bytes;
// the ONNX file keeps them by row. Laid out once, they are written beside
// the model (path + ".prep") and mapped read-only from then on, so the
// ~22 MB of them aren't held on the heap. The file is checked whole on
// every load: its CRC, and the CRC of the weights it was made from.
//
// The file: prepMagic, the matrices' count, the source's CRC, the body's
// CRC, each matrix's k and n (uint32s, little-endian), then from
// prepAlign on, each matrix's w and then its column sums (int32s), each
// at a multiple of prepAlign. Where the matrices are packed (pack.go)
// prepMagic is prepPacked.

const (
	prepMagic  = "magpie guard w1\n"
	prepPacked = "magpie guard w2\n"
	prepAlign  = 64
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func alignUp(n int) int { return (n + prepAlign - 1) &^ (prepAlign - 1) }

// mats are nt's weight matrices, in the order the file has them.
func (nt *net) mats() []*qmat {
	var ms []*qmat
	for i := range nt.layers {
		l := &nt.layers[i]
		ms = append(ms, &l.qkv, &l.attnOut, &l.up, &l.down)
	}
	if nt.cls.k*nt.cls.n > 0 {
		ms = append(ms, &nt.cls)
	}
	return ms
}

// prepLayout is the header for ms and where each matrix's w and sums
// start, and the file's length.
func prepLayout(ms []*qmat, srcCRC uint32) (head []byte, offs []int, size int) {
	magic := prepMagic
	for _, m := range ms {
		if m.packed {
			magic = prepPacked
		}
	}
	head = append([]byte(magic), make([]byte, 12)...)
	binary.LittleEndian.PutUint32(head[16:], uint32(len(ms)))
	binary.LittleEndian.PutUint32(head[20:], srcCRC)
	for _, m := range ms {
		head = binary.LittleEndian.AppendUint32(head, uint32(m.k))
		head = binary.LittleEndian.AppendUint32(head, uint32(m.n))
	}
	at := alignUp(len(head))
	for _, m := range ms {
		offs = append(offs, at)
		at = alignUp(at + m.k*m.width())
		at = alignUp(at + 4*m.n)
	}
	return head, offs, at
}

// fillMats sets each m's w and sum from its src, from the file at path
// when it was made from the same weights, else laying them out and
// writing it. With no file to map, they are on the heap.
func fillMats(path string, ms []*qmat) {
	h := crc32.New(castagnoli)
	for _, m := range ms {
		for _, p := range m.src {
			h.Write(p)
		}
		m.packed = packs(m.k)
	}
	head, offs, size := prepLayout(ms, h.Sum32())
	var b []byte
	if mapsFiles {
		if f, ok, _ := readMapped(path); ok && prepOK(f, head, size) {
			b = f
		}
	}
	if b == nil {
		b = make([]byte, size)
		copy(b, head)
		for i, m := range ms {
			layOut(m, b[offs[i]:])
		}
		binary.LittleEndian.PutUint32(b[24:], crc32.Checksum(b[alignUp(len(head)):], castagnoli))
		if mapsFiles && writePrep(path, b) == nil {
			if f, ok, _ := readMapped(path); ok && bytes.Equal(f, b) {
				b = f
			}
		}
	}
	for i, m := range ms {
		at := offs[i]
		m.w = unsafe.Slice((*int8)(unsafe.Pointer(&b[at])), m.k*m.width())
		at = alignUp(at + len(m.w))
		m.sum = make([]int32, m.n)
		for c := range m.sum {
			m.sum[c] = int32(binary.LittleEndian.Uint32(b[at+4*c:]))
		}
		m.src = nil
	}
}

// prepOK says f is the file head describes, whole.
func prepOK(f, head []byte, size int) bool {
	if len(f) != size || !bytes.Equal(f[:24], head[:24]) || !bytes.Equal(f[28:len(head)], head[28:]) {
		return false
	}
	return binary.LittleEndian.Uint32(f[24:]) == crc32.Checksum(f[alignUp(len(head)):], castagnoli)
}

// layOut writes m's columns, each a run of k bytes or packed, into b, all
// zero, and after them the columns' sums. src's parts are [k, n_i] by row,
// side by side.
func layOut(m *qmat, b []byte) {
	sums := make([]int32, m.n)
	c := 0
	for _, p := range m.src {
		pn := len(p) / m.k
		for pc := 0; pc < pn; pc, c = pc+1, c+1 {
			var s int32
			for r := range m.k {
				v := p[r*pn+pc]
				b[m.place(c, r)] = v
				s += int32(int8(v))
			}
			sums[c] = s
		}
	}
	at := alignUp(m.k * m.width())
	for c, s := range sums {
		binary.LittleEndian.PutUint32(b[at+4*c:], uint32(s))
	}
}

// writePrep writes b to path by a rename, so a mapping of the file
// before is never written under.
func writePrep(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".prep-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
