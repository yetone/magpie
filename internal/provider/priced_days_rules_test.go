package provider

import "github.com/yetone/magpie/internal/catalog"

// PriceSnapshotsAsBefore prices as the magpie before datedPriceIn did, for
// the rest of the process: a dated snapshot no list names has no price. For
// package provider_test, which counts a ledger under both.
func PriceSnapshotsAsBefore() {
	snapshotPriced = func(string, string) (catalog.Price, string, bool) { return catalog.Price{}, "", false }
}
