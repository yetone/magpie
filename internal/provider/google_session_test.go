package provider

import "testing"

// A request is anyone's JSON: a part that is no object panicked, in the
// goroutine that sends an Antigravity request (#11727).
func TestAntigravitySessionWithAnOddPart(t *testing.T) {
	text := map[string]any{"text": "hello"}
	turn := func(parts ...any) map[string]any {
		return map[string]any{"contents": []any{map[string]any{"role": "user", "parts": parts}}}
	}
	want := antigravitySession(turn(text))
	for _, odd := range []any{"a", 1.0, nil, []any{}} {
		if got := antigravitySession(turn(odd, text)); got != want {
			t.Errorf("a part %v before the text: %q, want %q", odd, got, want)
		}
	}
}
