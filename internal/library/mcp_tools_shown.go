package library

import (
	"fmt"
	"slices"
)

// A server's tools can be kept in front of an agent's model whole, one by
// one (nuzar_0 on X). Past a number of tools an agent isn't sent them all:
// it searches them, itself or through the router's find_tools, and a tool
// the user wants used at once is found only when the model thinks to look.
// The library keeps the names in the server's ShownTools. The router marks
// them always loaded (gateway.HubAlwaysLoad), which it and the agents that
// read the mark go by, and Pi, which reads none, is told in its own entry
// (piDirect).

// ServerShownTools sets the tools of a server its agents keep in front of
// their model; none leaves every tool to their search again.
func ServerShownTools(name string, shown []string) (*Result, error) {
	shown, err := cleanTools(shown)
	if err != nil {
		return nil, err
	}
	return changeMCP(func(l *Library) error {
		s := l.server(name)
		if s == nil {
			return fmt.Errorf("no server called %s", name)
		}
		s.ShownTools = shown
		return nil
	})
}

// shownDirect are the tools of s, by its own names for them, that an agent
// keeps in front of its model: those of magpie's own servers (ownDirect),
// then the user's (ShownTools). One turned off isn't among them.
func shownDirect(s *Server) []string {
	own := ownDirect(s)
	if len(s.ShownTools) == 0 {
		return own
	}
	out := slices.Clone(own)
	for _, n := range s.ShownTools {
		if !slices.Contains(out, n) && !slices.Contains(s.DisabledTools, n) {
			out = append(out, n)
		}
	}
	return out
}
