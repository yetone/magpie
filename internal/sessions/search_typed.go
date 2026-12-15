package sessions

// Searching only what the user typed (choco9527 on Discord, a team with
// ~12.7k gateway sessions): a word found in the system prompt, the history
// an agent sends again with every request, the model's replies, a tool's
// output or a call the agent made for itself (a compaction, a title, a
// guardian review) matched nearly every session. Here only the words the
// user wrote in each turn are looked at.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// UserWords is what the user said in a text an agent sent as theirs: ""
// for one the agent put in (an instruction file, a reminder, a skill's
// text, its environment), else the text without what the agent added to
// it. The gateway sets it to the reading its routing goes by (userWords),
// which sessions can't import; unset, a text is taken whole.
var UserWords func(string) string

// GatewayAside says whether a turn recorded without a Kind (before
// GatewayTurn.Kind was) is a call the agent made for itself, told by what
// it says: a compaction, Claude Code's auto mode check or AgentSummary.
// Set by the gateway, which knows those requests; unset, none is.
var GatewayAside func(GatewayTurn) bool

// notTyped are how a user text begins that the agent wrote: Claude Code's
// summary of a compacted conversation, and what it says round a command
// the user ran in it (the command itself, <command-name>, is theirs).
var notTyped = []string{
	"This session is being continued from a previous conversation",
	"<local-command-caveat>", "<local-command-stdout>", "<local-command-stderr>",
}

// typedText is what the user typed in a text of a user message: "" for
// one the agent put in.
func typedText(text string) string {
	if UserWords != nil {
		text = UserWords(text)
	} else {
		text = strings.TrimSpace(text)
	}
	for _, lead := range notTyped {
		if strings.HasPrefix(text, lead) {
			return ""
		}
	}
	if strings.HasPrefix(text, "<command-") {
		// /name args as the user typed them, not the tags round them
		text = strings.TrimSpace(tag.ReplaceAllString(text, " "))
	}
	return text
}

// typedPart is p as the user typed it, false when it holds nothing they
// typed: a user's text alone, without what the agent added to it. A
// command the user ran (Claude Code's <command-name>) is read as context
// for its tags (textPart), and is theirs all the same.
func typedPart(p Part) (Part, bool) {
	if p.Role != "user" || p.Kind != "text" && !(p.Kind == "context" && strings.HasPrefix(strings.TrimSpace(p.Text), "<command-")) {
		return Part{}, false
	}
	t := typedText(p.Text)
	if t == "" {
		return Part{}, false
	}
	return Part{Role: "user", Kind: "text", Text: t}, true
}

// gatewayTyped is what the user typed in a recorded turn: the request's
// own user text (gatewayAsked), not the history before it, nor a turn the
// agent asked for itself (Kind, GatewayAside), nor one that carries on
// after a tool's result.
func gatewayTyped(turn GatewayTurn) []Part {
	if turn.Kind != "" || GatewayAside != nil && GatewayAside(turn) {
		return nil
	}
	asked := gatewayAsked(turn.Input)
	slices.Reverse(asked)
	var out []Part
	for _, i := range asked {
		parts := []Part{turn.Input[i]}
		if strings.HasPrefix(strings.TrimSpace(turn.Input[i].Text), "<") {
			// WorkBuddy's (or Cursor's) context and the user's words in
			// one block (wbTyped)
			if split, ok := wbSplit(turn.Input[i].Text); ok {
				parts = split
			}
		}
		for _, p := range parts {
			if q, ok := typedPart(p); ok {
				out = append(out, q)
			}
		}
	}
	return out
}

// gatewayMayHold says whether a gateway session's files may hold needle's
// words at all, so that one that can't is passed over unparsed.
func gatewayMayHold(ctx context.Context, agent, id, needle string) bool {
	raw := rawNeedle(needle)
	if raw == "" || agent == "" || id == "" {
		return true
	}
	paths, err := gatewaySessionPaths(agent, id)
	if err != nil {
		return true
	}
	for _, p := range paths {
		if mayHold(ctx, p, raw) {
			return true
		}
	}
	return false
}

// SearchGatewayTyped is SearchGateway of only what the user typed
// (gatewayTyped) in every turn magpie recorded of the session, not only
// the turns its transcript shows.
func SearchGatewayTyped(ctx context.Context, agent, id, needle string) (Hit, bool, error) {
	if err := ctx.Err(); err != nil {
		return Hit{}, false, err
	}
	if !gatewayMayHold(ctx, agent, id, needle) {
		return Hit{}, false, ctx.Err()
	}
	if agent == "" || id == "" {
		return Hit{}, false, nil
	}
	cutoff := gatewayCutoff(settings.Shared(), time.Now())
	var hit Hit
	found := false
	gatewayMu.Lock()
	_, err := gatewayEach(agent, id, cutoff, func(turn GatewayTurn) bool {
		for _, p := range gatewayTyped(turn) {
			if h, ok := hitIn(p, needle); ok {
				hit, found = h, true
				return false
			}
		}
		return ctx.Err() == nil
	})
	gatewayMu.Unlock()
	if err == nil {
		err = ctx.Err()
	}
	return hit, found, err
}

// SearchSessionTyped is SearchSession of only what the user typed: the
// texts of their messages, without what the agent added to them.
func SearchSessionTyped(ctx context.Context, s Session, needle string) (Hit, bool, error) {
	return searchSession(ctx, s, needle, true)
}
