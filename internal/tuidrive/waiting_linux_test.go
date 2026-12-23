package tuidrive

import (
	"testing"
	"time"
)

func TestStatProcess(t *testing.T) {
	const rest = " S 100 101 101 0 -1 4194304 90 0 0 0 0 0 0 0 20 0 1 0 5000 2621440 400 18446744073709551615"
	for line, name := range map[string]string{
		"101 (security)" + rest:     "security",
		"101 (a (b) c) d)" + rest:   "a (b) c) d",
		"101 (tmux: server)" + rest: "tmux: server",
	} {
		p, ok := statProcess([]byte(line), 53*time.Second)
		if want := (process{101, 100, 3 * time.Second, name}); !ok || p != want {
			t.Errorf("%q: %+v %v", line, p, ok)
		}
	}
	for _, line := range []string{"", "101 (x)", "101 x S 100", "x (x)" + rest, "101 (x) S 100 101"} {
		if p, ok := statProcess([]byte(line), time.Minute); ok {
			t.Errorf("%q read as %+v", line, p)
		}
	}
}
