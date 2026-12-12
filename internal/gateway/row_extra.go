package gateway

import (
	"net/http"

	"github.com/yetone/magpie/internal/usage"
)

// rowExtra is what a request's own row tells beside its record
// (usage.Extra, #6060): a row of the request an agent sent, its tries
// and its answer, never a call magpie made on the side (a title, a
// routing decision, an advisor's row), which would be told the agent's
// request's.
func rowExtra(r *http.Request, rec usage.Record) usage.Extra {
	x := usage.Extra{UsageUnknown: usageUnknown(rec)}
	if u := upBytesOf(r.Context()); u != nil {
		x.AskedEffort, x.RequestType = u.asked, u.stream
		x.UpstreamStatus = int(u.status.Load())
	}
	return x
}

// usageUnknown is whether rec is a call the vendor answered (a status
// under 400, sent out, not turned away) whose reply counted nothing: no
// token of any kind, no credit and no cost of its own. No real call
// takes no input, so its 0 in and 0 out mean the reply said no usage
// (a stream cut before its usage event, a vendor that sends none), which
// the ledger shows as unknown, not as free.
func usageUnknown(rec usage.Record) bool {
	return rec.Status > 0 && rec.Status < 400 && !rec.IsRejected() && rec.Provider != "" &&
		rec.Input+rec.Output+rec.CacheRead+rec.CacheWrite+rec.CacheWrite1h+rec.Reasoning == 0 &&
		rec.Credits == nil && rec.OwnCost == nil
}
