package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// URL is asked for by every agent's wiring, dozens of times a page's list
// of agents: the same address gives its URL without making it again, and
// another address gives its own.
func TestURLKeptForItsAddress(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "0.0.0.0:3498")
	if u := URL(); u != "http://127.0.0.1:3498" {
		t.Fatal(u)
	}
	if !raceOn {
		if n := testenv.AllocsPerRun(100, func() { _ = URL() }); n != 0 {
			t.Fatalf("URL made again for the same address: %v allocations a call", n)
		}
	}
	t.Setenv("MAGPIE_ADDR", "[::1]:3497")
	if u := URL(); u != "http://[::1]:3497" {
		t.Fatal(u)
	}
	t.Setenv("MAGPIE_ADDR", ":3496")
	if u := URL(); u != "http://127.0.0.1:3496" {
		t.Fatal(u)
	}
}
