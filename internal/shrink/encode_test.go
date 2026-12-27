package shrink

import (
	"bytes"
	"encoding/binary"
	"image"
	"math"
	"math/bits"
)

// encode writes img (4:4:4) as a baseline JPEG with its colours one sample
// to hs×vs pixels and a restart marker after every so many units, which
// image/jpeg's encoder, always 2×2 and none, doesn't.
func encode(img *image.YCbCr, hs, vs, every int) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	var out bytes.Buffer
	part := func(marker byte, b ...byte) {
		out.Write([]byte{0xff, marker})
		binary.Write(&out, binary.BigEndian, uint16(len(b)+2))
		out.Write(b)
	}
	out.Write([]byte{0xff, 0xd8})
	part(0xe0, append([]byte("JFIF\x00"), 1, 1, 0, 0, 1, 0, 1, 0, 0)...)
	quant := make([]byte, 65)
	for i := range 64 {
		quant[1+i] = byte(3 + i/6)
	}
	part(0xdb, quant...)
	part(0xc0, 8, byte(h>>8), byte(h), byte(w>>8), byte(w), 3,
		1, byte(hs<<4|vs), 0, 2, 0x11, 0, 3, 0x11, 0)
	if every > 0 {
		part(0xdd, byte(every>>8), byte(every))
	}
	// the first 200 codes are 8 bits long, the others 12
	codes := func(class byte, values []byte) (code [256]uint32, length [256]uint) {
		counts := make([]byte, 16)
		n := uint32(0)
		short := min(len(values), 200)
		for i, v := range values {
			if i == short {
				n <<= 4
			}
			if i < short {
				length[v], counts[7] = 8, counts[7]+1
			} else {
				length[v], counts[11] = 12, counts[11]+1
			}
			code[v] = n
			n++
		}
		part(0xc4, append(append([]byte{class << 4}, counts...), values...)...)
		return
	}
	var dcValues, acValues []byte
	for i := range 12 {
		dcValues = append(dcValues, byte(i))
	}
	acValues = append(acValues, 0x00, 0xf0)
	for size := 1; size <= 10; size++ {
		for run := range 16 {
			acValues = append(acValues, byte(run<<4|size))
		}
	}
	// with some that are never used, for the 30 commonest to have the long
	// codes, which a reader's first table doesn't hold
	for v := 0; len(acValues) < 240; v++ {
		if v&0xf > 10 {
			acValues = append(acValues, byte(v))
		}
	}
	acValues = append(acValues[30:], acValues[:30]...)
	dcCode, dcLen := codes(0, dcValues)
	acCode, acLen := codes(1, acValues)
	part(0xda, 3, 1, 0, 2, 0, 3, 0, 0, 63, 0)

	var acc uint64
	var have uint
	put := func(v uint32, n uint) {
		acc, have = acc<<n|uint64(v), have+n
		for have >= 8 {
			b := byte(acc >> (have - 8))
			out.WriteByte(b)
			if b == 0xff {
				out.WriteByte(0)
			}
			have -= 8
		}
	}
	flush := func() {
		if have > 0 {
			put(1<<(8-have)-1, 8-have)
		}
	}
	number := func(v int) (bitsOf uint32, n uint) {
		n = uint(bits.Len(uint(max(v, -v))))
		if v < 0 {
			v += 1<<n - 1
		}
		return uint32(v), n
	}
	var cos [8][8]float64
	for u := range 8 {
		for x := range 8 {
			cos[u][x] = math.Cos(float64(2*x+1) * float64(u) * math.Pi / 16)
			if u == 0 {
				cos[u][x] /= math.Sqrt2
			}
		}
	}
	var last [3]int
	block := func(c int, at func(x, y int) float64) {
		var px, half [8][8]float64
		for y := range 8 {
			for x := range 8 {
				px[y][x] = at(x, y) - 128
			}
		}
		for y := range 8 {
			for u := range 8 {
				for x := range 8 {
					half[y][u] += px[y][x] * cos[u][x] / 2
				}
			}
		}
		var co [64]int
		for i, n := range zigzagOf() {
			v, u := n/8, n%8
			sum := 0.0
			for y := range 8 {
				sum += half[y][u] * cos[v][y] / 2
			}
			co[i] = int(math.Round(sum / float64(quant[1+i])))
		}
		v, n := number(co[0] - last[c])
		last[c] = co[0]
		put(dcCode[n], dcLen[n])
		put(v, n)
		run := 0
		for i := 1; i < 64; i++ {
			if co[i] == 0 {
				run++
				continue
			}
			for ; run > 15; run -= 16 {
				put(acCode[0xf0], acLen[0xf0])
			}
			v, n := number(co[i])
			s := run<<4 | int(n)
			put(acCode[s], acLen[s])
			put(v, n)
			run = 0
		}
		if run > 0 {
			put(acCode[0], acLen[0])
		}
	}
	sample := func(plane []byte, sx, sy int) func(bx, by int) func(x, y int) float64 {
		return func(bx, by int) func(x, y int) float64 {
			return func(x, y int) float64 {
				sum := 0
				for j := range sy {
					for i := range sx {
						px, py := min(w-1, (bx*8+x)*sx+i), min(h-1, (by*8+y)*sy+j)
						sum += int(plane[py*img.YStride+px])
					}
				}
				return float64(sum) / float64(sx*sy)
			}
		}
	}
	light, cb, cr := sample(img.Y, 1, 1), sample(img.Cb, hs, vs), sample(img.Cr, hs, vs)
	across, down := (w+8*hs-1)/(8*hs), (h+8*vs-1)/(8*vs)
	for n := range across * down {
		if every > 0 && n > 0 && n%every == 0 {
			flush()
			out.Write([]byte{0xff, 0xd0 + byte(n/every-1)%8})
			last = [3]int{}
		}
		ux, uy := n%across, n/across
		for y := range vs {
			for x := range hs {
				block(0, light(ux*hs+x, uy*vs+y))
			}
		}
		block(1, cb(ux, uy))
		block(2, cr(ux, uy))
	}
	flush()
	out.Write([]byte{0xff, 0xd9})
	return out.Bytes()
}

// zigzagOf is the order a block's numbers are written in, each its place in
// the block: along the diagonals, up one and down the next.
func zigzagOf() (order [64]int) {
	i := 0
	for d := range 15 {
		for k := range 8 {
			y := k
			if d%2 == 0 {
				y = d - k
			}
			if x := d - y; x >= 0 && x < 8 && y >= 0 && y < 8 {
				order[i] = y*8 + x
				i++
			}
		}
	}
	return
}
