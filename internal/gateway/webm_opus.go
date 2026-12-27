package gateway

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// ebmlMagic starts a WebM (Matroska) file.
const ebmlMagic = "\x1A\x45\xDF\xA3"

// The WebM elements oggFromWebM reads, by their ids (RFC 9559).
const (
	webmSegment    = 0x18538067
	webmCluster    = 0x1F43B675
	webmBlockGroup = 0xA0
	webmBlock      = 0xA1
	webmSimple     = 0xA3
	webmTracks     = 0x1654AE6B
	webmTrack      = 0xAE
	webmNumber     = 0xD7
	webmCodec      = 0x86
	webmPrivate    = 0x63A2
	webmEncodings  = 0x6D80
)

var errNoOpus = errors.New("this WebM has no Opus audio")

// oggFromWebM is the Opus audio of a WebM file, as a browser's
// MediaRecorder makes it, in an Ogg file (RFC 7845): the same packets in
// another container. A recording is read while it is still being made, so
// a segment or cluster may name no length and the last block may be cut
// short: what came whole before it is used.
func oggFromWebM(b []byte) ([]byte, error) {
	var head []byte
	var track uint64
	var packets [][]byte
	var bad error
	webmEach(b, func(id uint64, v []byte) bool {
		switch id {
		case webmTracks:
			track, head = webmOpusTrack(v)
			if head == nil {
				bad = errNoOpus
			}
		case webmSimple, webmBlock:
			n, l := webmVint(v, false)
			if l == 0 || len(v) < l+4 || head == nil || n != track {
				break
			}
			// the track, two bytes of time, the flags, then the packet
			if v[l+2]&0x06 != 0 {
				bad = errors.New("this WebM packs its Opus audio in a way magpie doesn't read")
			} else if p := v[l+3:]; len(p) <= 61440 && opusSamples(p) > 0 { // RFC 7845 §6: no packet is longer
				packets = append(packets, p)
			}
		}
		return bad == nil
	})
	if bad == nil && len(packets) == 0 {
		bad = errNoOpus
	}
	if bad != nil {
		return nil, bad
	}
	return oggOpus(head, packets), nil
}

// webmOpusTrack is the first Opus track of a Tracks element: its number and
// its CodecPrivate, which is the OpusHead an Ogg file starts with. nil when
// there is none that is stored plain.
func webmOpusTrack(tracks []byte) (number uint64, head []byte) {
	webmEach(tracks, func(id uint64, v []byte) bool {
		if id != webmTrack {
			return true
		}
		var n uint64
		var codec string
		var private []byte
		packed := false
		webmEach(v, func(id uint64, v []byte) bool {
			switch id {
			case webmNumber:
				for _, c := range v {
					n = n<<8 | uint64(c)
				}
			case webmCodec:
				codec = string(bytes.TrimRight(v, "\x00"))
			case webmPrivate:
				private = v
			case webmEncodings:
				packed = true
			}
			return true
		})
		if codec == "A_OPUS" && !packed && len(private) >= 19 && len(private) <= 276 && bytes.HasPrefix(private, []byte("OpusHead")) {
			number, head = n, private
		}
		return head == nil
	})
	return number, head
}

// webmEach calls fn with each element of b in the order they are written,
// until it says to stop: a segment's, a cluster's and a block group's
// children in place of themselves, whatever length those name. It ends at
// one that is cut short.
func webmEach(b []byte, fn func(id uint64, v []byte) bool) {
	for {
		id, l := webmVint(b, true)
		if l == 0 {
			return
		}
		size, m := webmVint(b[l:], false)
		if m == 0 {
			return
		}
		b = b[l+m:]
		switch id {
		case webmSegment, webmCluster, webmBlockGroup:
			continue
		}
		if size > uint64(len(b)) || !fn(id, b[:size]) {
			return
		}
		b = b[size:]
	}
}

// webmVint reads one of EBML's variable-length numbers and how many bytes
// it took, 0 when b hasn't it whole: an element's id keeps the bit that
// marks its length, a size doesn't.
func webmVint(b []byte, id bool) (v uint64, n int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n = 1
	for b[0]&(0x80>>(n-1)) == 0 {
		n++
	}
	if n > len(b) {
		return 0, 0
	}
	v = uint64(b[0])
	if !id {
		v &= 0x7F >> (n - 1)
	}
	for _, c := range b[1:n] {
		v = v<<8 | uint64(c)
	}
	return v, n
}

// opusSamples is how long an Opus packet plays, in samples at 48 kHz (RFC
// 6716 §3.1); 0 for one that isn't whole.
func opusSamples(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	config, frame := p[0]>>3, 0
	switch {
	case config < 12: // SILK: 10, 20, 40 or 60 ms
		frame = []int{480, 960, 1920, 2880}[config&3]
	case config < 16: // hybrid: 10 or 20 ms
		frame = 480 << (config & 1)
	default: // CELT: 2.5, 5, 10 or 20 ms
		frame = 120 << (config & 3)
	}
	switch p[0] & 3 {
	case 0:
		return frame
	case 1, 2:
		return 2 * frame
	}
	if len(p) < 2 {
		return 0
	}
	return int(p[1]&0x3F) * frame
}

// oggOpus is an Ogg Opus file of packets, head its OpusHead: that and the
// tags on a page each, then about a second of audio a page, each page
// saying how many samples have played by its end.
func oggOpus(head []byte, packets [][]byte) []byte {
	var out bytes.Buffer
	var table [256]uint32
	for i := range table {
		c := uint32(i) << 24
		for range 8 {
			if c&(1<<31) != 0 {
				c = c<<1 ^ 0x04C11DB7
			} else {
				c <<= 1
			}
		}
		table[i] = c
	}
	seq := uint32(0)
	const first, last = 2, 4 // a page's flags
	page := func(flags byte, played uint64, lacing, data []byte) {
		at := out.Len()
		out.WriteString("OggS\x00")
		out.WriteByte(flags)
		var n [21]byte // played, the stream's number (1), the page's, the checksum, the lacing's length
		binary.LittleEndian.PutUint64(n[:], played)
		n[8] = 1
		binary.LittleEndian.PutUint32(n[12:], seq)
		n[20] = byte(len(lacing))
		seq++
		out.Write(n[:])
		out.Write(lacing)
		out.Write(data)
		whole, sum := out.Bytes()[at:], uint32(0)
		for _, c := range whole {
			sum = sum<<8 ^ table[byte(sum>>24)^c]
		}
		binary.LittleEndian.PutUint32(whole[22:], sum)
	}
	lace := func(n int) []byte { return append(bytes.Repeat([]byte{255}, n/255), byte(n%255)) }

	page(first, 0, lace(len(head)), head)
	tags := []byte("OpusTags\x04\x00\x00\x00opus\x00\x00\x00\x00")
	page(0, 0, lace(len(tags)), tags)
	var lacing, data []byte
	played, since := uint64(0), 0
	for i, p := range packets {
		l := lace(len(p))
		if len(lacing) > 0 && (since >= 48000 || len(lacing)+len(l) > 255) {
			page(0, played, lacing, data)
			lacing, data, since = nil, nil, 0
		}
		lacing, data = append(lacing, l...), append(data, p...)
		n := opusSamples(p)
		played, since = played+uint64(n), since+n
		if i == len(packets)-1 {
			page(last, played, lacing, data)
		}
	}
	return out.Bytes()
}
