package gateway

import (
	"bytes"
	"encoding/base64"
	"hash/maphash"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// keptHeap is the live heap after a collection.
func keptHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// A kept picture is held as its bytes, a quarter less than its base64,
// and every reader still gets the base64 it was sent, byte for byte.
// The Routing card's pictures were 30 MB of base64 resident 26h into a
// real session.
func TestKeptImagesHoldTheirBytes(t *testing.T) {
	const n, size = 8, 1 << 20
	imgs := make([]string, n)
	total := 0
	for i := range imgs {
		imgs[i] = dsBigPNG(size, "raw-"+strconv.Itoa(i))
		total += len(imgs[i])
	}
	n0, size0 := keptImagesHolding()
	before := keptHeap()
	ids := make([]int64, n)
	for i, im := range imgs {
		ids[i] = keepImage([]byte(im))
	}
	held := int64(keptHeap()) - int64(before)
	defer letGoImages(ids)
	t.Logf("%d pictures, %d B of base64: %d B held (%.0f%%)", n, total, held, 100*float64(held)/float64(total))
	if held > int64(total)*85/100 {
		t.Errorf("kept pictures take %d B for %d B of base64: held as base64", held, total)
	}
	// the cap still counts base64, so it keeps as many pictures
	if c, s := keptImagesHolding(); c != n0+n || s != size0+total {
		t.Errorf("%d pictures, %d B counted; want %d, %d", c, s, n0+n, size0+total)
	}
	for i, id := range ids {
		ref := strconv.FormatInt(id, 10)
		got, ok := keptImageOf(ref)
		if !ok || got != imgs[i] {
			t.Fatalf("picture %d read back changed (%v)", i, ok)
		}
		url := dataImage("data:image/png;base64," + imageRef + ref)
		if url != "data:image/png;base64,"+imgs[i] {
			t.Fatalf("picture %d's data URL: %.80s", i, url)
		}
		if b, ok := keptImageBytes(ref); !ok || base64.StdEncoding.EncodeToString(b) != imgs[i] {
			t.Fatalf("picture %d's bytes read back changed (%v)", i, ok)
		}
	}
}

// Base64 the strict decoder wouldn't write back byte for byte (its last
// bits not zero, no padding, a line break) is kept as it came, so a
// reader still gets those exact bytes.
func TestKeptImagesKeepOddBase64AsSent(t *testing.T) {
	raw := make([]byte, 49153) // one byte past a multiple of 3: "==" ends it
	copy(raw, "\x89PNG\r\n\x1a\nodd")
	for i := 12; i < len(raw); i++ {
		raw[i] = byte(i * 13)
	}
	canon := base64.StdEncoding.EncodeToString(raw)
	const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	at := len(canon) - 3 // the char before "==" carries 2 bits and 4 zeros
	lowBits := canon[:at] + string(abc[strings.IndexByte(abc, canon[at])|1]) + "=="
	for name, s := range map[string]string{
		"canonical": canon,
		"low bits":  lowBits,
		"unpadded":  strings.TrimRight(canon, "="),
		"wrapped":   canon[:76] + "\r\n" + canon[76:],
	} {
		id := keepImage([]byte(s))
		ref := strconv.FormatInt(id, 10)
		got, ok := keptImageOf(ref)
		b, bok := keptImageBytes(ref)
		letGoImages([]int64{id})
		if !ok || got != s {
			t.Errorf("%s: read back changed (%v)", name, ok)
		}
		if name != "unpadded" && (!bok || !bytes.Equal(b, raw)) {
			t.Errorf("%s: its bytes read back changed (%v, %d B)", name, bok, len(b))
		}
	}
}

// A picture sent again keeps its id; two pictures whose hashes meet are
// both kept, each read back as it was sent, and the one found by the
// hash goes with its own last body only.
func TestKeptImagesFoundAgainByTheirBytes(t *testing.T) {
	a, b := dsBigPNG(64<<10, "again-a"), dsBigPNG(64<<10, "again-b")
	ia := keepImage([]byte(a))
	if again := keepImage([]byte(a)); again != ia {
		t.Fatalf("a sent again kept as %d, want %d", again, ia)
	}
	letGoImages([]int64{ia})
	// b forced onto a's hash
	ib := keepImageSum([]byte(b), maphash.Bytes(keptSeed, []byte(a)))
	if ib == ia {
		t.Fatal("b taken for a: their hashes meet")
	}
	if ib2 := keepImageSum([]byte(b), maphash.Bytes(keptSeed, []byte(a))); ib2 == ia {
		t.Fatal("b sent again taken for a")
	} else {
		letGoImages([]int64{ib2})
	}
	for _, c := range []struct {
		id   int64
		want string
	}{{ia, a}, {ib, b}} {
		if got, ok := keptImageOf(strconv.FormatInt(c.id, 10)); !ok || got != c.want {
			t.Errorf("%d read back changed (%v)", c.id, ok)
		}
	}
	letGoImages([]int64{ib})
	if again := keepImage([]byte(a)); again != ia {
		t.Errorf("a lost its place when b went: kept as %d, want %d", again, ia)
	}
	letGoImages([]int64{ia, ia})
	if _, ok := keptImageOf(strconv.FormatInt(ia, 10)); ok {
		t.Error("a outlived every body naming it")
	}
}

// Requests keeping and letting go of the same pictures at once each get
// the picture they sent.
func TestKeptImagesKeptAtOnce(t *testing.T) {
	imgs := []string{dsBigPNG(16<<10, "once-a"), dsBigPNG(16<<10, "once-b"), dsBigPNG(16<<10, "once-c")}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				im := imgs[(g+i)%len(imgs)]
				id := keepImage([]byte(im))
				if got, ok := keptImageOf(strconv.FormatInt(id, 10)); !ok || got != im {
					t.Errorf("kept %d read back changed (%v)", id, ok)
				}
				letGoImages([]int64{id})
			}
		}()
	}
	wg.Wait()
}

// A lean body is kept a while (keepBody), so it holds no room past its
// own bytes: three 1 MB screenshots out of a 4 MB request leave a few
// KB of text, not a buffer sized to the request.
func TestLeanBodyHoldsNoSpareRoom(t *testing.T) {
	text := strings.Repeat("what is on this screen? ", 200)
	var b strings.Builder
	b.WriteString(`{"messages":[{"role":"user","content":[{"type":"text","text":"` + text + `"}`)
	for i := range 3 {
		b.WriteString(`,{"type":"image_url","image_url":{"url":"data:image/png;base64,` + dsBigPNG(1<<20, "spare-"+strconv.Itoa(i)) + `"}}`)
	}
	b.WriteString(`]}]}`)
	for _, keep := range []bool{false, true} {
		lean, kept := leanImages([]byte(b.String()), keep)
		letGoImages(kept)
		if len(lean) > 8<<10 {
			t.Fatalf("keep %v: lean body %d B: pictures not taken out", keep, len(lean))
		}
		if cap(lean) != len(lean) {
			t.Errorf("keep %v: lean body of %d B holds %d B", keep, len(lean), cap(lean))
		}
	}
}
