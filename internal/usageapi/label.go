package usageapi

import (
	"context"

	"github.com/yetone/magpie/internal/usage"
)

// LedgerPageOf is LedgerPageContext over the calls of the sessions in is
// true of alone (the ones under a label), and of every call with no in.
func LedgerPageOf(ctx context.Context, p usage.Period, f usage.Filter, offset, limit int, in usage.In) (Ledger, error) {
	if in == nil {
		return LedgerPageContext(ctx, p, f, offset, limit)
	}
	l, err := usage.PageOfSessions(ctx, p, f, offset, limit, in)
	if err != nil {
		return Ledger{}, err
	}
	return ledgerOf(p, f, offset, l), nil
}

// HeatmapIn is HeatmapContext over the calls of the sessions in is true of
// alone, and of every call with no in.
func HeatmapIn(ctx context.Context, f usage.Filter, in usage.In) (usage.Heatmap, error) {
	if in == nil {
		return HeatmapContext(ctx, f)
	}
	if f.Zone == nil {
		f.Zone = usage.Zone("")
	}
	return usage.HeatmapOfSessions(ctx, f, in)
}
