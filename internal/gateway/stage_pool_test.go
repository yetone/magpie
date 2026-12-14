package gateway

import (
	"sync"
	"testing"
)

// TestStagesKeepArraysForTheNextReply: a long reply through ints, toolIDs
// and thinkSigs, read as passthrough reads it, allocates little once a
// reply before it gave its arrays back; each stage grew two afresh for
// every reply, ~110 KB a stage.
func TestStagesKeepArraysForTheNextReply(t *testing.T) {
	in := []byte(stageStream(3000, false))
	reply := func() {
		s := newAnthropicStages()
		for i := 0; i < len(in); i += 32 << 10 {
			s.write(in[i:min(i+32<<10, len(in))])
		}
		s.flush()
		s.free()
	}
	reply()
	if n := allocBytes(reply); n > 16<<10 && !raceOn {
		t.Errorf("%d bytes allocated a %d-byte reply, want at most %d", n, len(in), 16<<10)
	}
}

// TestStagesApartAtOnce: replies relayed at once, their stages' arrays
// given back and out again to another's, each come out as read alone,
// their edits made, in pieces of every size.
func TestStagesApartAtOnce(t *testing.T) {
	in := []byte(stageStream(400, true))
	relay := func(step int) string {
		s := newAnthropicStages()
		defer s.free()
		var got []byte
		for i := 0; i < len(in); i += step {
			got = append(got, s.write(in[i:min(i+step, len(in))])...)
		}
		got = append(got, s.flush()...)
		return string(saltedIDs.ReplaceAll(got, []byte(`"id":"SALTED"`)))
	}
	want := relay(len(in))
	var wg sync.WaitGroup
	bad := make(chan string, 16)
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 40 {
				step := []int{1, 7, 64, 1000, 4096, 32 << 10}[(g+i)%6]
				if got := relay(step); got != want {
					bad <- "a reply's stages gave another's bytes"
					return
				}
			}
		}()
	}
	wg.Wait()
	close(bad)
	for m := range bad {
		t.Fatal(m)
	}
}
