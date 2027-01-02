package plugin

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What a plugin left of its load is collected before the rest goes on top
// of it, once the process has grown by GROWN, 4 MB, since the loads began or
// it was last collected. The plugins here say what the process holds.
func TestLoadsLeavingsAreCollected(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("LEAVINGS_LOG", log)
	// each loads once the one before it has, a turn of the event loop later
	// at least, for the host to see that one loaded, and then the process
	// holds mb more than when the first did
	leaves := func(name, after, mb string) string {
		return exitPlugin(t, name, `import { appendFileSync } from "node:fs"
const log = (s) => appendFileSync(process.env.LEAVINGS_LOG, s + "\n")
const g = globalThis
if (!g.leavings) {
  const { rss } = process.memoryUsage(), gc = Bun.gc
  g.leavings = { mb: 0, last: "" }
  process.memoryUsage = () => ({ rss: rss + g.leavings.mb * 1048576 })
  Bun.gc = (now) => { log("collected " + now); return gc(now) }
}
export const Leaves = async () => {
  do await new Promise((r) => setTimeout(r, 1))
  while (g.leavings.last !== "`+after+`")
  log("`+name+`")
  g.leavings = { mb: `+mb+`, last: "`+name+`" }
  return {}
}
`)
	}
	ls := hostWith(t, ctx, leaves("much", "", "64"), leaves("little", "much", "67"), leaves("more", "little", "68"), leaves("none", "more", "68"))
	for name, l := range ls {
		if l.Error != "" {
			t.Errorf("%s isn't loaded: %s", name, l.Error)
		}
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"much", "collected true", "little", "more", "collected true", "none"}
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
		t.Errorf("the loads and the collections went\n%q, want\n%q", got, want)
	}
}
