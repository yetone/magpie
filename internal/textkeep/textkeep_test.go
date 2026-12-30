package textkeep

import (
	"bytes"
	"encoding/hex"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// words is n bytes that no other call gives.
func words(n int) []byte {
	b := make([]byte, n/2+1)
	for i := range b {
		b[i] = byte(rand.Uint32())
	}
	return []byte(hex.EncodeToString(b))[:n]
}

// blocksKept is how many blocks are kept once what is let go is collected.
func blocksKept(t *testing.T, want int) {
	t.Helper()
	n := 0
	for range 200 {
		runtime.GC()
		kept.mu.Lock()
		n = len(kept.blocks)
		kept.mu.Unlock()
		if n == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d blocks kept, want %d", n, want)
}

func TestTextComesBack(t *testing.T) {
	for _, n := range []int{0, 1, 100, blockLen - 1, blockLen, blockLen + 1, 3 * blockLen, 3*blockLen + 77, 5 << 20} {
		for name, b := range map[string][]byte{"words": words(n), "one letter": bytes.Repeat([]byte("a"), n)} {
			was := bytes.Clone(b)
			k := Keep(b)
			clear(b) // a request's buffer is written over once it is done
			if got := k.Bytes(); !bytes.Equal(got, was) || k.Len() != n || k.String() != string(was) {
				t.Errorf("%s, %d bytes: %d back, Len %d", name, n, len(got), k.Len())
			}
			if s := KeepString(string(was)).String(); s != string(was) {
				t.Errorf("%s, %d bytes: KeepString gives %d back", name, n, len(s))
			}
		}
	}
	if Keep(nil) != nil || KeepString("") != nil {
		t.Error("an empty text is kept")
	}
}

// A conversation's requests, each the one before with a turn added, keep
// what they share once, and a block goes with the last text that has it.
func TestTextsShareTheirStart(t *testing.T) {
	blocksKept(t, 0)
	talk := words(20 * blockLen)
	var texts []*Text
	var all Tally
	for i := range 10 {
		k := Keep(append(bytes.Clone(talk[:(10+i)*blockLen]), "end"...))
		texts = append(texts, k)
		all.Add(k)
	}
	var last Tally
	last.Add(texts[9])
	if all.Blocks() != 19 || last.Blocks() != 19 {
		t.Fatalf("%d blocks for ten requests, %d for the last, want 19 for both", all.Blocks(), last.Blocks())
	}
	if d := all.Size() - last.Size(); d < 0 || d > 1000 {
		t.Fatalf("ten requests take %d bytes more than the last one", d)
	}
	for _, k := range texts[:9] {
		all.Drop(k)
	}
	if all.Size() != last.Size() || all.Blocks() != last.Blocks() {
		t.Fatalf("after nine went: %d bytes in %d blocks, want %d in %d", all.Size(), all.Blocks(), last.Size(), last.Blocks())
	}
	all.Drop(texts[9])
	if all.Size() != 0 || all.Blocks() != 0 {
		t.Fatalf("after all went: %d bytes in %d blocks", all.Size(), all.Blocks())
	}
	blocksKept(t, 19)
	first := texts[0]
	clear(texts)
	blocksKept(t, 10)
	if got := first.Bytes(); !bytes.Equal(got[:10*blockLen], talk[:10*blockLen]) {
		t.Fatal("the first request changed")
	}
	runtime.KeepAlive(first)
	first = nil
	blocksKept(t, 0)
}

// Texts that start apart share no block, though a block of each is the
// same: what comes back is each one's own.
func TestTextsShareOnlyTheSameStart(t *testing.T) {
	same := strings.Repeat("y", blockLen)
	var y Tally
	var texts []*Text
	want := []string{strings.Repeat("a", blockLen) + same + "end a", strings.Repeat("b", blockLen) + same + "end b", same + same + "end"}
	for _, s := range want {
		texts = append(texts, KeepString(s))
		y.Add(texts[len(texts)-1])
	}
	for i, k := range texts {
		if k.String() != want[i] {
			t.Errorf("text %d changed", i)
		}
	}
	if y.Blocks() != 6 {
		t.Errorf("%d blocks kept, want 6", y.Blocks())
	}
}

// Two requests that say the same at once keep one block between them, and
// the end of a block whose place a new one took doesn't drop the new one.
func TestABlockBroughtMeanwhile(t *testing.T) {
	blocksKept(t, 0)
	b := words(blockLen)
	keys := keysOf(b)
	first := Keep(b)
	late := &Text{n: len(b), blocks: make([]*block, 1)} // looked before first was kept
	keepNew(late, b, keys)
	if late.blocks[0] != first.blocks[0] {
		t.Error("the same block is kept twice")
	}
	forget(keys[0]) // an earlier block's end, told late
	if next := Keep(b); next.blocks[0] != first.blocks[0] {
		t.Error("a block in use was dropped")
	}
	runtime.KeepAlive(first)
}

// Requests kept, read and let go at once each come back whole.
func TestTextsAtOnce(t *testing.T) {
	talk := words(12 * blockLen)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 60 {
				b := append(bytes.Clone(talk[:(i+g)%12*blockLen+i]), byte('a'+g))
				k := Keep(b)
				if i%16 == 0 {
					runtime.GC()
				}
				if !bytes.Equal(k.Bytes(), b) {
					t.Errorf("text %d of %d changed", i, g)
				}
			}
		})
	}
	wg.Wait()
	blocksKept(t, 0)
}
