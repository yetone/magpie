package gateway

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// refusedAlone starts a test with nothing refused, and leaves nothing of it.
func refusedAlone(t *testing.T) {
	t.Helper()
	clearRefused := func() {
		refusedSeals.Lock()
		defer refusedSeals.Unlock()
		refusedSeals.m, refusedSeals.bound = map[string]sealsRefused{}, mapBound{}
	}
	clearRefused()
	t.Cleanup(clearRefused)
}

// sealsFrom are n seals, no other call's when from is n or more apart.
func sealsFrom(from, n int) [][sha256.Size]byte {
	ss := make([][sha256.Size]byte, n)
	for i := range ss {
		binary.BigEndian.PutUint64(ss[i][:], uint64(from+i+1))
	}
	return ss
}

func sealsKeptIn(k string) (seals map[[sha256.Size]byte]bool) {
	refusedSeals.Lock()
	defer refusedSeals.Unlock()
	return refusedSeals.m[k].seals
}

// A request reads what its conversation was refused with the lock let go
// (withoutRefused, withoutRefusedCarry), so more refused meanwhile is never
// written into the map it has: Go ends the whole process for a map read as
// it is written.
func TestRefusedSealsNeverWrittenInPlace(t *testing.T) {
	refusedAlone(t)
	noteRefused("g|conv", "acct", sealsFrom(0, 3))
	had := sealsKeptIn("g|conv|acct")
	noteRefused("g|conv", "acct", sealsFrom(100, 3))
	if len(had) != 3 {
		t.Fatalf("the seals a request was reading went from 3 to %d", len(had))
	}
	now := sealsKeptIn("g|conv|acct")
	for _, s := range append(sealsFrom(0, 3), sealsFrom(100, 3)...) {
		if !now[s] {
			t.Fatalf("refused %x forgotten: %d kept", s[:8], len(now))
		}
	}
}

// Requests of one conversation at once, some refused as the others leave
// out what was refused before (sub-agents of one Codex session do it).
func TestRefusedSealsReadAsMoreAreRefused(t *testing.T) {
	refusedAlone(t)
	item := `{"type":"reasoning","summary":[],"encrypted_content":"sealed-elsewhere"}`
	body := []byte(`{"model":"m","input":[` + strings.Repeat(item+",", 200) + `{"role":"user","content":"hi"}]}`)
	noteRefused("g|conv", "acct", [][sha256.Size]byte{sha256.Sum256([]byte("sealed-elsewhere"))})
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for i := range 100 {
				noteRefused("g|conv", "acct", sealsFrom((g*100+i)*20, 20))
			}
		})
		wg.Go(func() {
			for range 100 {
				if b, ok := withoutRefused("g|conv", "acct", body); !ok || strings.Contains(string(b), "sealed-elsewhere") {
					t.Errorf("sent what was refused: changed %v", ok)
					return
				}
			}
		})
	}
	wg.Wait()
}

// The seals a vendor refused are bytes the caller wrote, so what is kept of
// them has a bound: in one conversation, and in all of them.
func TestRefusedSealsBounded(t *testing.T) {
	refusedAlone(t)
	const most, kept = 16384, 524288
	noteRefused("g|big", "acct", sealsFrom(0, 100_000))
	noteRefused("g|big", "acct", sealsFrom(100_000, 100))
	big := sealsKeptIn("g|big|acct")
	if len(big) > most {
		t.Errorf("one conversation keeps %d refused seals, want at most %d", len(big), most)
	}
	for _, s := range sealsFrom(100_000, 100) {
		if !big[s] {
			t.Fatal("the seals refused last aren't remembered")
		}
	}
	for c := range 40 {
		noteRefused(fmt.Sprintf("g|conv-%d", c), "acct", sealsFrom(c*20_000, 16_000))
	}
	refusedSeals.Lock()
	n := 0
	for _, r := range refusedSeals.m {
		n += len(r.seals)
	}
	_, first := refusedSeals.m["g|big|acct"]
	last := len(refusedSeals.m["g|conv-39|acct"].seals)
	refusedSeals.Unlock()
	if n > kept {
		t.Errorf("%d refused seals kept in all, want at most %d", n, kept)
	}
	if first {
		t.Error("the conversation longest unused is still kept")
	}
	if last != 16_000 {
		t.Errorf("the conversation just refused keeps %d of its 16000 seals", last)
	}
}
