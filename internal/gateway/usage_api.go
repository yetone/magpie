package gateway

import (
	"errors"
	"net/http"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The usage log, as the Usage page reads it (HoGee_xxl on X: an app of
// their own reading magpie's usage over its gateway, as they can't over
// the GUI's /api/usage): GET /v1/magpie/usage is the page's gateway summary
// of a ?period=, the same JSON as /api/usage, and GET
// /v1/magpie/usage/requests its complete request ledger a page at a time,
// including calls read from agents' own session files, with
// /api/usage/requests' filters. Both are read-only, and what was said in a
// call is not told here.
//
// They name accounts, keys and sessions, so, as /v1/magpie/quotas, they
// answer this machine, and another only with an enabled gateway key while
// magpie is shared. A key held to a budget, to some models or to some
// accounts is someone else's to use: it is told its own calls alone, from
// /v1/magpie/usage/requests, and not the summary of everyone's.

const usageRefused = "magpie's usage is told to another machine only when magpie is shared on the local network (Settings → Network and sharing → Share on local network) and the request carries its API key (Authorization: Bearer <key> or x-api-key: <key>)"

// heldKey: the request's gateway key is held to a budget, models or
// accounts, and so sees only its own usage. The accounts its agent was
// set to use (agentHeld) are not the key's (access.Identity.BeforeAgent,
// #8635).
func heldKey(who access.Identity) bool {
	who = who.BeforeAgent()
	return who.KeyID != "" && (who.Limited() || who.Restricted())
}

// heldRefused is what a held key is told where this magpie's own accounts
// would be: the quotas, their cards and history, a card's refresh and the
// accounts' lanes (321sssrt-bit, #1981: a friend given a key with a
// budget saw every account's card, email and balance on their Remote
// magpie's Usage page). The key's own limit stays at /v1/magpie/limit.
const heldRefused = "this gateway key is held to a budget, models or accounts, so it is told nothing of this magpie's accounts: GET /v1/magpie/limit tells it its own limit"

// heldQuotasOff is what a held key whose owner hasn't turned its quotas on
// is told by the quotas and the status line (scopeQuotas): it names the
// switch that tells it those of what it may use (#2216), as steven_4422
// read the bare refusal as "a held key gets no status line".
const heldQuotasOff = "this gateway key is held to a budget, models or accounts, so it is told nothing of this magpie's accounts until its owner turns on Quotas for it (Gateway → Gateway keys, or magpie gateway-key quotas <id> on); it is then told the accounts it may use of each provider whose every model it may use. GET /v1/magpie/limit tells it its own limit and what holds it"

// refuseHeld answers a held key 403 with msg, marked with
// provider.KeyHeldCode so another magpie shows the key's own card alone
// rather than "isn't shared", and says whether it did.
func refuseHeld(w http.ResponseWriter, r *http.Request, msg string) bool {
	if !heldKey(access.Caller(r.Context())) {
		return false
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]any{"message": msg, "type": "permission_error", "code": provider.KeyHeldCode}})
	return true
}

func (s *Server) usageSummary(w http.ResponseWriter, r *http.Request) {
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, usageRefused)
		return
	}
	if refuseHeld(w, r, "this gateway key is held to a budget, models or accounts, so it is told its own calls alone: GET /v1/magpie/usage/requests") {
		return
	}
	period, f, bad := usageapi.SummaryQuery(r.URL)
	if refuseParam(w, bad) {
		return
	}
	notRemotes(access.Caller(r.Context()), &f)
	out := usageapi.StateWhere(period, f)
	if !local(r) {
		out.Path = "" // where the log is on this machine
		out.Unread = unreadAfar(out.Unread)
	}
	writeJSON(w, 200, out)
}

