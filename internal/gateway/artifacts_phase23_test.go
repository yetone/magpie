package gateway

import (
	"testing"
	"time"
)

func TestPhase23CallClosingWarningAndExpiry(t *testing.T) {
	origMax, origLead := callMaxDuration, callClosingLead
	callMaxDuration = 100 * time.Millisecond
	callClosingLead = 40 * time.Millisecond
	t.Cleanup(func() {
		callMaxDuration = origMax
		callClosingLead = origLead
	})

	start := time.Now().UTC()
	cs := &callSession{id: "call_p23", artID: "art_p23", createdAt: start}

	// Well before closing lead: no warning, not expired.
	warn, expired, rem := cs.closingCheck(start.Add(30 * time.Millisecond))
	if warn || expired || rem <= 40 {
		t.Fatalf("before lead: warn=%v expired=%v rem=%d", warn, expired, rem)
	}

	// Inside closing lead window: fires warning exactly once.
	warn, expired, rem = cs.closingCheck(start.Add(75 * time.Millisecond))
	if !warn || expired || rem <= 0 || rem > 40 {
		t.Fatalf("inside lead first check: warn=%v expired=%v rem=%d", warn, expired, rem)
	}
	warn2, expired2, _ := cs.closingCheck(start.Add(85 * time.Millisecond))
	if warn2 || expired2 {
		t.Fatalf("inside lead second check should not repeat warning: warn=%v expired=%v", warn2, expired2)
	}

	// Past max duration: reports expired.
	warn3, expired3, rem3 := cs.closingCheck(start.Add(110 * time.Millisecond))
	if warn3 || !expired3 || rem3 != 0 {
		t.Fatalf("past max duration: warn=%v expired=%v rem=%d", warn3, expired3, rem3)
	}
}
