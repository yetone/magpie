package gateway

// This computer's usage for the magpie on another one (#6211): GET
// /v1/magpie/usage/days?from=&to= tells a gateway key whose owner let it
// (access.Key.Usage) every call made here, by whole days, as
// usage.RemoteCall has them. That is everybody's calls, so no other key is
// told any of it, not even this computer's name, and neither is a web page
// or a request with no key, from this computer too.

import (
	"net/http"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// usageDaysMost is about how many calls one answer has: past it the rest of
// the days are asked for next.
const usageDaysMost = 20_000

// usageDaysOne lets one answer be made at a time: a month's calls are read
// for it.
var usageDaysOne = make(chan struct{}, 1)

func (s *Server) usageDays(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if fromPage(r) {
		adminRefuse(w, http.StatusForbidden, "usage_browser_refused", "this computer's usage is told to another magpie, not to a web page: a request that carries Origin or Sec-Fetch headers is refused, with a key or without")
		return
	}
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, usageRefused)
		return
	}
	if !usageKey(w, r) {
		return
	}
	now := time.Now()
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	from, q := to.AddDate(0, 0, -30), r.URL.Query()
	for name, at := range map[string]*time.Time{"from": &from, "to": &to} {
		if !q.Has(name) {
			continue
		}
		day, err := time.ParseInLocation(time.DateOnly, q.Get(name), time.Local)
		if err != nil {
			writeErrorSaid(w, provider.Chat, http.StatusBadRequest, name+" is a day, YYYY-MM-DD", "invalid_parameter", name)
			return
		}
		*at = day
	}
	if from.After(to) {
		writeErrorSaid(w, provider.Chat, http.StatusBadRequest, "from is after to", "invalid_parameter", "from")
		return
	}
	select {
	case usageDaysOne <- struct{}{}:
		defer func() { <-usageDaysOne }()
	case <-r.Context().Done():
		return
	}
	days, fault := usageapi.RemoteDays(from, to, usageDaysMost)
	if fault != nil {
		writeError(w, provider.Chat, http.StatusServiceUnavailable, "the usage log here can't be read just now")
		return
	}
	writeJSON(w, http.StatusOK, days)
}

// usageKey is whether the request's key may be told everybody's usage and
// routing here (access.Key.Usage), the request answered when it may not.
func usageKey(w http.ResponseWriter, r *http.Request) bool {
	who := access.Caller(r.Context())
	switch {
	case who.KeyID == "":
		adminRefuse(w, http.StatusUnauthorized, "usage_key_required", "this computer's usage is told to a gateway key that may see it, even from this computer: send it as Authorization: Bearer <key>")
	case !who.Usage:
		adminRefuse(w, http.StatusForbidden, provider.KeyUsageCode, "this gateway key may not see this computer's usage: on this computer, turn on This computer's usage for the key (Gateway → Gateway keys → Advanced, or magpie gateway-key usage <id> on)")
	default:
		return true
	}
	return false
}

// notRemotes holds a gateway key's usage answers to this computer's own
// calls: those a Remote magpie told its owner are another computer's.
func notRemotes(who access.Identity, f *usage.Filter) (cut bool) {
	if who.KeyID == "" || who.Admin != "" {
		return false
	}
	remote := usage.RemoteOnly()
	if len(remote) == 0 {
		return false
	}
	switch {
	case f.Computer == "":
		f.Computer = usage.ThisComputer
	case f.Computer == usage.OtherComputers || slices.Contains(remote, f.Computer):
		f.Computer = "none"
	}
	return true
}

// fromPage: the request carries what a browser puts on a page's requests,
// which its script can't take off.
func fromPage(r *http.Request) bool {
	return r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Sec-Fetch-Mode") != ""
}
