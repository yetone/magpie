package gateway

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// Disabled models (#1867, provider/disabled.go): a model the user turned
// off is refused on every route before anything is sent upstream, with a
// 403 in the API's own shape. A routing group goes on without it; one left
// with none is refused the same way. The catalog leaves a disabled model
// out, so the lists and the groups never offer it; the checks here are for
// the requests that name it anyway — an agent's old config, a session that
// was on it, a fallback, a sub-agent's pick, count_tokens, a decision
// model — and candidates() never plans one (perKeyBarred).

// disabledError is what a request for a disabled model is told.
func disabledError(id, pat string) string {
	return fmt.Sprintf("model %s is disabled in magpie (it matches %q in Settings › Models › Disabled models); enable it there or with `magpie model enable %s`. Only requests through magpie are refused", id, pat, pat)
}

// unknownDisabledError is what every request is told while settings.json
// can't be read and no list of disabled models was read before it.
func unknownDisabledError(id string) string {
	return fmt.Sprintf("model %s is disabled in magpie for now: settings.json can't be read, so magpie doesn't know which models are disabled; fix or restore settings.json", id)
}

// groupDisabledError is what a request for a group whose every model is
// disabled is told.
func groupDisabledError(id string, g provider.Group, off []string) string {
	return fmt.Sprintf("model %s is disabled in magpie: every model of the routing group %s is (%s); enable one in Settings › Models › Disabled models or with `magpie model enable`. Only requests through magpie are refused", id, g.Name, strings.Join(off, ", "))
}

// modelOff is the refusal for p's model, resolved, as id names it to the
// caller; ok is false when it isn't disabled.
func modelOff(p provider.Provider, model, id string) (string, bool) {
	if provider.DisabledUnknown() {
		return unknownDisabledError(id), true
	}
	if pat, off := provider.ModelDisabled(p, model); off {
		return disabledError(id, pat), true
	}
	return "", false
}

// untickedError is what a request for a model the user left unticked in
// its provider's model list is told.
func untickedError(id string, p provider.Provider, model string) string {
	return fmt.Sprintf("model %s is not one of the models ticked for %s in magpie, so magpie doesn't send it there; tick %s in that provider's models to use it, or ask for one that is ticked", id, p.Name, model)
}

// untickedOff is the refusal for a model id as asked that names a model
// the user left unticked in its provider's list (provider.Unticked): a
// provider's picks are what it serves, to a request that names another
// model too, not only what its lists offer. A model asked by name was
// sent to the provider all the same (JackyFill on X: a Claude account
// with four models ticked served a fifth Claude Code asked for).
//
// Asked where a request is served as it names its model (serve,
// count_tokens, refuseOff), never of a model the user set for the request
// (a Claude Code tier, a subagent's, a compaction's): that one is theirs,
// ticked or not, so idOff, which those moves ask, leaves it alone.
func untickedOff(id string) (string, bool) {
	p, model, ok := provider.Unticked(id)
	if !ok {
		return "", false
	}
	return untickedError(strings.TrimSpace(id), p, model), true
}

// idOff is the refusal for a model id as asked, resolved or not: a group's
// when every model it would have is disabled, else the model's.
func idOff(id string) (string, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false
	}
	if provider.DisabledUnknown() {
		return unknownDisabledError(id), true
	}
	if len(provider.DisabledModels()) == 0 {
		return "", false
	}
	gid := id
	if g, ok := provider.GroupFor(id); ok {
		gid = g // a group asked by its bare id or name, as serve takes it
	}
	if g, off, ok := provider.GroupDisabledOut(gid); ok {
		return groupDisabledError(id, g, off), true
	}
	if _, _, isGroup := provider.FindGroup(gid); isGroup {
		return "", false // a group with a model left: it goes on without the rest
	}
	if pat, off := provider.IDDisabled(id); off {
		return disabledError(id, pat), true
	}
	if p, model, ok := provider.Resolve(id); ok {
		return modelOff(p, model, id)
	}
	// a bare id that resolves to nothing because the catalog left it out:
	// one of the providers' models the user disabled ("embed-1" with
	// lib/embed-1 disabled), refused as itself, not as a model magpie
	// doesn't know
	if pat, off := provider.BareDisabled(id); off {
		return disabledError(id, pat), true
	}
	return "", false
}

// refuseOff answers a request for a disabled model, or one left unticked
// in its provider's list (untickedOff), with its 403 in proto's shape;
// false when the model is neither.
func refuseOff(w http.ResponseWriter, r *http.Request, proto provider.Protocol, id string) bool {
	msg, off := idOff(id)
	if !off {
		msg, off = untickedOff(id)
	}
	if off {
		writeError(w, proto, http.StatusForbidden, toldOff(r, id, msg))
	}
	return off
}

// countOff is refuseOff for count_tokens, id resolved as the count is: a
// bare group's name, an auto group's stand-in. A model the user set for
// the request (mapped: a Claude Code tier's) is counted unticked too, as
// serve sends it.
func countOff(w http.ResponseWriter, r *http.Request, proto provider.Protocol, id string, mapped bool) bool {
	if gid, ok := provider.GroupFor(id); ok {
		id = gid
	}
	if sid, ok := provider.AutoStandIn(id); ok {
		id = sid
	}
	if !mapped {
		return refuseOff(w, r, proto, id)
	}
	msg, off := idOff(id)
	if off {
		writeError(w, proto, http.StatusForbidden, toldOff(r, id, msg))
	}
	return off
}

// codexNativeOff is the refusal for one of Codex's own models, asked at
// the ChatGPT backend's route by its bare id: disabled by that id, or as
// the codex provider's ("codex/gpt-5.5").
func codexNativeOff(model string) (string, bool) {
	if model == "" {
		return "", false
	}
	if provider.DisabledUnknown() {
		return unknownDisabledError(model), true
	}
	if pat, off := provider.IDDisabled(model); off {
		return disabledError(model, pat), true
	}
	if len(provider.DisabledModels()) == 0 {
		return "", false
	}
	codex := provider.Provider{ID: "codex"}
	if p, err := provider.Find(codex.ID); err == nil {
		codex = *p
	}
	if pat, off := provider.ModelDisabled(codex, model); off {
		return disabledError(model, pat), true
	}
	return "", false
}
