package shrink

import (
	"encoding/binary"
	"math/bits"
)

// This file reads a baseline JPEG, the kind a browser's screenshot is, at a
// part of its size. Each 8x8 block of the picture is kept as the 64 waves it
// is made of, the slow ones first; a picture k/8 as wide needs only the
// first k by k of them, and k by k samples come out of a block, never the
// 64 a whole decode makes to throw most away.

// maxPixels bounds the picture read: more than any window has.
const maxPixels = 1 << 27

// comp is one of the picture's three planes: its brightness, or one of its
// two colours.
type comp struct {
	id     byte
	h, v   int // how many of its blocks a unit has, across and down
	tq     byte
	dc, ac *huff
	pred   int32

	k      int    // samples kept of a block, each way
	stride int    // samples in a row of plane
	rows   int    // rows of plane
	plane  []byte // the samples
}

// huff is a Huffman table, looked up by the next nine bits, then a bit at
// a time.
type huff struct {
	ok bool
	// fast holds, for each nine bits, what they begin with: the value, and
	// in the low byte how many bits it took; 0 for a longer one
	fast [1 << fastBits]uint16
	vals [256]byte
	// maxCode is the last code of each length, -1 for none; valPtr where
	// its values begin; minCode its first code
	minCode, maxCode, valPtr [17]int32
}

const fastBits = 9

// unzig is where the waves, as the file orders them, are in the block.
var unzig = [64]uint8{
	0, 1, 8, 16, 9, 2, 3, 10,
	17, 24, 32, 25, 18, 11, 4, 5,
	12, 19, 26, 33, 40, 48, 41, 34,
	27, 20, 13, 6, 7, 14, 21, 28,
	35, 42, 49, 56, 57, 50, 43, 36,
	29, 22, 15, 23, 30, 37, 44, 51,
	58, 59, 52, 45, 38, 31, 39, 46,
	53, 60, 61, 54, 47, 55, 62, 63,
}

// picture reads one JPEG. It is kept for the next one, planes and all.
type picture struct {
	b     []byte
	i     int
	w, h  int
	comps [3]comp
	quant [4][64]int32
	haveQ [4]bool
	huffs [2][4]huff // [DC, AC][which]

	restart int

	// the bits read ahead of the scan, the next one highest
	acc  uint64
	have int
	// past counts the bits given beyond the scan's end
	past int
}

// header reads b's, up to its picture data; false for a picture this
// file doesn't read.
func (p *picture) header(b []byte) bool {
	p.b, p.i = b, 0
	p.w, p.h, p.restart = 0, 0, 0
	p.haveQ = [4]bool{}
	for c := range p.huffs {
		for i := range p.huffs[c] {
			p.huffs[c][i].ok = false
		}
	}
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return false
	}
	p.i = 2
	jfif, framed := false, false
	for {
		// a marker, with any 0xff before it that fills
		if p.i+4 > len(b) || b[p.i] != 0xff {
			return false
		}
		m := b[p.i+1]
		if m == 0xff {
			p.i++
			continue
		}
		n := int(binary.BigEndian.Uint16(b[p.i+2:]))
		if n < 2 || p.i+2+n > len(b) {
			return false
		}
		seg := b[p.i+4 : p.i+2+n]
		p.i += 2 + n
		ok := true
		switch {
		case m == 0xdb:
			ok = p.quantTables(seg)
		case m == 0xc4:
			ok = p.huffTables(seg)
		case m == 0xc0:
			ok = !framed && p.frame(seg)
			framed = true
		case m == 0xdd:
			ok = len(seg) == 2
			if ok {
				p.restart = int(binary.BigEndian.Uint16(seg))
			}
		case m == 0xda:
			return framed && (jfif || !p.rgb()) && p.scan(seg)
		case m == 0xe0:
			jfif = jfif || len(seg) >= 5 && string(seg[:5]) == "JFIF\x00"
		case m == 0xee:
			// Adobe's word on what the planes are: another file's reader's
			ok = false
		case m > 0xe0 && m <= 0xef, m == 0xfe:
		default:
			// a progressive or arithmetic one, or what isn't known
			return false
		}
		if !ok {
			return false
		}
	}
}

