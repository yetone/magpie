package skydive

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/pion/rtp/codecs"
)

// units are the kinds of the units in an Annex B stream, and the user's data
// in its messages.
func units(t *testing.T, b []byte) (kinds []byte, said [][]byte) {
	t.Helper()
	for _, u := range bytes.Split(b, []byte{0, 0, 0, 1})[1:] {
		kinds = append(kinds, u[0])
		if u[0] != 6 {
			continue
		}
		raw := bytes.ReplaceAll(u, []byte{0, 0, 3}, []byte{0, 0})
		if raw[1] != 5 || len(raw) != int(raw[2])+4 || raw[len(raw)-1] != 0x80 {
			t.Fatalf("a message of %d bytes: % x", len(raw), raw)
		}
		said = append(said, raw[3:len(raw)-1])
	}
	return kinds, said
}

var (
	sps   = []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0x1f, 0xe9}
	pps   = []byte{0, 0, 0, 1, 0x68, 0xce, 0x3c, 0x80}
	aSEI  = []byte{0, 0, 0, 1, 6, 5, 2, 9, 9, 0x80}
	idr   = []byte{0, 0, 0, 1, 0x65, 0x88, 0x84, 0, 1}
	later = []byte{0, 0, 0, 1, 0x41, 0x9a, 2}
)

func TestPictureSaysWhenItWasTaken(t *testing.T) {
	at := time.UnixMilli(1766484000123)
	up, now := 90061000001*time.Microsecond, 90061004002*time.Microsecond
	want, _ := hex.DecodeString("00000001" + "060528768bb58b6d65473fa68d5354494d4503ecf4e6a01f7ced920000030014f80dcd410000030014f80ddce280")
	for _, c := range []struct {
		name     string
		pic, out [][]byte
	}{
		{"a whole picture", [][]byte{sps, pps, idr}, [][]byte{sps, pps, want, idr}},
		{"the encoder's own message goes", [][]byte{sps, pps, aSEI, idr}, [][]byte{sps, pps, want, idr}},
		{"a change", [][]byte{later}, [][]byte{want, later}},
		{"a picture in two parts", [][]byte{later, later}, [][]byte{want, later, later}},
		{"a short start code", [][]byte{sps, pps[1:], idr[1:]}, [][]byte{sps, pps[1:], want, idr[1:]}},
		{"no picture", [][]byte{sps, pps}, [][]byte{sps, pps}},
		{"no H.264", [][]byte{[]byte("pic")}, [][]byte{[]byte("pic")}},
		{"nothing", nil, nil},
	} {
		if got := timed(slices.Concat(c.pic...), at, up, now, nil); !bytes.Equal(got, slices.Concat(c.out...)) {
			t.Errorf("%s: % x", c.name, got)
		}
	}
}

// The time is read back to the very millisecond, and no moment makes bytes a
// decoder takes for the start of something else.
func TestPictureTimeReadsBack(t *testing.T) {
	for i := range 3000 {
		at := time.UnixMilli(1766484000000 + int64(i)*7)
		up := time.Duration(i%5) * 256 * time.Microsecond
		b := stime(at, up, up+time.Duration(i%3)*65536*time.Microsecond)
		if n := bytes.Count(b, []byte{0, 0, 1}); n != 1 || bytes.Contains(b[4:], []byte{0, 0, 0}) || bytes.Contains(b[4:], []byte{0, 0, 2}) {
			t.Fatalf("% x reads as something else", b)
		}
		_, said := units(t, b)
		p := said[0]
		ntp := binary.BigEndian.Uint64(p[16:])
		ms := ntp>>32*1000 + (ntp&math.MaxUint32*1000)>>32
		if got := FromNTP(float64(ms)); !got.Equal(at) {
			t.Fatalf("%v is read as %v", at, got)
		}
		if got := time.Duration(binary.BigEndian.Uint64(p[24:])) * time.Microsecond; got != up {
			t.Fatalf("up %v is read as %v", up, got)
		}
	}
}

// What cuts the picture into packets leaves the message in.
func TestPictureTimeIsSent(t *testing.T) {
	big := slices.Concat(idr, bytes.Repeat([]byte{7}, 5000))
	pic := timed(slices.Concat(sps, pps, big), time.UnixMilli(1766484000123), time.Hour, time.Hour, nil)
	var got []byte
	in := &codecs.H264Packet{}
	for _, p := range new(codecs.H264Payloader).Payload(1200, pic) {
		b, err := in.Unmarshal(p)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b...)
	}
	if !bytes.Equal(got, pic) {
		kinds, _ := units(t, got)
		t.Errorf("units % x arrive, want those of % x", kinds, pic[:80])
	}
}

// A picture goes to the model with the moment it was taken, not the one it
// was sent at.
func TestVideoSaysWhen(t *testing.T) {
	p := started(t, Config{Display: 1, Speed: Fast})
	p.Engine.up = func() time.Duration { return time.Hour }
	p.Do(Order{Do: "text", Text: "open Notes"})
	at := p.clock().Add(-30 * time.Millisecond)
	p.wire.mu.Lock()
	p.wire.video = ""
	p.wire.mu.Unlock()
	p.Picture(slices.Concat(sps, pps, idr), true, at)
	p.wire.mu.Lock()
	sent := []byte(p.wire.video)
	p.wire.mu.Unlock()
	kinds, said := units(t, sent)
	if !bytes.Equal(kinds, []byte{0x67, 0x68, 6, 0x65}) || len(said) != 1 {
		t.Fatalf("units % x were sent", kinds)
	}
	want := binary.BigEndian.AppendUint64(nil, ntpTime(at))
	want = binary.BigEndian.AppendUint64(want, uint64((time.Hour - 30*time.Millisecond).Microseconds()))
	want = binary.BigEndian.AppendUint64(want, uint64(time.Hour.Microseconds()))
	if !bytes.Equal(said[0][16:], want) {
		t.Errorf("it says % x, want % x", said[0][16:], want)
	}
}
