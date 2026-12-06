package sessions

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// AgentNames, when set (the agent package sets it), is the names each
// agent goes by, by magpie's id for it: its name, and the others it is
// known by. AgentOf takes any of them for the id.
var AgentNames func() map[string][]string

// ErrUnknownAgent: an agent AgentOf doesn't know by what was typed.
var ErrUnknownAgent = errors.New("unknown agent")

// AgentOf is magpie's id for the agent a caller typed: its id or a name
// it goes by (AgentNames), in any case, its spaces and dashes left out
// ("Codex", "claude code" and "Claude-Code" too). A search filtered by
// an agent compared the id as typed, so agent=Codex found nothing and
// said so as if nothing said the words (cryingLiu on X); one it doesn't
// know is an ErrUnknownAgent naming the agents whose sessions are here.
// "" is no agent.
func AgentOf(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return "", nil
	}
	var names map[string][]string
	if AgentNames != nil {
		names = AgentNames()
	}
	here := Found()
	if _, ok := names[typed]; ok || slices.Contains(here, typed) {
		return typed, nil
	}
	want := agentKey(typed)
	ids := slices.Clone(here)
	for id := range names {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	// ids first, then names, each in one order: a name two agents share
	// (Cursor for the editor and the CLI) is the one Found lists first
	for _, id := range ids {
		if agentKey(id) == want {
			return id, nil
		}
	}
	for _, id := range ids {
		for _, n := range names[id] {
			if agentKey(n) == want {
				return id, nil
			}
		}
	}
	var list []string
	for _, id := range here {
		if n := agentName(names[id]); n != "" && !strings.EqualFold(n, id) {
			list = append(list, fmt.Sprintf("%s (%s)", id, n))
		} else {
			list = append(list, id)
		}
	}
	if len(list) == 0 {
		return "", fmt.Errorf("%w %q: no agent's sessions are on this computer", ErrUnknownAgent, typed)
	}
	return "", fmt.Errorf("%w %q; the agents with sessions here are: %s", ErrUnknownAgent, typed, strings.Join(list, ", "))
}

// agentName is the first of an agent's names, "" for none.
func agentName(names []string) string {
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			return n
		}
	}
	return ""
}

// agentKey is an agent's id or name as AgentOf matches it: lowered, its
// letters and digits alone.
func agentKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}
