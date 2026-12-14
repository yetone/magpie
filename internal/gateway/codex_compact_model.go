package gateway

import (
	"log"
	"net/http"

	"github.com/yetone/magpie/internal/provider"
)

// movedCodexCompact is the reason Codex's compaction went on the model
// set for it (provider.CodexCompactModel) rather than the one it asked for.
const movedCodexCompact = "codex-compact"

// codexCompactServed is the model serve puts a Codex compaction on: the
// one set for Codex's compactions (codexCompactTo), "" to leave it on
// asked. Every route a Codex compaction takes reaches it here: the summary
// codexCompact asks for a compaction_trigger (on CodexPath, and on /v1
// for a provider table named "OpenAI", #1301), and the compaction Codex
// makes itself under any other provider, its own prompt as the last user
// message of a /v1/responses turn (KindCompact). Only CodexPath's trigger
// was moved, so under a custom provider every compaction went on the
// session's model (Mahiro on Discord). One its provider seals is left: a
// trigger still in the body, asked of a provider that compacts natively,
// and /responses/compact, whose item only its writer reads (#1099).
func (s *Server) codexCompactServed(r *http.Request, agent, kind, asked string, body []byte) string {
	if !inCompaction(r.Context()) && (kind != KindCompact || agent != "codex" && !fromCodex(r.Header)) {
		return ""
	}
	sealed := unaryCompact(r) || bodyHas(body, `"compaction_trigger"`)
	return codexCompactTo(r, asked, sealed, s.nativeCompactionFor)
}

// codexCompactTo is the model a Codex compaction that magpie makes (the
// session's model is one of magpie's, asked for the summary as a turn)
// goes on: the one set for Codex's compactions, "" to leave it on asked.
// A compaction sealed by a ChatGPT account (native) is only read by the
// account that wrote it, so neither it nor one put on such a model is
// moved: the summary magpie asks for is plain text any model reads back.
// The model set must be enabled, served by its exact id and allowed to
// the gateway key; when it isn't, the compaction goes on as asked and the
// log says why. nativeOf says whether a model compacts natively.
func codexCompactTo(r *http.Request, asked string, native bool, nativeOf func(string) bool) string {
	if native {
		return ""
	}
	to := provider.CodexCompactModel()
	if to == "" || to == asked {
		return ""
	}
	if nativeOf(to) {
		log.Printf("gateway: Codex's compaction stays on %s, not %s: %s compacts natively, and its summary only its own account reads", asked, to, to)
		return ""
	}
	if why := compactRefused(r, to); why != "" {
		log.Printf("gateway: Codex's compaction stays on %s, not %s: %s", asked, to, why)
		return ""
	}
	return to
}
