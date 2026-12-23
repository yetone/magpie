package videoread

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
)

// Kind is a video container, told by a file's own bytes: its name says
// nothing, and a decoder left to guess takes a playlist, or a list of files
// to join, for a video and opens what that names.
type Kind int

const (
	notVideo  Kind = iota
	mp4            // MP4, M4V, 3GP: ISO base media
	quickTime      // MOV
	matroska       // MKV, WebM
	avi
)

// sniffBytes is how much of a file's start tells its container.
const sniffBytes = 4096

// stills are the ISO base media brands of pictures: HEIC, AVIF, Canon's raw.
var stills = []string{"heic", "heix", "heim", "heis", "hevc", "hevx", "mif1", "msf1", "avif", "avis", "crx "}

// sniff is the container head, the start of a file, begins.
func sniff(head []byte) Kind {
	if len(head) < 12 {
		return notVideo
	}
	switch string(head[4:8]) {
	case "ftyp":
		switch brand := string(head[8:12]); {
		case brand == "qt  ":
			return quickTime
		case slices.Contains(stills, brand):
			return notVideo
		}
		return mp4
	case "moov", "mdat", "wide", "free", "skip", "pnot":
		// a QuickTime file from before there was an ftyp: its first box's
		// length is what tells it from text that has the word there
		if n := binary.BigEndian.Uint32(head); n == 1 || n >= 8 && head[0] < 0x20 {
			return quickTime
		}
		return notVideo
	}
	if string(head[:4]) == "RIFF" && string(head[8:12]) == "AVI " {
		return avi
	}
	if bytes.HasPrefix(head, []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		// EBML: its DocType (0x4282) says of what
		if i := bytes.Index(head, []byte{0x42, 0x82}); i > 0 && i+3 < len(head) {
			if doc := head[i+3:]; bytes.HasPrefix(doc, []byte("webm")) || bytes.HasPrefix(doc, []byte("matroska")) {
				return matroska
			}
		}
	}
	return notVideo
}

// mime is what AVFoundation is told the file is: opened by its inode, it has
// no name to go by.
func (k Kind) mime() string {
	return map[Kind]string{mp4: "video/mp4", quickTime: "video/quicktime", matroska: "video/x-matroska", avi: "video/avi"}[k]
}

// demuxer is ffmpeg's name for the container.
func (k Kind) demuxer() string {
	return map[Kind]string{mp4: "mov", quickTime: "mov", matroska: "matroska", avi: "avi"}[k]
}

// tracks is whether an MP4 or QuickTime file says that it has a video track
// and a sound track, whatever their codecs: each track's hdlr box names its
// kind. The other containers say nothing here.
func (s *source) tracks() (video, sound bool) {
	st, err := s.file.Stat()
	if err != nil || s.kind != mp4 && s.kind != quickTime {
		return false, false
	}
	boxes := 0
	var walk func(from, to int64)
	walk = func(from, to int64) {
		for from+8 <= to && boxes < maxBoxes {
			boxes++ // before it is walked into, or boxes in boxes never count
			var b [20]byte
			n, err := s.file.ReadAt(b[:], from)
			if n < 8 || err != nil && err != io.EOF {
				return
			}
			size, head := int64(binary.BigEndian.Uint32(b[:])), int64(8)
			switch size {
			case 0: // to the end
				size = to - from
			case 1: // too long for 32 bits
				size, head = int64(binary.BigEndian.Uint64(b[8:])), 16
			}
			if size < head || size > to-from {
				return
			}
			switch string(b[4:8]) {
			case "moov", "trak", "mdia":
				walk(from+head, from+size)
			case "hdlr":
				video = video || string(b[16:]) == "vide"
				sound = sound || string(b[16:]) == "soun"
			}
			from += size
		}
	}
	walk(0, st.Size())
	return video, sound
}

// maxBoxes is how many boxes tracks looks at, and so how deep it goes: a
// file has a few of them before its index and a handful for each track, and
// one in thousands of pieces has its index first.
const maxBoxes = 10000
