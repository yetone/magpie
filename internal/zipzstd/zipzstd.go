// Package zipzstd reads and writes zip entries compressed with Zstandard,
// zip method 93 (APPNOTE 4.4.5). A release build embeds its zips packed so
// (build/assetpack, build/chatpack): at klauspost's best level the UI's
// scripts are a fifth smaller than deflate makes them, and every magpie
// binary links the zstd decoder already.
package zipzstd

import (
	"archive/zip"
	"hash/crc32"
	"io"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Method is Zstandard's zip method.
const Method = 93

// Register lets zr read Method's entries. Each is read on the caller's
// goroutine with no more memory than the entry needs; Close gives the
// decoder back.
func Register(zr *zip.Reader) { zr.RegisterDecompressor(Method, decompress) }

func decompress(r io.Reader) io.ReadCloser {
	d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
	if err != nil {
		return io.NopCloser(errReader{err})
	}
	return d.IOReadCloser()
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// decoders are Unpack's, let go by the collector when nothing unpacks.
var decoders sync.Pool

// Unpack is one of Method's entries whole: z its bytes as they lie in the
// zip, size and crc what its header says of the ones it gives. An entry read
// through the zip.Reader costs a decoder of its own and a window beside its
// bytes; this, its bytes alone.
func Unpack(z []byte, size uint64, crc uint32) ([]byte, error) {
	d, _ := decoders.Get().(*zstd.Decoder)
	if d == nil {
		var err error
		if d, err = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true)); err != nil {
			return nil, err
		}
	}
	defer decoders.Put(d)
	b, err := d.DecodeAll(z, make([]byte, 0, size))
	if err != nil {
		return nil, err
	}
	if uint64(len(b)) != size || crc32.ChecksumIEEE(b) != crc {
		return nil, zip.ErrChecksum
	}
	return b, nil
}

// NewEncoder is the encoder Write takes: the best level, one goroutine and
// no frame checksum (the zip's CRC-32 is checked on every read), so the
// same bytes pack the same way each time.
func NewEncoder() (*zstd.Encoder, error) {
	return zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression),
		zstd.WithEncoderConcurrency(1), zstd.WithEncoderCRC(false))
}

// Write adds b to zw as one Zstandard frame, under h's name and comment.
func Write(zw *zip.Writer, enc *zstd.Encoder, h zip.FileHeader, b []byte) error {
	z := enc.EncodeAll(b, nil)
	h.Method, h.CRC32 = Method, crc32.ChecksumIEEE(b)
	h.CompressedSize64, h.UncompressedSize64 = uint64(len(z)), uint64(len(b))
	w, err := zw.CreateRaw(&h)
	if err == nil {
		_, err = w.Write(z)
	}
	return err
}
