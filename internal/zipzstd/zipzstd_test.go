package zipzstd

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// packed is b in a zip of one entry: the zip, and the entry.
func packed(t *testing.T, b []byte) ([]byte, *zip.File) {
	t.Helper()
	enc, err := NewEncoder()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	if err := Write(zw, enc, zip.FileHeader{Name: "a/b.js", Comment: "said of it"}, b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	Register(zr)
	return out.Bytes(), zr.File[0]
}

func inside(t *testing.T, whole []byte, f *zip.File) []byte {
	t.Helper()
	at, err := f.DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	return whole[at : at+int64(f.CompressedSize64)]
}

func script(n int) []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "function f%d(a) { return a * %d }\n", i, i*i)
	}
	return b.Bytes()
}

// An entry unpacked whole is what reading it through the zip gives.
func TestUnpackIsTheEntry(t *testing.T) {
	for _, want := range [][]byte{nil, []byte("x"), script(3 << 10), script(3 << 20), bytes.Repeat([]byte("ab"), 1<<20)} {
		whole, f := packed(t, want)
		if f.Name != "a/b.js" || f.Comment != "said of it" || f.Method != Method {
			t.Fatalf("the entry is %+v", f.FileHeader)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		read, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(read, want) {
			t.Fatalf("%d bytes read as %d, %v", len(want), len(read), err)
		}
		got, err := Unpack(inside(t, whole, f), f.UncompressedSize64, f.CRC32)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%d bytes unpacked to %d, %v", len(want), len(got), err)
		}
	}
}

// Bytes that aren't the ones the zip speaks of are an error, as they are
// when the entry is read.
func TestUnpackChecks(t *testing.T) {
	whole, f := packed(t, script(100<<10))
	z := inside(t, whole, f)
	if _, err := Unpack(z, f.UncompressedSize64, f.CRC32+1); !errors.Is(err, zip.ErrChecksum) {
		t.Errorf("another checksum: %v", err)
	}
	for _, size := range []uint64{0, f.UncompressedSize64 - 1, f.UncompressedSize64 + 1} {
		if _, err := Unpack(z, size, f.CRC32); !errors.Is(err, zip.ErrChecksum) {
			t.Errorf("size %d: %v", size, err)
		}
	}
	if _, err := Unpack(z[:len(z)/2], f.UncompressedSize64, f.CRC32); err == nil {
		t.Error("half an entry unpacked")
	}
	if got, err := Unpack(z, f.UncompressedSize64, f.CRC32); err != nil || uint64(len(got)) != f.UncompressedSize64 {
		t.Errorf("after those: %d bytes, %v", len(got), err)
	}
}

// Unpacking allocates the entry's bytes and little else.
func TestUnpackAllocatesTheBytesAlone(t *testing.T) {
	want := script(3 << 20)
	whole, f := packed(t, want)
	z := inside(t, whole, f)
	least := uint64(1 << 62)
	for range 10 { // the race detector's pool forgets now and then
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		if _, err := Unpack(z, f.UncompressedSize64, f.CRC32); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&b)
		least = min(least, b.TotalAlloc-a.TotalAlloc)
	}
	if limit := uint64(len(want)) * 11 / 10; least > limit {
		t.Fatalf("unpacking %d bytes allocated %d, want under %d", len(want), least, limit)
	}
}
