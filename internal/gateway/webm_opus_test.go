package gateway

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
	"testing"

	"github.com/pion/opus"
	"github.com/pion/opus/pkg/oggreader"
)

// oggSound decodes an Ogg Opus file whole: its samples, how long its last
// page says it plays (at 48 kHz) and its packets. The reader checks each
// page's checksum.
func oggSound(t *testing.T, ogg []byte) (pcm []int16, played uint64, packets [][]byte) {
	t.Helper()
	r, head, err := oggreader.NewWith(bytes.NewReader(ogg))
	if err != nil {
		t.Fatalf("not an Ogg Opus file: %v", err)
	}
	dec, err := opus.NewDecoderWithOutput(48000, int(head.Channels))
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]int16, 5760*int(head.Channels))
	for {
		p, page, err := r.ParseNextPacket()
		if errors.Is(err, io.EOF) {
			return pcm, played, packets
		}
		if err != nil {
			t.Fatalf("packet %d: %v", len(packets), err)
		}
		played = page.GranulePosition
		if bytes.HasPrefix(p, []byte("OpusTags")) {
			continue
		}
		packets = append(packets, bytes.Clone(p))
		n, err := dec.DecodeToInt16(p, buf)
		if err != nil {
			t.Fatalf("packet %d: %v", len(packets), err)
		}
		pcm = append(pcm, buf[:n*int(head.Channels)]...)
	}
}

// crossings is how often a second the sound goes up through zero: a tone's
// pitch.
func crossings(pcm []int16) float64 {
	n := 0
	for i := 1; i < len(pcm); i++ {
		if pcm[i-1] < 0 && pcm[i] >= 0 {
			n++
		}
	}
	return float64(n) / (float64(len(pcm)) / 48000)
}

// What a browser recorded is the same sound in an Ogg file: a real
// Chromium recording of a 440 Hz tone (testdata/opus), whole and cut off
// while it is still being made.
func TestOggFromAWebM(t *testing.T) {
	webm := chromeWebM(t)
	whole, err := oggFromWebM(webm)
	if err != nil {
		t.Fatal(err)
	}
	pcm, played, packets := oggSound(t, whole)
	if secs := float64(played) / 48000; secs < 1.6 || secs > 2 || uint64(len(pcm)) != played {
		t.Fatalf("it plays %.2f s, %d samples of %d", secs, len(pcm), played)
	}
	if hz := crossings(pcm[24000 : len(pcm)-9600]); math.Abs(hz-440) > 5 {
		t.Fatalf("the tone is %.1f Hz", hz)
	}
	for _, p := range packets {
		if !bytes.Contains(webm, p) {
			t.Fatal("a packet was changed")
		}
	}

	// after the first part, after the second, and in the middle of a block
	for _, cut := range []int{1037, 2178, 2000} {
		ogg, err := oggFromWebM(webm[:cut])
		if err != nil {
			t.Fatalf("cut at %d: %v", cut, err)
		}
		_, short, some := oggSound(t, ogg)
		if len(some) == 0 || len(some) >= len(packets) || short >= played {
			t.Fatalf("cut at %d: %d packets of %d", cut, len(some), len(packets))
		}
		for i, p := range some {
			if !bytes.Equal(p, packets[i]) {
				t.Fatalf("cut at %d: packet %d isn't the whole one", cut, i)
			}
		}
	}
	// no prefix of it, and no byte changed, breaks the reader
	for i := range webm {
		oggFromWebM(webm[:i])
		b := bytes.Clone(webm)
		b[i] ^= 0xFF
		oggFromWebM(b)
	}
}

// element writes one of EBML's; a size of -1 is one not known.
func element(id uint32, size int, v []byte) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], id)
	out := bytes.TrimLeft(b[:], "\x00")
	if size < 0 {
		out = append(out, 0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF)
	} else {
		out = append(out, 0x10|byte(size>>24), byte(size>>16), byte(size>>8), byte(size))
	}
	return append(out, v...)
}

func elementOf(id uint32, parts ...[]byte) []byte {
	v := bytes.Join(parts, nil)
	return element(id, len(v), v)
}

