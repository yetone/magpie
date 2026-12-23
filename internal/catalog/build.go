package catalog

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// Build is the magpie running, set by main ("dev" for a build given no
// version).
//
// It is part of CacheKey because an answer comes of the catalog and of the
// rules that read it, and only the catalog was named: a magpie that prices
// a model the one before had no price for showed the old sums of finished
// days until models.dev next changed a price of the user's, a dated
// DeepSeek at $0 beside the same calls priced. Each build asks once more
// what its rows ask of the catalog (usage's catalogBase); answered as
// before, nothing is counted again. No one has to say that a rule changed.
var Build = "dev"

// buildKey names Build, and which file it is where the version doesn't: a
// release's version (v0.1.42) is its own, while a build of a tree says
// "dev" or git's description of it, the same for two builds of a changed
// tree. Where that file can't be told either (ownFile), two such builds
// have one name: the second asks nothing again until the catalog changes.
func buildKey() string {
	n := 0
	for part := range strings.SplitSeq(strings.TrimPrefix(Build, "v"), ".") {
		if n++; part == "" || strings.Trim(part, "0123456789") != "" {
			n = 0
			break
		}
	}
	if n == 3 {
		return Build
	}
	return Build + "@" + ownFile()
}

// ownFile is the size and time of the file this process was started from,
// or "" when it can't be told, asked once: a newer build put in its place
// is not the one running.
var ownFile = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	st, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
})
