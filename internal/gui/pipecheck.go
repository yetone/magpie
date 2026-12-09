package gui

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/yetone/magpie/internal/gateway"
)

// Settings › Models' Check (EV_John_Liu on X): each pipeline besides chat
// (image generation, speech-to-text, text-to-speech, web search) checked
// with one real call through the gateway, as an agent's would go. Each
// costs the user what the call costs, so only a press runs one.
func handlePipelineCheck(rw http.ResponseWriter, r *http.Request) {
	// Vendor, with the search kind, checks that one search API alone:
	// Settings › Models › Web search's Test on its row
	var in struct{ Kind, Vendor string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(rw, err)
		return
	}
	if !slices.Contains(gateway.Pipelines, in.Kind) {
		fail(rw, errors.New("no such pipeline: "+in.Kind))
		return
	}
	if in.Vendor != "" && in.Kind != gateway.PipelineSearch {
		fail(rw, errors.New("only a web search check names a search API"))
		return
	}
	gw := served.Load()
	if gw == nil {
		fail(rw, errors.New("Another magpie serves the gateway: check there"))
		return
	}
	if in.Vendor != "" {
		writeJSON(rw, gw.CheckSearchAPI(r.Context(), in.Vendor))
		return
	}
	writeJSON(rw, gw.CheckPipeline(r.Context(), in.Kind))
}

// handleRelayCheck checks one model on one provider with a few small real
// calls (gateway.CheckRelay), made only when the user presses Check.
func handleRelayCheck(rw http.ResponseWriter, r *http.Request) {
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
	writeJSON(rw, gw.CheckRelay(r.Context(), in.Provider, in.Model))
}
