package settings

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// SavedAddrOf is asked for by every agent (through gateway.URL) while a
// page lists them: the same port's address isn't made again, and another
// port, or one out of range, gives its own.
func TestSavedAddrKeptForItsPort(t *testing.T) {
	if a := SavedAddrOf(Settings{Port: 3511}); a != "127.0.0.1:3511" {
		t.Fatal(a)
	}
	if !raceOn {
		s := Settings{Port: 3511}
		if n := testenv.AllocsPerRun(100, func() { _ = SavedAddrOf(s) }); n != 0 {
			t.Fatalf("the address made again for the same port: %v allocations a call", n)
		}
	}
	for _, c := range []struct {
		port int
		want string
	}{{3512, "127.0.0.1:3512"}, {0, "127.0.0.1:3425"}, {80, "127.0.0.1:3425"}, {3511, "127.0.0.1:3511"}} {
		if a := SavedAddrOf(Settings{Port: c.port}); a != c.want {
			t.Fatalf("port %d: %s, want %s", c.port, a, c.want)
		}
	}
}
