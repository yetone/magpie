package library

import (
	"fmt"
	"slices"
)

// ServerOn turns a server off for everyone, or on again as it was
// (swang20201 on X: a server in the Library could only be removed). Off,
// no agent is given it, nor a project's, nor an app at the MCP router's
// address, and the router ends it; the agents it had are kept (Paused),
// with its command or address, env, headers, tools turned off and
// magpie's sign-in to it, which stay in the library. On, those agents get
// it back, none when it had none (it is the router's alone again). A
// plugin's server is the same switch as its row on the Plugins page.
func ServerOn(name string, on bool) (*Result, error) {
	// turned off and on, it is checked again if it had failed
	defer forgetFailed(name)
	return changeMCP(func(l *Library) error { return serverOn(l, name, on) })
}

// ServersOn turns the servers named off, or on again, each as ServerOn
// does, in one write: the Library's servers with no call in 30 days,
// switched off at once (UnusedServers, gandli on X).
func ServersOn(names []string, on bool) (*Result, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("no servers to turn on or off")
	}
	defer func() {
		for _, n := range names {
			forgetFailed(n)
		}
	}()
	return changeMCP(func(l *Library) error {
		for _, n := range names {
			if err := serverOn(l, n, on); err != nil {
				return err
			}
		}
		return nil
	})
}

func serverOn(l *Library, name string, on bool) error {
	s := l.server(name)
	if s == nil {
		return fmt.Errorf("no server called %s", name)
	}
	if !on {
		if !s.Hidden {
			s.Hidden, s.Paused, s.Agents = true, s.Agents, []string{}
		}
		return nil
	}
	if !s.Hidden {
		return nil
	}
	if len(s.Agents) == 0 {
		s.Agents = slices.Compact(slices.Sorted(slices.Values(s.Paused)))
	}
	s.Hidden, s.Paused = false, nil
	return nil
}
