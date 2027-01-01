package usage

import "testing"

// rowSourceKey is requestDiskBinary as of the last change that meant to
// re-key requests-v1.bin. A byte changed in a rowSource file, or a new
// call cache version, gives the file a new name, and every user's next
// start reads every call shard again: on a long history ~14 s of CPU and
// ~2.6 GB of allocations. e8e3a3eb2 (11-27), a610e77382 (12-06) and
// 570cf7fa7c (12-08) each did it for a small saving, and none of their
// bodies said so. Media calls priced by what they made (tmr11235 on X,
// 12-13) moved it on purpose: the sums that skipped a call of no tokens
// are in these files. A page counting its sums' speeds in place (12-20)
// moved it too: the sums are built in request_page.go. Antigravity's
// gemini-4-helium read as gemini-helium (b5b504706a, 12-21) moved it in
// served.go without saying so; v0.1.6994 shipped that key, so it stays.
// agy's level read as the call's effort (huipeng on Discord, 12-22) moved
// it on purpose: agy's call parse version went to 4, so its calls cached
// with the level in their model are read again. The probes listed by
// their blocks (12-26) marked a chunk in request_page.go, and moved what
// only asks the rows out of it to request_query.go: a page's sums and
// pairings no longer move the key. What has no prompt cache (Uncached,
// 01-01) moved it on purpose: the hit rate kept in the index counted it.
// Qoder and Qoder CN inclusive input_tokens subtraction raised their
// callParseVersions to 1 so cached calls rebuild with uncached input.
const rowSourceKey = "source ab8153f079d9a38726b180d23bcbcbe1bca49e79c87dd563382d0e495aca4b93"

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
