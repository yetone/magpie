package usage

import "strings"

// IndexFormats names how the indexes on disk are written: the calls' rows
// (requests-v1.bin), the logs' (log-v1.bin), the settled days' counts and
// the digests and days they are found by. A magpie of another version with the same
// one reads them as they are, and has only what was written since to add.
func IndexFormats() string {
	return strings.Join([]string{requestDiskBinary(), logDiskBinary(), settledCountVersion, strings.TrimSpace(sourceDigestsMagic), strings.TrimSpace(chunkDaysMagic), pageDaysMagic}, " ")
}
