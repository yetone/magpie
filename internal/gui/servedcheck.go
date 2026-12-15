package gui

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// handleServedStats is what the calls already made say of each of a
// provider's accounts: those the backend said another model answered,
// and those far slower or faster than the others on the same model. It
// sends nothing upstream.
func handleServedStats(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Provider string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(rw, err)
		return
	}
	if in.Provider == "" {
		fail(rw, errors.New("no provider"))
		return
	}
	writeJSON(rw, gateway.ServedStats(in.Provider))
}

// handleServedCheck asks one model once on each of a provider's
// accounts (gateway.CheckServed), only when the user picks it.
func handleServedCheck(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Provider, Model string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(rw, err)
		return
	}
	if in.Provider == "" || in.Model == "" {
		fail(rw, errors.New("a check needs a provider and a model"))
		return
	}
	gw := served.Load()
	if gw == nil {
		fail(rw, errors.New("Another magpie serves the gateway: check there"))
		return
	}
	writeJSON(rw, gw.CheckServed(r.Context(), in.Provider, in.Model))
}

// servedCheckable: an account provider with two or more accounts on. Keys
// carry no account the backend can be asked about, and one account on
// has no others to be set beside (CheckServed asks only those on).
func servedCheckable(account bool, picks []provider.TestPick) bool {
	if !account {
		return false
	}
	on := 0
	for _, k := range picks {
		if !k.Off {
			on++
		}
	}
	return on > 1
}
