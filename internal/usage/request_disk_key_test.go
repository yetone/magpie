package usage

import "testing"

// rowSourceKey is requestDiskBinary as of the last change that meant to
// re-key requests-v1.bin. A byte changed in a rowSource file, or a new
// call cache version, gives the file a new name, and every user's next
// start reads every call shard again: on a long history ~14 s of CPU and
// ~2.6 GB of allocations. e8e3a3eb2 (11-27), a610e77382 (12-06) and
// 570cf7fa7c (12-08) each did it for a small saving, and none of their
// bodies said so.
const rowSourceKey = "source 45264b5c0a44a7b479692b1b3549747fd255b6402d0452a89897d72ffcc9281e"

// When this is red, the change touched a file in rowSource's go:embed.
// Move the change out of it if it can live elsewhere (log_index.go and
// probes.go are logSource, a cheap re-read). If it can't, say in the
// commit body that every user's call shards are read again on upgrade,
// and set rowSourceKey to the key this prints.
func TestRowSourceKeyMovesOnPurpose(t *testing.T) {
	if got := requestDiskBinary(); got != rowSourceKey {
		t.Fatalf("requests-v1.bin is keyed anew, so every user reads every call shard again on upgrade.\n"+
			"Keep the change out of rowSource's files, or say so in the commit body and set rowSourceKey = %q", got)
	}
}
