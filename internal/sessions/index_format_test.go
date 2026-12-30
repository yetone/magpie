package sessions

import (
	"maps"
	"strconv"
	"strings"
	"testing"
)

// IndexFormat changes with cacheVersion and with each agent's parse.
func TestIndexFormatNamesEachParse(t *testing.T) {
	was := IndexFormat()
	if !strings.HasPrefix(was, "sessions-v"+strconv.Itoa(cacheVersion)+",") {
		t.Errorf("%q doesn't name cacheVersion %d", was, cacheVersion)
	}
	versions := parseVersions
	t.Cleanup(func() { parseVersions = versions })
	seen := map[string]string{was: "none"}
	for agent := range versions {
		parseVersions = maps.Clone(versions)
		parseVersions[agent]++
		now := IndexFormat()
		if other, ok := seen[now]; ok {
			t.Errorf("a new parse of %s reads as that of %s: %q", agent, other, now)
		}
		seen[now] = agent
	}
	parseVersions = versions
	for range 20 { // a map's order changes from one reading to the next
		if now := IndexFormat(); now != was {
			t.Fatalf("one format has two names: %q and %q", was, now)
		}
	}
}
