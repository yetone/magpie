package usage

import (
	"math"

	"github.com/yetone/magpie/internal/sessions"
)

// knownSources is what requests-v1.bin says of each session file: its
// sourceKnown, found by the file's path. The paths of the files listed are
// the listing's own strings: a copy of each one's path, which the index
// had to itself, was most of what the map of them held, for as long as the
// page was open.
type knownSources struct {
	at map[string]int32 // the place in of
	of []sourceKnown
}

// neverKnown is the latest of a file listed that the index has nothing of.
const neverKnown = math.MinInt64

// readKnownSources reads what the index has for (root, meta), sources
// being the files listed. One it has and the listing doesn't is kept too,
// under a path of its own: a folder that couldn't be listed comes back.
func readKnownSources(root, meta string, sources []*sessions.CallSource) knownSources {
	var k knownSources
	readDiskEntries(requestDiskPath(), requestDiskBinary(), root, meta, func(raw []byte, _ *diskMapping) bool {
		path, known, ok := diskEntryKnown(raw)
		if !ok {
			return false
		}
		if k.at == nil {
			k.at = make(map[string]int32, len(sources))
			k.of = make([]sourceKnown, len(sources))
			for i, s := range sources {
				k.at[s.Path] = int32(i)
				k.of[i].latest = neverKnown
			}
		}
		if i, listed := k.at[string(path)]; listed {
			k.of[i] = known
			return true
		}
		k.at[string(path)] = int32(len(k.of))
		k.of = append(k.of, known)
		return true
	})
	return k
}

// known is what the index had of the file at path.
func (k knownSources) known(path string) (sourceKnown, bool) {
	i, ok := k.at[path]
	if !ok || k.of[i].latest == neverKnown {
		return sourceKnown{}, false
	}
	return k.of[i], true
}
