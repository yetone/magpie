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
// accounts, or on those picked, at the level picked
// (gateway.CheckServed), only when the user asks for it.
func handleServedCheck(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider, Model, Effort string
		Accounts                []string // left out for every one on
	}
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
	writeJSON(rw, gw.CheckServed(r.Context(), in.Provider, in.Model, in.Effort, in.Accounts))
}

// servedCheckable is how many of p's accounts a check asks, those on
// (CheckServed), 0 for no check. Keys carry no account the backend can be
// asked about. One account on has no others to be set beside, which leaves
// the backend's own word on the model that answered, and only the ChatGPT
// backend gives one: elsewhere the reply just repeats the model asked for.
func servedCheckable(p provider.Provider, picks []provider.TestPick) int {
	if p.Account == nil {
		return 0
	}
	on := 0
	for _, k := range picks {
		if !k.Off {
			on++
		}
	}
	if picks == nil && p.Account.User != "" {
		on = 1 // the only one, and on: TestPicks lists none
	}
	if on == 1 && p.Account.Agent != "codex" {
		return 0
	}
	return on
}
