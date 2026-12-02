package agent

import (
	"encoding/json"
	"slices"

	"github.com/yetone/magpie/internal/edit"
)

// The protocol an agent asks magpie's provider on, set by hand in the
// agent's own file, stays through a sync (#8316), as Pi's api does
// (pi_api_kept.go). The field went through theirsKept, where magpie's
// value wins, so the next sync wrote Chat back over a Responses the user
// had put there.
//
// Only a protocol served at the base magpie writes beside it, the
// gateway's /v1, is kept: Chat and Responses. A Messages or Gemini one
// goes back to magpie's, since those are asked at the gateway's root
// (hermesBase, piModelOn) and the next sync writes /v1 under them.
//
// magpie has written one value in each of these fields, so another in
// the file is the user's. Once magpie writes a second one in a field, it
// needs a record of what it has wanted there, as piAPIsKept keeps: without
// it a file still on the first value reads as the user's.

// protocolKept is value, the block magpie writes at key of the JSON file at
// path, with the protocol the file names in field in place of magpie's
// when it is another one of served. A field the file lacks, or holds no
// name of served in, is magpie's.
func protocolKept(path, key, field string, served []string, value func() any) func() any {
	return func() any {
		v := value()
		block, _ := v.(map[string]any)
		ours, _ := block[field].(string)
		raw, ok := edit.GetJSONRaw(path, key+"."+field)
		var theirs string
		if ours == "" || !ok || json.Unmarshal([]byte(raw), &theirs) != nil || theirs == ours || !slices.Contains(served, theirs) {
			return v
		}
		block[field] = theirs
		return v
	}
}

// The protocols each agent takes that the gateway serves at /v1 (Chat
// and Responses), from the agent's own source or docs.
var (
	// Crush's type: completions and responses, and the older names it
	// maps to them, openai to responses and openai-compat to completions
	crushServed = []string{"openai", "openai-compat", "completions", "responses"}
	// MothX's api
	mothxServed = []string{"openai-chat", "openai-responses"}
	// oi's api
	oiServed = []string{"openai-completions", "openai-responses"}
	// Qoder's and Qoder CN's protocol
	qoderServed = []string{"openai", "openai-responses"}
	// Command Code's api
	commandCodeServed = []string{"openai-completions", "openai-responses"}
)
