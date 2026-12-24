package gateway

import (
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// The Sessions page can search only what the user typed in each turn
// (choco9527 on Discord). A recorded turn says what kind of call it was
// when the agent made it for itself, so that its text, written by the
// agent or the model, isn't taken for the user's; the user's words are
// told from what the agent put in beside them as routing tells them.

func init() {
	sessions.UserWords = userWords
	sessions.GatewayAside = asideTurn
}

// KindSubagent is a turn of a subagent Claude Code started: its task was
// written by the model, not the user.
const KindSubagent = "subagent"

// conversationKind is what a recorded call is when the agent made it for
// itself, not for a turn the user asked (sessions.GatewayTurn.Kind): what
// its usage row is (requestCallKind, a compaction asked on
// /responses/compact, inferredKind), a Claude Code subagent's turn, or a
// Claude Code helper's (observedKind); "" for a turn the user asked. Codex's
// turns on Luna Reserve are the user's. A compaction or a title told by its
// content is conversationTurn's, which has the request parsed.
func conversationKind(r *http.Request, proto provider.Protocol, body []byte) string {
	k := requestCallKind(r.Header, requestSessionMetadata(r.Header, body))
	if k == "luna_reserve" {
		k = ""
	}
	if k == "" && unaryCompact(r) {
		k = KindCompact
	}
	if k == "" {
		k = inferredKind(r, proto, body)
	}
	if k == "" && subOf(r.Header) != "" {
		k = KindSubagent
	}
	// Claude Code's titles and suggestions, under any key; Claude
	// Desktop's own chats may go without tools
	if k == "" && proto == provider.Anthropic && claudeCodeAsks(r) {
		k = observedKind("claude", "", body)
	}
	return k
}

// asideTurn is sessions.GatewayAside: whether a turn recorded before turns
// had a Kind was a call the agent made for itself, told by its request as
// the record keeps it: a compaction, a title, Claude Code's auto mode check
// or AgentSummary, or a Claude Code call with no tools (a title, a
// suggestion). What told the others apart (headers) wasn't recorded.
func asideTurn(t sessions.GatewayTurn) bool {
	req := &Request{}
	tools := false
	for _, p := range t.Input {
		if p.Role == "system" {
			switch p.Name {
			case "System prompt":
				req.System = p.Text
			case "Tools":
				tools = true
			}
			continue
		}
		role, part := p.Role, Part{Kind: Text, Text: p.Text}
		switch {
		case p.Role == "tool":
			role, part = "user", Part{Kind: ToolResult, Text: p.Text}
		case p.Kind == "tool_use":
			part = Part{Kind: ToolCall, Name: p.Name}
		case p.Kind != "text":
			continue
		}
		if n := len(req.Messages); n > 0 && req.Messages[n-1].Role == role {
			req.Messages[n-1].Parts = append(req.Messages[n-1].Parts, part)
		} else {
			req.Messages = append(req.Messages, Message{Role: role, Parts: []Part{part}})
		}
	}
	if compacting(req) || titling(req) || agentSummaryReq(req) {
		return true
	}
	if !tools && autoModeClassifier(req) {
		return true
	}
	// Claude Code's, as its agent or under a key's name
	return !tools && (t.Agent == "claude" || strings.HasPrefix(req.System, "You are Claude Code"))
}

// agentSummaryReq is agentSummaryAsk of a parsed request.
func agentSummaryReq(req *Request) bool {
	if len(req.Messages) == 0 {
		return false
	}
	last := req.Messages[len(req.Messages)-1]
	if last.Role != "user" || len(last.Parts) == 0 {
		return false
	}
	p := last.Parts[len(last.Parts)-1]
	if p.Kind != Text {
		return false
	}
	ask := strings.TrimSpace(p.Text)
	return strings.HasPrefix(ask, "Describe your ") && strings.Contains(ask, " in 3-5 words")
}