// rgb: the planes are red, green and blue, by their names.
func (p *picture) rgb() bool {
	return p.comps[0].id == 'R' && p.comps[1].id == 'G' && p.comps[2].id == 'B'
}

func (p *picture) quantTables(seg []byte) bool {
	for len(seg) > 0 {
		pq, tq := seg[0]>>4, seg[0]&15
		if pq != 0 || tq > 3 || len(seg) < 65 {
			return false
		}
		for i, z := range unzig {
			p.quant[tq][z] = int32(seg[1+i])
		}
		p.haveQ[tq] = true
		seg = seg[65:]
	}
	return true
}

func (p *picture) huffTables(seg []byte) bool {
	for len(seg) > 0 {
		if len(seg) < 17 {
			return false
		}
		class, which := seg[0]>>4, seg[0]&15
		if class > 1 || which > 3 {
			return false
		}
		n := 0
		for _, c := range seg[1:17] {
			n += int(c)
		}
		if n == 0 || n > 256 || len(seg) < 17+n {
			return false
		}
		if !p.huffs[class][which].make(seg[1:17], seg[17:17+n]) {
			return false
		}
		seg = seg[17+n:]
	}
	return true
}

func (h *huff) make(counts, vals []byte) bool {
	h.ok = false
	clear(h.fast[:])
	copy(h.vals[:], vals)
	code, at := int32(0), int32(0)
	for l := 1; l <= 16; l++ {
		n := int32(counts[l-1])
		h.minCode[l], h.valPtr[l] = code, at
		h.maxCode[l] = -1
		if n > 0 {
			if code+n > 1<<l {
				return false
			}
			h.maxCode[l] = code + n - 1
			if l <= fastBits {
				for c := int32(0); c < n; c++ {
					e := uint16(vals[at+c])<<8 | uint16(l)
					first := (code + c) << (fastBits - l)
					for x := range int32(1) << (fastBits - l) {
						h.fast[first+x] = e
					}
				}
			}
		}
		code = (code + n) << 1
		at += n
	}
	h.ok = true
	return true
}

func (p *picture) frame(seg []byte) bool {
	if len(seg) != 6+3*3 || seg[0] != 8 || seg[5] != 3 {
		return false
	}
	p.h, p.w = int(binary.BigEndian.Uint16(seg[1:])), int(binary.BigEndian.Uint16(seg[3:]))
	if p.w == 0 || p.h == 0 || p.w*p.h > maxPixels {
		return false
	}
	for i := range p.comps {
		s := seg[6+3*i:]
		c := &p.comps[i]
		c.id, c.h, c.v, c.tq = s[0], int(s[1]>>4), int(s[1]&15), s[2]
		if c.tq > 3 {
			return false
		}
		for j := range i {
			if p.comps[j].id == c.id {
				return false
			}
		}
	}
	// the colours at the brightness's size, half as wide, or half both ways
	y, u, v := &p.comps[0], &p.comps[1], &p.comps[2]
	return u.h == 1 && u.v == 1 && v.h == 1 && v.v == 1 && (y.h == 1 || y.h == 2) && (y.v == 1 || y.v == 2 && y.h == 2)
}

// scan reads the head of the one scan that holds all three planes.
func (p *picture) scan(seg []byte) bool {
	if len(seg) != 1+2*3+3 || seg[0] != 3 || seg[7] != 0 || seg[8] != 63 || seg[9] != 0 {
		return false
	}
	for i := range p.comps {
		c := &p.comps[i]
		dc, ac := seg[2+2*i]>>4, seg[2+2*i]&15
		if seg[1+2*i] != c.id || dc > 3 || ac > 3 || !p.haveQ[c.tq] || !p.huffs[0][dc].ok || !p.huffs[1][ac].ok {
			return false
		}
		c.dc, c.ac = &p.huffs[0][dc], &p.huffs[1][ac]
	}
	return true
}

