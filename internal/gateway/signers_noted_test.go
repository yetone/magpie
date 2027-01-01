package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// leastAllocs is the fewest of five AllocsPerRun measurements. Mallocs is
// process-wide, so an allocation from a goroutine another test left running
// can land in one round, while an allocation in f appears in every round.
func leastAllocs(runs int, f func()) float64 {
	least := testenv.AllocsPerRun(runs, f)
	for range 4 {
		least = min(least, testenv.AllocsPerRun(runs, f))
	}
	return least
}

// TestSignersNotedOnce: a stream's signatures are noted as its
// provider's, a tool call's in its id and a text's, every event reaches
// the emit of the event being decoded, and an event allocates nothing of
// the wrapper's own.
func TestSignersNotedOnce(t *testing.T) {
	fresh(t)
	const callSig, textSig = "Y2FsbC1zaWctb25l", "dGV4dC1zaWctdHdv"
	evs := map[string]Event{
		"call": {Kind: KToolStart, ID: signedID("call_1", callSig), Name: "Read"},
		"sig":  {Kind: KTextSig, Text: textSig},
		"text": {Kind: KText, Text: "Hello"},
	}
	dec := signersNoted(func(data string, emit func(Event)) error {
		emit(evs[data])
		return nil
	}, "peta-gemini")
	for _, data := range []string{"call", "sig", "text"} {
		var got []Event
		if err := dec(data, func(ev Event) { got = append(got, ev) }); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Kind != evs[data].Kind || got[0].ID != evs[data].ID || got[0].Text != evs[data].Text {
			t.Fatalf("%s: emitted %+v", data, got)
		}
	}
	for _, sig := range []string{callSig, textSig} {
		if by := signerOf(sig); by != "peta-gemini" {
			t.Errorf("%s noted as %q's", sig, by)
		}
	}
	if signerOf("bm90LXNlZW4=") != "" {
		t.Error("a signature never seen has a signer")
	}
	n := 0
	emit := func(Event) { n++ }
	if a := leastAllocs(50, func() { dec("text", emit) }); a != 0 && !raceOn {
		t.Errorf("%.0f allocations an event, want 0", a)
	}
	if n == 0 {
		t.Fatal("the text event was not emitted")
	}
}
