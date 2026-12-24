package skydive

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"time"
)

// Every picture of the video says when it was taken, in a message of its own
// inside the H.264 (an SEI, user_data_unregistered). The model's commands
// name the picture they were decided on by that time, and without it most of
// them name none: 635 of 887 in 24 sessions. Then nothing tells a click
// decided on before the user moved the mouse from one decided on after.

// stimeID names the message to the server.
var stimeID = [16]byte{0x76, 0x8b, 0xb5, 0x8b, 0x6d, 0x65, 0x47, 0x3f, 0xa6, 0x8d, 'S', 'T', 'I', 'M', 'E', 3}

// The kinds of an H.264 stream's units used here.
const (
	nalSlice = 1 // to 5: the picture itself
	nalIDR   = 5
	nalSEI   = 6
	seiUser  = 5 // user_data_unregistered
)

// asStill for when a picture was encoded says that it is none of the video's
// but one taken by itself, for the model to look at closer.
const asStill time.Duration = math.MinInt64

// timed is pic, one picture as the encoder made it (Annex B), saying that it
// was taken at at, up after the computer started, and encoded at now after
// that. What the encoder says about itself in messages of the same kind is
// left out. also is what more it is to say (strip.go). Anything that isn't a
// picture is as it was.
func timed(pic []byte, at time.Time, up, now time.Duration, also []byte) []byte {
	var head []byte
	for rest := pic; ; {
		n := startCode(rest)
		if n == 0 || len(rest) == n {
			return pic
		}
		kind := rest[n] & 0x1f
		if kind >= nalSlice && kind <= nalIDR {
			// before the picture itself, behind what a decoder needs for it
			return slices.Concat(head, stime(at, up, now), also, rest)
		}
		end := bytes.Index(rest[n:], []byte{0, 0, 1})
		if end < 0 {
			return pic
		}
		if end += n; rest[end-1] == 0 {
			end--
		}
		if kind != nalSEI {
			head = append(head, rest[:end]...)
		}
		rest = rest[end:]
	}
}

// startCode is the length of the start code b begins with, 0 for none.
func startCode(b []byte) int {
	switch {
	case bytes.HasPrefix(b, []byte{0, 0, 0, 1}):
		return 4
	case bytes.HasPrefix(b, []byte{0, 0, 1}):
		return 3
	}
	return 0
}

// stime is the message, with its start code.
func stime(at time.Time, up, now time.Duration) []byte {
	p := append(make([]byte, 0, 40), stimeID[:]...)
	p = binary.BigEndian.AppendUint64(p, ntpTime(at))
	p = binary.BigEndian.AppendUint64(p, uint64(max(up, 0).Microseconds()))
	shown := uint64(max(now, 0).Microseconds())
	if now == asStill {
		shown = 1 << 63
	}
	p = binary.BigEndian.AppendUint64(p, shown)
	return sei(p)
}

// ntpTime is t as NTP writes it, whole seconds and a fraction in 32 bits
// each, to the millisecond. The fraction is rounded up, so that the
// millisecond read back from it isn't the one before.
func ntpTime(t time.Time) uint64 {
	ms := uint64(t.UnixMilli() + ntpEpoch)
	return ms/1000<<32 | (ms%1000<<32+999)/1000
}

// sei is a message of the user's data kind holding p, at most 254 bytes.
func sei(p []byte) []byte {
	out := []byte{0, 0, 0, 1, nalSEI, seiUser, byte(len(p))}
	zeros := 0
	for _, c := range p {
		if zeros >= 2 && c <= 3 {
			out, zeros = append(out, 3), 0 // or it would read as a start code
		}
		if out = append(out, c); c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return append(out, 0x80)
}

// launched stands in for the computer's own start where that can't be had.
var launched = time.Now()
