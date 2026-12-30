package usage

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

// IndexFormats changes with each index's own format: one left out would
// have the first page after an update make that index, not the warm-up.
func TestIndexFormatsNameEachIndex(t *testing.T) {
	was := IndexFormats()
	rows, logs := requestDiskBinary, logDiskBinary
	t.Cleanup(func() { requestDiskBinary, logDiskBinary = rows, logs })
	requestDiskBinary = func() string { return "other rows" }
	if IndexFormats() == was {
		t.Error("the calls' rows written another way: the formats read the same")
	}
	requestDiskBinary = rows
	logDiskBinary = func() string { return "other logs" }
	if IndexFormats() == was {
		t.Error("the logs written another way: the formats read the same")
	}
	logDiskBinary = logs
	if IndexFormats() != was {
		t.Error("the same indexes have two names")
	}
	parts := strings.Split(was, " ")
	for name, part := range map[string]string{
		"the settled days' counts": settledCountVersion,
		"the digests":              strings.TrimSpace(sourceDigestsMagic),
	} {
		if !slices.Contains(parts, part) {
			t.Errorf("%s (%q) aren't in %q", name, part, was)
		}
	}
	// a call shard's format is in the rows' name
	if sessions.CallCacheVersion() == "" || sourceKey(rowSource, sessions.CallCacheVersion()) != rows() {
		t.Error("the calls' shards aren't in the rows' name")
	}
}
