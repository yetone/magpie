package gateway

import "strings"

// Some agents ask a model to name the conversation, in a request that
// carries a prompt of the agent's own and says nowhere else what it is
// for: no header, no metadata (Codex's names itself, requestCallKind).
// The prompts are the agents' own, read from each one's release.

// KindTitle is the Kind of a call an agent made to name its conversation
// (or, in Alma, a board's card or a saved excerpt), told by its prompt
// (usage's "Title" purpose).
const KindTitle = "title"

// titleSystems open the system prompt of a request for a title.
var titleSystems = []string{
	// DeepSeek Harness 0.3 (dsh-session-title-first-prompt-llm, and
	// -all-prompts-llm, which names a session again later)
	"Create a concise title for an AI coding-assistant session from the supplied human messages.",
	// OpenCode 1 (agent/prompt/title.txt)
	"You are a title generator. You output ONLY a thread title. Nothing else.",
	// OpenCode 2 (core's plugin/agent.ts, PROMPT_TITLE)
	"You name conversations so the user can find them later in a list of past sessions.",
	// Qwen Code (TITLE_SYSTEM_PROMPT)
	"Generate a concise, sentence-case title (3-7 words) that captures what this programming-assistant session is about.",
	// omp (prompts/system/title-system.md, and title-card.md, the small
	// card it puts at a title's head)
	"You are a title function for a coding agent.",
	"You head coding-agent session titles with a small card.",
	// Alma (threadshttp/title.go, electron/server.ts): the same opening
	// whether it names a chat, looks at its name again later or has the
	// user's own instructions behind it; then a board's card and a saved
	// excerpt
	"You are a helpful assistant that generates concise, descriptive titles for chat conversations.",
	"You name tasks on a kanban board.",
	"You name saved conversation excerpts.",
}

// titleFork opens the last user message of omp's other request for a title
// (prompts/system/title-fork.md): the conversation as it is, its system
// prompt and tools included, with this ask behind it.
const titleFork = "<title-request>\nSession UI request, not from the user."

// titling reports whether req is an agent naming its conversation. As with
// a compaction (compactLead), a prompt further into the system prompt is
// something quoting it.
func titling(req *Request) bool {
	if req == nil {
		return false
	}
	for _, p := range titleSystems {
		if leads(req.System, p) {
			return true
		}
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role != "user" {
			continue
		}
		for _, p := range m.Parts {
			if p.Kind == Text && strings.HasPrefix(strings.TrimSpace(p.Text), titleFork) {
				return true
			}
		}
		break
	}
	return false
}
