package library

import (
	"cmp"
	"errors"
	"fmt"
)

// SelfDrawing says how agent stands with magpie's own image generation
// server (selfServer), under whatever name the library has it: "on" when
// the agent is given it, "off" while the Library's switch keeps it from
// every agent (ServerOn), "add" when the agent, or the library, doesn't
// have it. An unreadable library is an error, not "add".
func SelfDrawing(agent string) (string, error) {
	l, err := loadLocked()
	if err != nil {
		return "", err
	}
	m := selfServer()
	s := l.server(l.haveServer(&m.server))
	switch {
	case s == nil:
		return "add", nil
	case s.Hidden:
		return "off", nil
	}
	for _, a := range s.Agents {
		if a == agent {
			return "on", nil
		}
	}
	return "add", nil
}

// GiveSelfDrawing gives agent magpie's own image generation server, added
// to the library when it isn't there; the other agents keep what they
// have. One switched off in the Library stays off: on again, it would be
// every agent's it was before, and each picture costs money.
func GiveSelfDrawing(agent string) (*Result, error) {
	at, err := SelfDrawing(agent)
	switch {
	case err != nil:
		return nil, err
	case at == "on":
		return &Result{Changed: []string{}, Problems: []Problem{}}, nil
	case at == "off":
		return nil, errors.New("the Library has Magpie Image switched off: turn it on there")
	}
	l, err := loadLocked()
	if err != nil {
		return nil, err
	}
	m := selfServer()
	have := l.haveServer(&m.server)
	if have == "" {
		return InstallServer(selfServerName, nil, []string{agent})
	}
	res, err := SomeServersAgents([]string{have}, []string{agent}, true)
	if err != nil {
		return nil, err
	}
	// an agent that isn't found here, or can't reach the server, is left
	// out of it without an error
	if at, err := SelfDrawing(agent); err != nil || at != "on" {
		return nil, cmp.Or(err, fmt.Errorf("%s can't be given Magpie Image", agent))
	}
	return res, nil
}