// fill reads ahead, to more than 56 bits. A 0xff in the data has a 0 after
// it that isn't one of its own; one with anything else is a marker, where
// the data ends and zeros are given.
func (p *picture) fill() {
	for p.have <= 56 {
		if p.have <= 32 && p.i+4 <= len(p.b) {
			// four at once, when none is 0xff
			x := binary.BigEndian.Uint32(p.b[p.i:])
			if n := ^x; (n-0x01010101)&^n&0x80808080 == 0 {
				p.acc |= uint64(x) << (32 - p.have)
				p.have += 32
				p.i += 4
				continue
			}
		}
		var c byte
		if p.i < len(p.b) && (p.b[p.i] != 0xff || p.i+1 < len(p.b) && p.b[p.i+1] == 0) {
			c = p.b[p.i]
			p.i++
			if c == 0xff {
				p.i++
			}
		} else {
			p.past += 8
		}
		p.acc |= uint64(c) << (56 - p.have)
		p.have += 8
	}
}

// long is the value acc begins with, of those longer than fast's, as fast
// has them; 0 for bits no value has.
func (h *huff) long(acc uint64) uint16 {
	for l := fastBits + 1; l <= 16; l++ {
		if code := int32(acc >> (64 - l)); code <= h.maxCode[l] {
			return uint16(h.vals[h.valPtr[l]+code-h.minCode[l]])<<8 | uint16(l)
		}
	}
	return 0
}

// number is the one in the first n bits of acc (1 to 15), as JPEG writes
// them: the lower half of what they could be stands for the negative ones.
func number(acc uint64, n uint16) int32 {
	x := int32(acc >> (64 - n&63))
	// without a branch: which half is a coin's toss
	return x + (-1<<(n&31)+1)&((x-1<<((n-1)&31))>>31)
}

// decode reads the picture's data, each plane at its k; false when it is
// broken or cut short, or isn't read here.
func (p *picture) decode() bool {
	hmax, vmax := p.comps[0].h, p.comps[0].v
	mx, my := (p.w+8*hmax-1)/(8*hmax), (p.h+8*vmax-1)/(8*vmax)
	for i := range p.comps {
		c := &p.comps[i]
		c.pred = 0
		c.stride, c.rows = mx*c.h*c.k, my*c.v*c.k
		c.plane = room(c.plane, c.stride*c.rows)
	}
	p.acc, p.have, p.past = 0, 0, 0
	left, next := p.restart, byte(0xd0)
	var waves [64]int32
	for y := range my {
		for x := range mx {
			if p.restart > 0 && left == 0 {
				if !p.again(next) {
					return false
				}
				left, next = p.restart, 0xd0|(next+1)&7
			}
			left--
			for i := range p.comps {
				c := &p.comps[i]
				q := &p.quant[c.tq]
				for v := range c.v {
					for h := range c.h {
						last, ok := p.block(c, q, &waves)
						if !ok {
							return false
						}
						at := (y*c.v+v)*c.k*c.stride + (x*c.h+h)*c.k
						if last == 0 {
							flat(c.plane[at:], c.stride, c.k, waves[0])
						} else {
							samples(c.plane[at:], c.stride, c.k, &waves)
							waves = [64]int32{}
						}
					}
				}
			}
		}
	}
	// the end marker comes next, as in a whole picture of one scan
	return p.marker(0xd9)
}

// marker: the data is read to its end, less than a byte of it left, and
// marker m is there.
func (p *picture) marker(m byte) bool {
	if rest := p.have - p.past; rest < 0 || rest >= 8 {
		return false
	}
	return p.i+1 < len(p.b) && p.b[p.i] == 0xff && p.b[p.i+1] == m
}

// again takes the restart marker m, where the planes begin anew.
func (p *picture) again(m byte) bool {
	if !p.marker(m) {
		return false
	}
	p.i += 2
	p.acc, p.have, p.past = 0, 0, 0
	for i := range p.comps {
		p.comps[i].pred = 0
	}
	return true
}

