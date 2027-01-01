package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestSeenStampLooksOnce: every request a plugin serves and every list of
// the plugins asks for seenStamp. plugins.json and bun's three files are
// looked at once for it, not once for each of its halves, and the stamp
// still has both: plugins.json's, then the path plugins'.
func TestSeenStampLooksOnce(t *testing.T) {
	storeSandbox(t)
	writeList(t, `{"plugins":[{"spec":"@magpie-community/opencode-x-auth"}]}`)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"package.json", "bun.lock"} {
		if err := os.WriteFile(filepath.Join(Dir(), f), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := seenStamp()
	ls, ps, ok := strings.Cut(st, "|")
	if !ok || ls != listStamp() || ps != pathsStamp() || strings.Count(ls, ";") != 4 || strings.Count(ls, " ") != 3 {
		t.Fatalf("stamp %q", st)
	}
	allocs := testenv.AllocsPerRun(200, func() { _ = seenStamp() })
	r := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			_ = seenStamp()
		}
	})
	t.Logf("seenStamp: %d ns, %d B, %.0f allocations", r.NsPerOp(), r.AllocedBytesPerOp(), allocs)
	if allocs > 24 {
		t.Fatalf("seenStamp made %.0f allocations: plugins.json and bun's files looked at twice?", allocs)
	}
}
