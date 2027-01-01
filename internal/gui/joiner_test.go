package gui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestJoinerKeepsWhatItGave: every string a joiner gives stays as it was
// while it writes more, past the room it was made with and into buffers
// it grows, for empty and long parts too.
func TestJoinerKeepsWhatItGave(t *testing.T) {
	j := sized(12)
	var got, want []string
	for i := range 500 {
		a, b := "relay", fmt.Sprintf("m-%d", i)
		switch i % 50 {
		case 7:
			a = ""
		case 8:
			b = ""
		case 9:
			b = strings.Repeat("x", 2000)
		}
		got = append(got, j.join(a, b))
		want = append(want, a+"/"+b)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}

// TestModelRefsShareOneBuffer: a provider's model refs, one a model, are
// written into one buffer made for the list, not a string each.
func TestModelRefsShareOneBuffer(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	ids := make([]string, 100)
	for i := range ids {
		ids[i] = fmt.Sprintf("vendor/model-%d", i)
	}
	refs := make([]string, 0, len(ids))
	n := testenv.AllocsPerRun(50, func() {
		refs = refs[:0]
		j := sized(len(ids) * len("relay/vendor/model-00"))
		for _, id := range ids {
			refs = append(refs, j.join("relay", id))
		}
	})
	if refs[42] != "relay/vendor/model-42" {
		t.Fatalf("ref %q", refs[42])
	}
	if n > 1 {
		t.Errorf("100 refs: %v allocations, want 1", n)
	}
}
