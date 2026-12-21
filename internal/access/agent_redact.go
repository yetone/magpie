package access

import (
	"errors"
	"maps"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// agentRedactKey is the id an agent's own masking is kept by
// (settings.AgentRedact): lower-cased, a WSL distro's agent as its
// Windows twin (claude@wsl:Ubuntu as claude) and a named profile or a
// Claude Code config folder as its agent (omp#work as omp, claude#work as
// claude), the id its lists are kept by (agent.Agent.ListsFor).
func agentRedactKey(agent string) string {
	id, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(agent)), "@wsl:")
	id, _, _ = strings.Cut(id, "#")
	return id
}

// AgentRedact is the masking agent set for itself (rgb_cn on X):
// RedactOn, RedactOff, or "" to follow Settings › Privacy & Security. An
// agent with none set, an unknown one, and a settings file that can't be
// read are all "": masking as Settings says, never off.
func AgentRedact(agent string) string {
	id := agentRedactKey(agent)
	if id == "" {
		return ""
	}
	s, err := settings.SharedChecked()
	if err != nil {
		return ""
	}
	switch v := s.AgentRedact[id]; v {
	case RedactOn, RedactOff:
		return v
	}
	return ""
}

// SetAgentRedact sets agent's own masking to mode (CleanRedact's words:
// follow, on or off), from what the file holds now; a settings file that
// can't be read is left as it is, with the error.
func SetAgentRedact(agent, mode string) error {
	id := agentRedactKey(agent)
	if id == "" {
		return errors.New("no agent")
	}
	v, err := CleanRedact(mode)
	if err != nil {
		return err
	}
	return settings.Edit(func(s *settings.Settings) error {
		if s.AgentRedact[id] == v {
			return nil
		}
		m := maps.Clone(s.AgentRedact)
		if v == "" {
			delete(m, id)
		} else {
			if m == nil {
				m = map[string]string{}
			}
			m[id] = v
		}
		if len(m) == 0 {
			m = nil
		}
		s.AgentRedact = m
		return nil
	})
}

// RedactFor is the masking a request is sent with (Identity.Redact), from
// the key's own (key) and the agent's (agent, AgentRedact), in this order:
//
//  1. a provider, a model or a routing group set to send requests
//     unmasked still sends them as they are: that is decided where the
//     request is sent (the gateway's unredactedRoute), after this, and
//     neither a key's nor an agent's on overrides it;
//  2. on, from the key or the agent, masks: the stricter of the two wins,
//     and it masks by the rules on by default where the settings mask
//     nothing;
//  3. a key's off sends the key's requests as they are;
//  4. the agent's off sends them as they are only for a request this
//     computer's own (own): no key, or magpie's own sharing key in this
//     computer's agents, never one passed on by another magpie. A
//     request from elsewhere that names the agent masks as its key or
//     the settings say;
//  5. "" otherwise: as Settings › Privacy & Security says.
func RedactFor(key, agent string, own bool) string {
	switch {
	case key == RedactOn || agent == RedactOn:
		return RedactOn
	case key == RedactOff:
		return RedactOff
	case agent == RedactOff && own:
		return RedactOff
	}
	return ""
}
