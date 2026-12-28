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

// The plugins' tools have an address of their own there too
// (/mcp/magpie/tools), held to the Library the same way.

func init() {
	gateway.MCPRelay = relayRule
	gateway.PluginToolsOff = pluginToolsOff
}

// pluginToolsOff is gateway.PluginToolsOff: a plugin's tool is off when its
// server in the Library is hidden (PluginServerOn), has the tool turned
// off, or was removed by the user. A plugin given no server yet
// (adoptPlugins) has none off.
func pluginToolsOff() (func(plugin, tool string) bool, error) {
	type rules struct {
		MCP     []*Server `json:"mcp"`
		Offered []string  `json:"pluginsOffered"`
	}
	savedMu.RLock()
	l, err := filememo.ReadNow("library plugin tools off", path(), func(b []byte) (l rules, err error) {
		if b = edit.TrimBOM(b); len(b) == 0 {
			return l, nil
		}
		err = json.Unmarshal(b, &l)
		l.MCP = slices.DeleteFunc(l.MCP, func(s *Server) bool { return s == nil || s.Plugin == "" })
		return l, err
	})
	savedMu.RUnlock()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return func(plugin, tool string) bool {
		i := slices.IndexFunc(l.MCP, func(s *Server) bool { return s.Plugin == plugin })
		if i < 0 {
			return slices.Contains(l.Offered, plugin)
		}
		return l.MCP[i].Hidden || slices.Contains(l.MCP[i].DisabledTools, tool)
	}, nil
}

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
