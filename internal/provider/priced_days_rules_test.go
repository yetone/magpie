package provider

import "github.com/yetone/magpie/internal/catalog"

// PriceSnapshotsAsBefore prices as the magpie before datedPriceIn did, for
// the rest of the process: a dated snapshot no list names has no price. For
// package provider_test, which counts a ledger under both.
func PriceSnapshotsAsBefore() {
	snapshotPriced = func(string, string) (catalog.Price, string, bool) { return catalog.Price{}, "", false }
}

// PriceKimiFlashAsBefore prices as the magpie before 3207c13194 did, for the
// rest of the process: Kimi K3.2 Flash has no price.
func PriceKimiFlashAsBefore() { delete(publishedPrices, catalog.SameModel("kimi-k3.2-flash")) }