// block reads one block's waves, those its plane keeps, into waves (all
// zero before); last is the last one's place, 0 when the block is all one
// shade. False for a broken one.
func (p *picture) block(c *comp, q *[64]int32, waves *[64]int32) (last int, ok bool) {
	if p.have < 32 {
		p.fill()
	}
	e := c.dc.fast[p.acc>>(64-fastBits)]
	if e == 0 {
		e = c.dc.long(p.acc)
	}
	took, n := e&31, e>>8
	if e == 0 || n > 11 {
		return 0, false
	}
	p.acc <<= took
	p.have -= int(took)
	if n > 0 {
		c.pred += number(p.acc, n)
		p.acc <<= n
		p.have -= int(n)
	}
	waves[0] = c.pred * q[0]
	// the reader's bits, held here while the block lasts
	acc, have, k, h := p.acc, p.have, uint8(c.k), c.ac
	for z := 1; z < 64; z++ {
		// a value takes at most 16 bits, and the number after it 10
		if have < 32 {
			p.acc, p.have = acc, have
			p.fill()
			acc, have = p.acc, p.have
		}
		e := h.fast[acc>>(64-fastBits)]
		if e == 0 {
			if e = h.long(acc); e == 0 {
				return 0, false
			}
		}
		took, size, run := e&31, e>>8&15, int(e>>12)
		acc <<= took
		have -= int(took)
		if size == 0 {
			if run != 15 {
				break
			}
			z += 15
			continue
		}
		z += run
		if z > 63 || size > 10 {
			return 0, false
		}
		if at := unzig[z]; at&7 < k && at>>3 < k {
			waves[at] = number(acc, size) * q[at]
			last = z
		}
		acc <<= size
		have -= int(size)
	}
	p.acc, p.have = acc, have
	return last, true
}

// flat writes a block of one shade.
func flat(dst []byte, stride, k int, dc int32) {
	s := shade((dc + 4) >> 3)
	for range k {
		row := dst[:k]
		for i := range row {
			row[i] = s
		}
		if len(dst) < stride {
			return
		}
		dst = dst[stride:]
	}
}

// shade is a sample about the middle grey, as a byte.
func shade(x int32) byte {
	x += 128
	if uint32(x) > 255 {
		return byte(^(x >> 31))
	}
	return byte(x)
}

// waveBits is the precision of wave (shrink.go).
const waveBits = 11

// samples writes the k by k samples the waves add up to.
func samples(dst []byte, stride, k int, waves *[64]int32) {
	var half [64]int32 // by row of samples, then column of waves
	cos := &wave()[k]
	var used [8]bool
	for u := range k {
		// a column of waves, down
		var col uint32
		for v := 1; v < k; v++ {
			col |= uint32(waves[v*8+u])
		}
		first := waves[u]
		if col == 0 {
			if first == 0 {
				continue
			}
			x := first * cos[0][0]
			for y := range k {
				half[y*8+u] = x
			}
			used[u] = true
			continue
		}
		used[u] = true
		for y := range k {
			row := &cos[y]
			x := first * row[0]
			for v := 1; v < k; v++ {
				x += waves[v*8+u] * row[v]
			}
			half[y*8+u] = x
		}
	}
	const keep = 3 // bits of the first pass's fraction kept for the second
	most := k
	for most > 1 && !used[most-1] {
		most--
	}
	for y := range k {
		var in [8]int32
		for u := range most {
			in[u] = (half[y*8+u] + 1<<(waveBits-keep-1)) >> (waveBits - keep)
		}
		out := dst[y*stride:][:k]
		for x := range out {
			row := &cos[x]
			s := int32(1 << (waveBits + keep - 1))
			for u := range most {
				s += in[u] * row[u]
			}
			out[x] = shade(s >> (waveBits + keep))
		}
	}
}

// room is b with n bytes, made anew when it holds fewer.
func room(b []byte, n int) []byte {
	if cap(b) < n {
		// a power of two's quarter over, so pictures a little apart in size
		// share it
		step := max(1<<(bits.Len(uint(n))-3), 1)
		return make([]byte, n, (n+step-1)/step*step)
	}
	return b[:n]
}