func (s *Server) usageRequests(w http.ResponseWriter, r *http.Request) {
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, usageRefused)
		return
	}
	q := r.URL.Query()
	asked, bad := usageapi.ReadRequestsQuery(r.URL)
	if refuseParam(w, bad) {
		return
	}
	offset, limit, f := asked.Offset, asked.Limit, asked.Filter
	who := access.Caller(r.Context())
	cut := notRemotes(who, &f)
	if wantsUsageStream(r) {
		s.usageStream(w, r, q.Get("cursor"), f, limit, who)
		return
	}
	if _, ok := q["cursor"]; ok {
		s.usageFeed(w, r, q.Get("cursor"), f, limit, who)
		return
	}
	held := heldKey(who)
	if held {
		f.CallerKey = who.KeyID
	}
	page, err := usageapi.LedgerPageContext(r.Context(), asked.Period, f, offset, limit)
	if usageBusy(w, err) {
		return
	}
	if held {
		page = usageapi.OwnPage(page, who.KeyID)
	}
	if cut {
		page = usageapi.PickedMenus(page)
		page.Computers = nil
	}
	if !local(r) {
		page.Unread = unreadAfar(page.Unread)
	}
	writeJSON(w, 200, withoutClientIPs(page))
}

// unreadAfar is what another machine, a gateway key's holder, is told of the
// usage log's file that can't be read: that it can't, not which file it is,
// which is the owner's to know (as the key page and a refusal say it).
func unreadAfar(file string) string {
	if file == "" {
		return ""
	}
	return "usage log"
}

// refuseParam answers a usage read whose query it can't take 400, naming
// the parameter (#10921), and says whether it did: never the default
// period or an empty page in its place.
func refuseParam(w http.ResponseWriter, bad *usageapi.ParamError) bool {
	if bad == nil {
		return false
	}
	writeErrorSaid(w, provider.Chat, http.StatusBadRequest, bad.Message, "invalid_parameter", bad.Param)
	return true
}

// usageBusy answers a usage read that wasn't worked out, and says whether
// it was one: a reader gone is answered nothing, and one past those
// waiting their turn (usage.ErrQueryBusy) is told to ask again.
func usageBusy(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, usage.ErrQueryBusy) {
		w.Header().Set("Retry-After", "1")
		writeError(w, provider.Chat, http.StatusServiceUnavailable, err.Error())
	}
	return true // the reader is gone: nothing is read by anyone
}

// usageFeed answers ?cursor=: the requests as changes after a cursor (#6060,
// rdsaltbo on X), "start" to read them all, "now" for the cursor of this
// moment. A held key is told its own calls and the ids of its own that went.
func (s *Server) usageFeed(w http.ResponseWriter, r *http.Request, cursor string, f usage.Filter, limit int, who access.Identity) {
	key := ""
	if heldKey(who) {
		key = who.KeyID
		f.CallerKey = key
	}
	out, err := usageapi.FeedContext(r.Context(), cursor, f, limit, key)
	if err != nil {
		s.usageFeedRefused(w, r, err)
		return
	}
	for i := range out.Rows {
		out.Rows[i].ClientIP, out.Rows[i].ClientFwd = "", ""
	}
	writeJSON(w, 200, out)
}

// usageFeedRefused answers a read of the feed that failed: busy, a cursor
// it can't go on from, or a journal it couldn't keep.
func (s *Server) usageFeedRefused(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, usage.ErrQueryBusy) || r.Context().Err() != nil {
		usageBusy(w, err)
		return
	}
	var fe *usage.FeedError
	if errors.As(err, &fe) {
		status := http.StatusBadRequest
		if fe.Code != "cursor_invalid" && fe.Code != "cursor_filter_changed" {
			status = http.StatusGone // expired, or of another feed: read again
		}
		writeJSON(w, status, map[string]any{"error": map[string]any{"message": fe.Message, "type": "invalid_request_error", "code": fe.Code}})
		return
	}
	writeError(w, provider.Chat, http.StatusInternalServerError, "magpie's usage feed could not be kept: "+err.Error())
}
