package library

import (
	"context"
	"encoding/json"
)

// A server magpie holds a connection to keeps the tools it listed for as
// long as magpie runs: the router lists them once, and Codex's /mcp/run
// answers a session's first lists from what the server said before. One
// that changes its tools without saying so (a command updated, a remote
// server redeployed) kept its old list until magpie was restarted, every
// server with it (zhao_jiaxi_3261 on X). ReconnectServer is the Library's
// Reconnect: the server called name is connected to anew where magpie
// holds it, and its tools listed again; agents on the router are told
// their tools changed when they did (hubEvents), and a Codex session's
// server is started again on its next call, the session told to list its
// tools again.

// ReconnectServer connects anew to the server called name where magpie
// holds a connection to it, in this process: the router's and Codex's
// sessions'. One magpie holds no connection to is left for the next call
// to connect, as it would be; the error is why its tools couldn't be
// listed again.
func ReconnectServer(ctx context.Context, name string) error {
	runReconnect(name)
	return hubReconnect(ctx, name)
}

func (theHub) Reconnect(ctx context.Context, name string) error { return ReconnectServer(ctx, name) }

// hubReconnect ends the router's connection to the server called name and,
// when it had listed the server's tools, lists them again over a new one:
// a list unlike the last changes the hub's Version (tools), which tells
// the agents.
func hubReconnect(ctx context.Context, name string) error {
	hubPool.Lock()
	b := hubPool.m[name]
	hubPool.Unlock()
	if b == nil {
		return nil
	}
	b.mu.Lock()
	// a list being asked for now is the old connection's: waited for, so
	// that the one asked here is the new one's
	wait := b.listing
	b.mu.Unlock()
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return nil
	}
	c := b.conn
	b.conn, b.listed = nil, false
	if b.idle != nil {
		b.idle.Stop()
		b.idle = nil
	}
	had := !b.at.IsZero()
	b.mu.Unlock()
	if c != nil {
		c.close()
	}
	// forgetFailed's "connection refused" from before is checked again
	forgetFailed(name)
	if !had {
		return nil
	}
	_, err := b.tools(ctx)
	return err
}

// runReconnect ends the server of each Codex session of the server called
// name, forgets what it said (its lists), and tells each session with a
// stream open that its lists changed: the next call starts the server as
// it is now, and the next list is its own.
func runReconnect(name string) {
	runs.Lock()
	var ss []*runSession
	for _, s := range runs.sessions {
		if s.name == name {
			ss = append(ss, s)
		}
	}
	runs.Unlock()
	seen := map[string]bool{}
	for _, s := range ss {
		s.mu.Lock()
		spec := s.spec
		s.mu.Unlock()
		if k := spec.key(); !seen[k] {
			seen[k] = true
			forget(spec, runLists...)
		}
		s.stop()
		for _, m := range runChanged {
			s.toClient(m)
		}
	}
	// a spec no session holds now: what the server said is forgotten too
	if spec, ok := runSpecOf(name); ok && !seen[spec.key()] {
		forget(spec, runLists...)
	}
}

// runChanged are the notifications a session is told its lists changed by.
var runChanged = func() [][]byte {
	var out [][]byte
	for _, m := range []string{"notifications/tools/list_changed", "notifications/prompts/list_changed", "notifications/resources/list_changed"} {
		b, _ := json.Marshal(map[string]string{"jsonrpc": "2.0", "method": m})
		out = append(out, b)
	}
	return out
}()
