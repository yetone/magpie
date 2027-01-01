package gateway

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestChatChoiceIndexDigitIsTheSame: a lone digit reads as the slow path
// reads it, and the cases around it are unchanged.
func TestChatChoiceIndexDigitIsTheSame(t *testing.T) {
	for i := range 10 {
		got, ok := chatChoiceIndex(json.RawMessage(fmt.Sprint(i)))
		if !ok || got != fmt.Sprint(i) {
			t.Fatalf("%d: %q %v", i, got, ok)
		}
	}
	for raw, want := range map[string]string{`10`: "10", `"3"`: "3", `1.0`: "1", `"0"`: "0", `23`: "23"} {
		if got, ok := chatChoiceIndex(json.RawMessage(raw)); !ok || got != want {
			t.Fatalf("%s: %q %v, want %q", raw, got, ok, want)
		}
	}
	for _, raw := range []string{``, `null`, `-1`, `"x"`, `1.5`, `x`, `-`} {
		if got, ok := chatChoiceIndex(json.RawMessage(raw)); ok {
			t.Fatalf("%q read as %q", raw, got)
		}
	}
}

// TestChatChoiceIndexZeroCostsNothing: the index nearly every chunk
// carries is read without an allocation; each chunk made three.
func TestChatChoiceIndexZeroCostsNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocations counted without -race")
	}
	raw := json.RawMessage(`0`)
	if n := testenv.AllocsPerRun(100, func() { chatChoiceIndex(raw) }); n != 0 {
		t.Fatalf("%v allocations reading index 0", n)
	}
}
