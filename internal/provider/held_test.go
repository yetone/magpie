package provider

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/netguard"
)

// The search for a remote magpie that moved dials every neighbour it
// lists, so it asks netguard.Hold about each.
func TestNeighboursHeld(t *testing.T) {
	asked := make(chan string, 2)
	t.Cleanup(netguard.Hold(func(addr string) error { asked <- addr; return errors.New("held here") }))
	ats := []string{"a.invalid:3425", "b.invalid:3425"}
	if got := dialable(context.Background(), ats); len(got) != 0 {
		t.Fatalf("dialled %v", got)
	}
	close(asked)
	var got []string
	for a := range asked {
		got = append(got, a)
	}
	slices.Sort(got)
	if !slices.Equal(got, ats) {
		t.Errorf("asked about %v, want %v", got, ats)
	}
}
