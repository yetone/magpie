package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/sessions"
)

// How many requests a day over had is counted once and kept on disk
// (history-counts.json, beside the other caches). They were kept in memory
// alone, so the first look of each run unzipped every day of the history,
// up to historyBytes of .gz, to count its lines: 0.95 s of a start's 3.5 s
// of CPU, of 29 days in 77 MB (#2278).

// historyCounts is the file: the history's folder, and the requests of each
// .gz there by its name.
type historyCounts struct {
	Dir  string                  `json:"dir"`
	Days map[string]historyCount `json:"days"`
}

// historyCount is a .gz's requests, as of its size and when it was written:
// a day a late route was added to is a file written anew, and counted again.
type historyCount struct {
	Size int64 `json:"size"`
	Mod  int64 `json:"mod"` // unix ns
	N    int   `json:"n"`
}

func historyCountsPath() string {
	return filepath.Join(filepath.Dir(sessions.CachePath()), "history-counts.json")
}

// keptCounts are the counts kept of dir's files, by path: none of a file
// that can't be read, or of another folder's.
func keptCounts(dir string) map[string]counted {
	out := map[string]counted{}
	b, err := os.ReadFile(historyCountsPath())
	if err != nil {
		return out
	}
	var doc historyCounts
	if json.Unmarshal(b, &doc) != nil || doc.Dir != dir {
		return out
	}
	for name, c := range doc.Days {
		out[filepath.Join(dir, name)] = counted{size: c.Size, mod: c.Mod, n: c.N, whole: true}
	}
	return out
}

// keepCounts writes the counts of files' .gz, those read to their end: one
// that couldn't be read is counted again by the next run. A failed write
// costs the next run the count.
func keepCounts(dir string, files []dayFile, counts map[string]counted) {
	doc := historyCounts{Dir: dir, Days: map[string]historyCount{}}
	for _, d := range files {
		if c := counts[d.path]; c.whole && strings.HasSuffix(d.path, ".gz") {
			doc.Days[filepath.Base(d.path)] = historyCount{Size: c.size, Mod: c.mod, N: c.n}
		}
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return
	}
	path := historyCountsPath()
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	_ = edit.WriteAtomic(path, b)
}