// The other ways a recorder writes one: named lengths, block groups, a
// video track first, pages of long packets, blocks for another track. One
// whose audio is laced, encrypted or not Opus is said, not guessed at.
func TestOggFromOtherWebMs(t *testing.T) {
	head := []byte("OpusHead\x01\x01\x38\x01\x80\xbb\x00\x00\x00\x00\x00")
	magic := elementOf(0x1A45DFA3, []byte("webm"))
	track := func(n byte, codec string, more ...[]byte) []byte {
		return elementOf(webmTrack, append([][]byte{elementOf(webmNumber, []byte{n}), elementOf(webmCodec, []byte(codec))}, more...)...)
	}
	opusTrack := track(2, "A_OPUS", elementOf(webmPrivate, head))
	block := func(n, flags byte, p []byte) []byte { return append([]byte{0x80 | n, 0, 0, flags}, p...) }
	long := func(n int) []byte { return append([]byte{0xF8}, bytes.Repeat([]byte{7}, n-1)...) } // 20 ms, CELT
	file := func(tracks []byte, blocks ...[]byte) []byte {
		return slices.Concat(magic, elementOf(webmSegment, tracks, elementOf(webmCluster, blocks...)))
	}
	got, err := oggFromWebM(file(elementOf(webmTracks, track(1, "V_VP8"), opusTrack),
		elementOf(webmSimple, block(1, 0x80, []byte("picture"))),
		elementOf(webmBlockGroup, elementOf(webmBlock, block(2, 0, long(254)))),
		elementOf(webmSimple, block(2, 0x80, long(255))),
		elementOf(webmSimple, block(2, 0x80, nil)), // nothing in it
		elementOf(webmSimple, block(2, 0x80, long(60000))),
		elementOf(webmSimple, block(2, 0x80, long(3)))))
	if err != nil {
		t.Fatal(err)
	}
	r, h, err := oggreader.NewWith(bytes.NewReader(got))
	if err != nil || h.PreSkip != 312 || h.SampleRate != 48000 {
		t.Fatalf("%+v %v", h, err)
	}
	var sizes []int
	var played []uint64
	for {
		p, page, err := r.ParseNextPacket()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		sizes, played = append(sizes, len(p)), append(played, page.GranulePosition)
	}
	if want := []int{0, 254, 255, 60000, 3}; !slices.Equal(sizes[1:], want[1:]) || played[len(played)-1] != 4*960 {
		t.Fatalf("packets of %v, played %v", sizes, played)
	}

	one := elementOf(webmSimple, block(2, 0x80, long(9)))
	for name, b := range map[string][]byte{
		"laced":     file(elementOf(webmTracks, opusTrack), elementOf(webmSimple, block(2, 0x86, long(9)))),
		"encrypted": file(elementOf(webmTracks, track(2, "A_OPUS", elementOf(webmPrivate, head), elementOf(webmEncodings, []byte{1}))), one),
		"vorbis":    file(elementOf(webmTracks, track(2, "A_VORBIS", elementOf(webmPrivate, []byte("vorbis")))), one),
		"no head":   file(elementOf(webmTracks, track(2, "A_OPUS")), one),
		"no blocks": file(elementOf(webmTracks, opusTrack)),
		"no tracks": file(nil, one),
		"no file":   magic,
	} {
		if ogg, err := oggFromWebM(b); err == nil {
			t.Errorf("%s: %d bytes of Ogg", name, len(ogg))
		}
	}
	// a segment and a cluster of no known length, as MediaRecorder writes
	open := slices.Concat(magic, element(webmSegment, -1, slices.Concat(elementOf(webmTracks, opusTrack), element(webmCluster, -1, one))))
	if _, err := oggFromWebM(open); err != nil {
		t.Errorf("lengths not known: %v", err)
	}
}

// opusSamples is every packet's length by RFC 6716's table.
func TestOpusSamples(t *testing.T) {
	for toc, want := range map[byte]int{
		0 << 3: 480, 1 << 3: 960, 2 << 3: 1920, 3 << 3: 2880, 11 << 3: 2880, 12 << 3: 480, 13 << 3: 960, 15 << 3: 960,
		16 << 3: 120, 17 << 3: 240, 18 << 3: 480, 19 << 3: 960, 31 << 3: 960, 31<<3 | 1: 1920, 31<<3 | 2: 1920,
	} {
		if got := opusSamples([]byte{toc, 1}); got != want {
			t.Errorf("%#x: %d, want %d", toc, got, want)
		}
	}
	if got := opusSamples([]byte{31<<3 | 3, 0x83}); got != 2880 {
		t.Errorf("three frames: %d", got)
	}
	for _, p := range [][]byte{nil, {}, {31<<3 | 3}} {
		if got := opusSamples(p); got != 0 {
			t.Errorf("%v: %d", p, got)
		}
	}
}
