package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func hashedID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:5])
}

// A key's fingerprint is its hash's first five bytes, written as hex,
// whether it was written before or not, past the memo's cap too.
func TestKeyIDAsHashed(t *testing.T) {
	keys := []string{"", "k", "sk-ant-api03-" + fmt.Sprint(rand.Int64()), "密钥"}
	for i := 0; i < 3*keyIDsCap; i++ {
		keys = append(keys, fmt.Sprintf("sk-%d-%x", i, rand.Uint64()))
	}
	for round := 0; round < 3; round++ {
		for _, k := range keys {
			if got, want := keyID(k), hashedID(k); got != want {
				t.Fatalf("keyID(%q) = %q, want %q", k, got, want)
			}
		}
	}
	keyIDs.RLock()
	n := len(keyIDs.of)
	keyIDs.RUnlock()
	if n > keyIDsCap {
		t.Fatalf("keyIDs holds %d fingerprints, more than %d", n, keyIDsCap)
	}
}

// A key named before is named again with nothing made: every key list of
// a Providers refresh names each key.
func TestKeyIDMadeOnce(t *testing.T) {
	if raceOn {
		t.Skip("allocations are counted without -race")
	}
	for _, k := range []string{"sk-short", "sk-ant-api03-" + "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-xyzAA"} {
		want := keyID(k)
		if n := testenv.AllocsPerRun(100, func() {
			if keyID(k) != want {
				t.Fatal("keyID changed")
			}
		}); n != 0 {
			t.Errorf("keyID of a %d-byte key named before: %v allocations, want none", len(k), n)
		}
	}
}

func TestKeyIDHeldConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				k := fmt.Sprintf("key-%d", (i*7+g)%3000)
				if keyID(k) != hashedID(k) {
					t.Errorf("keyID(%q) wrong", k)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
