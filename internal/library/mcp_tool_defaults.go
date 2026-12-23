package library

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/tooldefaults"
)

// A server's tools can have default arguments (Server.ToolDefaults,
// rigentei on X: output_format=json for a search tool, once for every
// agent): one a call leaves out is filled in, one it sends stays. No
// agent's own config has such a setting, so they are filled in where
// magpie passes the call on:
//
//   - the MCP router, and what calls through it (run_code, an artifact's
//     page, a caller elsewhere): theHub.Call;
//   - magpie's own routes, given to a keyed caller elsewhere in place of
//     the program (HubServer.Defaults): the gateway's hubOwnRun;
//   - /mcp/run/<name> and /mcp/<name>, a server magpie runs for Codex or is
//     signed in to, with the router off or passed by, and the plugins'
//     tools at /mcp/magpie/tools: the gateway, which asks here
//     (ServerToolDefaults, PluginToolDefaults).
//
// An agent that starts or reaches the server itself sends what it sends.

func init() {
	gateway.ServerToolDefaults = relayToolDefaults
	gateway.PluginToolDefaults = func(plugin string) tooldefaults.Tools {
		return savedToolDefaults(func(s savedDefaults) bool { return s.Plugin == plugin })
	}
}

// ServerToolDefault sets what the server's tool is given for the argument
// arg when a call leaves it out: value, as JSON, or nothing when it is "".
// The page sets one at a time, so none it hasn't seen is written over.
func ServerToolDefault(name, tool, arg, value string) (*Result, error) {
	one, err := tooldefaults.Tools{tool: {arg: json.RawMessage(value)}}.Clean()
	if err != nil {
		return nil, err
	}
	tool, arg = strings.TrimSpace(tool), strings.TrimSpace(arg)
	return changeMCP(func(l *Library) error {
		s := l.server(name)
		if s == nil {
			return fmt.Errorf("no server called %s", name)
		}
		all := tooldefaults.Tools{}
		maps.Copy(all, s.ToolDefaults)
		args := maps.Clone(all[tool])
		if args == nil {
			args = map[string]json.RawMessage{}
		}
		delete(args, arg)
		maps.Copy(args, one[tool])
		all[tool] = args
		all, err := all.Clean()
		if err != nil {
			return err
		}
		s.ToolDefaults = all
		return nil
	})
}

// reachesItself is whether t's agent, given s, starts or reaches it with
// no magpie between them, so that its calls are given no defaults: the
// page names it beside them. hub is whether the agent is on the router.
func reachesItself(s *Server, t *Target, hub, signedIn bool) bool {
	switch {
	case hub && inHub(s, t.Agent.ID), s.Plugin != "":
		return false
	case s.Transport == "http":
		return !signedIn
	case s.Transport == "stdio" && s.Hub != HubDirect && runsFor(t, gatewayOf(t)):
		_, ok := specOf(s)
		return !ok
	}
	return true
}

// toolDefaultsOf are s's defaults for a call the hub makes, nil for none.
func toolDefaultsOf(s *Server) *tooldefaults.Server {
	if len(s.ToolDefaults) == 0 {
		return nil
	}
	return &tooldefaults.Server{Defaults: s.ToolDefaults, Args: func(ctx context.Context, tool string) tooldefaults.Args {
		var ts []map[string]json.RawMessage
		var err error
		if s.Plugin != "" {
			ts, err = pluginHubTools(ctx, s)
		} else {
			ts, err = backendOf(s).lastTools(ctx)
		}
		if err != nil {
			return tooldefaults.Unknown
		}
		for _, t := range ts {
			var name string
			if json.Unmarshal(t["name"], &name) == nil && name == tool {
				return tooldefaults.Parse(t["inputSchema"])
			}
		}
		return tooldefaults.Unknown
	}}
}

// lastToolsWait is how long a call waits for a server's list of tools, to
// check its defaults by: one that doesn't list them can still run one.
const lastToolsWait = 10 * time.Second

// lastTools are the server's tools as it last listed them, asked for when
// it hasn't since it was started or said they changed.
func (b *backend) lastTools(ctx context.Context) ([]map[string]json.RawMessage, error) {
	b.mu.Lock()
	ts, ok := b.list, b.listed
	b.mu.Unlock()
	if ok {
		return ts, nil
	}
	// its start isn't in the wait: the call needs that itself
	if _, err := b.connect(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lastToolsWait)
	defer cancel()
	return b.tools(ctx)
}

// ---- the relays -------------------------------------------------------------

type savedDefaults struct {
	Name, Plugin string
	ToolDefaults tooldefaults.Tools
}

// savedToolDefaults are the defaults of the first server that is is, from
// the saved library, read once each time the file changes: the relays ask
// on every request (as hubOn).
func savedToolDefaults(is func(savedDefaults) bool) tooldefaults.Tools {
	savedMu.RLock()
	defer savedMu.RUnlock()
	all, err := filememo.ReadNow("library tool defaults", path(), func(b []byte) ([]savedDefaults, error) {
		var l struct {
			MCP []savedDefaults `json:"mcp"`
		}
		if b = edit.TrimBOM(b); len(b) == 0 {
			return nil, nil
		}
		err := json.Unmarshal(b, &l)
		return slices.DeleteFunc(l.MCP, func(s savedDefaults) bool { return len(s.ToolDefaults) == 0 }), err
	})
	if err != nil {
		return nil
	}
	if i := slices.IndexFunc(all, is); i >= 0 {
		return all[i].ToolDefaults
	}
	return nil
}

// relayed is what the tools of the servers the relays pass on take, by
// server and tool, as each last listed them to an agent (Relax): magpie
// keeps no list of its own for those.
var relayed struct {
	sync.Mutex
	m map[string]map[string]tooldefaults.Args
}

// relayToolDefaults are the defaults of the server called name, for the
// relays; nil for none.
func relayToolDefaults(name string) *tooldefaults.Server {
	d := savedToolDefaults(func(s savedDefaults) bool { return s.Name == name })
	if d == nil {
		return nil
	}
	return &tooldefaults.Server{
		Defaults: d,
		Args: func(_ context.Context, tool string) tooldefaults.Args {
			relayed.Lock()
			a, ok := relayed.m[name][tool]
			relayed.Unlock()
			if ok {
				return a
			}
			// not listed since magpie started: as the Library last
			// checked it, where the default was given
			checked.Lock()
			defer checked.Unlock()
			for _, t := range checked.m[name].h.ToolList {
				if t.Name == tool {
					return t.Takes
				}
			}
			return tooldefaults.Unknown
		},
		Listed: func(tool string, schema json.RawMessage) { relayListed(name, tool, tooldefaults.Parse(schema)) },
	}
}

func relayListed(name, tool string, a tooldefaults.Args) {
	relayed.Lock()
	defer relayed.Unlock()
	if relayed.m == nil {
		relayed.m = map[string]map[string]tooldefaults.Args{}
	}
	if relayed.m[name] == nil {
		relayed.m[name] = map[string]tooldefaults.Args{}
	}
	relayed.m[name][tool] = a
}

// relayForget drops what the relays heard of the server called name: it
// was checked since, or changed, and its tools may take other arguments.
func relayForget(name string) {
	relayed.Lock()
	delete(relayed.m, name)
	relayed.Unlock()
}
