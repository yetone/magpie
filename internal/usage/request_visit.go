package usage

import (
	"context"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// visitIndexedRows visits the same paired blocks as the ledger for a
// reader that keeps no page (a label filter or a year in review). A row's
// strings are lent until the next block. Clone any the visitor keeps.
func visitIndexedRows(ctx context.Context, p Period, now time.Time, visit func(*Row)) {
	readCleared()
	st := readRequestState(now)
	shared := &requestCache
	shared.Lock()
	shared.keepWhileAsked()
	shared.adopt(st)
	idx := shared.private()
	shared.Unlock()
	if ctx.Err() != nil {
		return
	}
	b := readRequestBlocks(idx, st, p, now, time.Time{}, sessions.ReadCallSource, true)
	defer b.priced.release()
	func() {
		defer holdBigBuild(b.gateways, b.chunks, b.others)()
		if ctx.Err() != nil {
			return
		}
		ps := pairRows(p, now, b.gateways, b.chunks, b.others, st.codexIdentities)
		lent := lentRows()
		defer lent.release()
		var r Row
		for _, c := range ps.all {
			if ctx.Err() != nil {
				return
			}
			ps.visitChunk(&lent, c, &r, func(_ timedRef, r *Row) { visit(r) })
		}
	}()
	shared.Lock()
	if shared.keep(idx, b.on) {
		shared.noteBuilt(b)
		shared.trim(requestCacheBytes)
	}
	shared.Unlock()
}
