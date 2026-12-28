package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth"
)

// The gateway passes a caller on to a remote server magpie is signed in to
// at /mcp/<name>. An agent on this computer has what the user set for that
// server in its own config (through). A caller on another computer with a
// gateway key has none of it, so the gateway holds it to the Library's
// rule: the headers, the tools turned off, the server turned off.

func init() { gateway.MCPRelay = relayRule }

// relayRule is gateway.MCPRelay: what a caller on another computer is held
// to at the server called name. A sign-in with no server of its name in
// the Library has no rule.
func relayRule(name string) (gateway.MCPRule, error) {
	savedMu.RLock()
	all, err := filememo.ReadNow("library relay rules", path(), func(b []byte) ([]*Server, error) {
		var l struct {
			MCP []*Server `json:"mcp"`
		}
		if b = edit.TrimBOM(b); len(b) == 0 {
			return nil, nil
		}
		err := json.Unmarshal(b, &l)
		return slices.DeleteFunc(l.MCP, func(s *Server) bool { return s == nil || !s.Remote() }), err
	})
	savedMu.RUnlock()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return gateway.MCPRule{}, fmt.Errorf("magpie's Library can't be read, so the MCP server %s isn't lent to another computer: %w", name, err)
	}
	i := slices.IndexFunc(all, func(s *Server) bool { return s.Name == name })
	if i < 0 {
		return gateway.MCPRule{}, nil
	}
	s := all[i].live() // shared with the other readers: not to be changed
	switch {
	case s.Hidden:
		return gateway.MCPRule{}, errors.New("the MCP server " + name + " is turned off in magpie's Library")
	case hereOnly(s):
		return gateway.MCPRule{}, errors.New("the MCP server " + name + " is for the computer magpie runs on only")
	case !mcpauth.SignedIn(name, s.URL):
		return gateway.MCPRule{}, errors.New("magpie isn't signed in to the MCP server " + name + " at the address its Library has")
	}
	return gateway.MCPRule{Off: s.DisabledTools, Headers: func() (map[string]string, error) {
		set := map[string]string{}
		for k, v := range s.Headers {
			// magpie's token goes in its place (through)
			if !strings.EqualFold(k, "Authorization") {
				set[k] = v
			}
		}
		set, unset := expandAll(set)
		if len(unset) > 0 {
			return nil, fmt.Errorf("a header of the MCP server %s in magpie's Library is made of %s, which isn't set on the computer magpie runs on", name, strings.Join(unset, ", "))
		}
		return set, nil
	}}, nil
}
