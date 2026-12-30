package usage

import "strings"

// ShownAgent is the name an agent's id is shown by, where AgentName knows
// only the ids of agent.Clients, which leaves the WSL distros unasked:
// codex@wsl:Ubuntu, under which that agent's MCP calls through magpie are
// logged, is "Codex · WSL Ubuntu". One not known is its id.
func ShownAgent(id string) string {
	known := knownAgents()
	_, name := ShownBy(id, func(id string) string {
		for _, k := range known {
			if k.ID == id {
				return k.Name
			}
		}
		return ""
	})
	if name == "" {
		return id
	}
	return name
}

// ShownBy names id by nameOf, which gives a known agent's name and "" for
// any other id: its own name, else its kind's with what its id adds, as its
// row on the Agents page is named: codex@wsl:Ubuntu is Codex · WSL Ubuntu,
// the profile omp#work omp · work. known is the agent it was named after,
// whose icon it has; both are "" when nothing of id is known.
func ShownBy(id string, nameOf func(string) string) (known, name string) {
	if n := nameOf(id); n != "" {
		return id, n
	}
	kind, distro, wsl := strings.Cut(id, "@wsl:")
	base, profile, named := strings.Cut(kind, "#")
	if wsl && distro == "" || named && profile == "" || !wsl && !named {
		return "", ""
	}
	known, name = kind, nameOf(kind)
	if name == "" && named {
		if known, name = base, nameOf(base); name != "" {
			name += " · " + profile
		}
	}
	if name == "" {
		return "", ""
	}
	if wsl {
		name += " · WSL " + distro
	}
	return known, name
}
