package usage

import "maps"

//go:generate go run ../gui/genpurposes -out ../gui/assets/plugins/routing/purposes.js

// PurposeKind is the shared filtering key and untranslated display name of a kind.
type PurposeKind struct {
	Purpose string `json:"purpose"`
	Name    string `json:"name"`
}

var purposeKinds = func() map[string]PurposeKind {
	out := map[string]PurposeKind{}
	add := func(name string, kinds ...string) {
		for _, kind := range kinds {
			out[kind] = PurposeKind{"kind:" + kinds[0], name}
		}
	}
	add("Approval check", "guardian", "auto_review", "guardian_review")
	add("Review", "review")
	add("Group review", KindGroupReview)
	add("Compaction", "compact")
	add("Memory", "memory_consolidation", "memgen", "memory")
	add("Title", "thread_title", "thread_title_reconsideration", "title_generation", "title")
	add("Description", "thread_description")
	add("Summary", "thread_summary") // the Codex app's line under a thread's title
	// the Codex app's commit message, pull request text, or both at once:
	// one purpose, as they are one button's work (CyberCaius on Discord)
	add("Commit & PR text", "commit_message", "pull_request_message", "commit_pull_request_message")
	add("Prediction", "composer_predictions")
	add("Subagent", "collab_spawn", "thread_spawn", "agent_job")
	add("Luna Reserve", "luna_reserve")
	add("Suggestions", "ambient_suggestions", "ambient_suggestion_safety")
	add("Web search", "web_search")
	add("Read a page", "web_fetch") // a plugin's reader (gateway's page_reader.go)
	add("Image description", "vision")
	add("Routing classifier", "routing")
	add("Translation", KindTranslate)           // the listings' translation, magpie's own (gui's translateAbout)
	add("Group drafting", KindGroupDraft)       // a routing group drafted, magpie's own (gui's draftAsk)
	add("Connection check", "connection_check") // Claude Desktop's (gateway.KindDesktopCheck)
	add("Test", "provider_test")                // magpie's own (probelog.KindTest)
	add("Detect APIs", "api_detect")            // probelog.KindDetect
	add("Model list", "model_list")             // probelog.KindList
	add("MCP tool", KindMCP)                    // an MCP tool call (SourceMCP)
	add("Cache keep-alive", KindKeepalive)      // a plugin's own ping (plugin_calls.go)
	add("Advisor", KindAdvisor)                 // an advisor call its vendor or magpie ran (advisorRows, advise)
	// Claude Code names neither of these requests, so the gateway tells them
	// by their content: the *_inferred kinds. They share the purpose of the
	// plain kind (a client's own marker, were one sent), and say in their
	// name that magpie read it from the body, not that the client said so.
	pair := func(name, kind string) {
		out[kind] = PurposeKind{"kind:" + kind, name}
		out[kind+InferredSuffix] = PurposeKind{"kind:" + kind, name + " (inferred)"}
	}
	pair("Progress summary", KindAgentSummary) // Claude Code's AgentSummary
	pair("Auto mode check", KindAutoMode)      // Claude Code's auto mode classifier
	return out
}()

// KindAgentSummary and KindAutoMode are the kinds of Claude Code's
// sub-agent progress summary and its auto mode classifier; InferredSuffix
// follows one that was told by the request's content.
const (
	// KindAdvisor is the kind of an advisor call's row: one Anthropic's
	// server ran for a request's advisor tool, its usage listed in the
	// reply's iterations (#6977), or one magpie ran for it (the gateway's
	// advise)
	KindAdvisor = "advisor"
	// KindGroupReview is the kind of a routing group's answer or stall
	// review (the gateway's review)
	KindGroupReview = "group_review"
	// KindTranslate is the kind of an ask that translates the Plugins
	// page's and the Library's listings, and KindGroupDraft of one that
	// drafts a routing group: magpie's own, told apart on the row
	// (Mikael on Discord)
	KindTranslate    = "translate"
	KindGroupDraft   = "group_draft"
	KindAgentSummary = "agent_summary"
	KindAutoMode     = "auto_mode_check"
	InferredSuffix   = "_inferred"
)

// PurposeKinds returns a copy of the catalog used to generate the UI's catalog.
// Add aliases here, then run go generate ./internal/usage from the repo root.
func PurposeKinds() map[string]PurposeKind { return maps.Clone(purposeKinds) }

// PurposeOf groups the agent's equivalent call-kind spellings for filtering.
// The recorded Kind stays untouched. Prefixing nonempty kinds keeps future
// names distinct from the unmarked bucket (which is not necessarily a chat).
func PurposeOf(kind string) string {
	if kind == "" {
		return "unmarked"
	}
	if p, ok := purposeKinds[kind]; ok {
		return p.Purpose
	}
	return "kind:" + kind
}
