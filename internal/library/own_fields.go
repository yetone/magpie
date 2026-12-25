package library

import (
	"math"
	"slices"
)

// What the user added to a server's entry in an agent's own file, beside
// the keys magpie writes (Codex's default_tools_approval_mode and a tool's
// approval_mode, an autoApprove), stays while the entry does (merged). An
// entry taken out, with the router or the server switched off, took it
// along: switched on again, the server was asked about at every call
// (huipeng on Discord). It is kept in Applied.Own until the server is
// written there again, and forgotten once the Library has no such server.

// ownFields are the fields of e, the agent's entry for s, that aren't
// magpie's: neither a key magpie writes, nor a default or a timeout as it
// wrote it (w), nor the tools it left out there (off). Whether the entry
// was switched off isn't one: a server given again is on.
func (f *mcpFile) ownFields(s *Server, e map[string]any, w timesWrote, off []string) map[string]any {
	if s == nil || len(e) == 0 {
		return nil
	}
	s = withWrote(s, w)
	drop := append(slices.Clone(f.mine(s)), "enabled", "disabled")
	if k := f.startupKey(); k != "" && !f.startupTheirs(s, e) {
		drop = append(drop, k)
	}
	if k, ok := f.callKey(); ok && !f.callTheirs(s, e) {
		drop = append(drop, k.key)
	}
	if f.Format == fmtPiNative && piDirectBefore(s, e) {
		drop = append(drop, "toolExposure")
	}
	for _, d := range f.encode(s) {
		if v, ok := e[d.k]; ok && sameValue(v, d.v) {
			drop = append(drop, d.k)
		}
	}
	var o ordered
	for k, v := range e {
		if !slices.Contains(drop, k) {
			o = append(o, kv{k, v})
		}
	}
	if len(f.toolsKey()) > 0 {
		if edit, _, err := entryToolsEdit(f, e, off, nil); err == nil {
			o = edit.apply(o)
		}
	}
	if len(o) == 0 {
		return nil
	}
	own := make(map[string]any, len(o))
	for _, x := range o {
		own[x.k] = x.v
	}
	return own
}

// ownBack are the fields kept of an entry as they go into the agent's file
// again. JSON has one kind of number: a whole one read from library.json
// is an integer there, as Codex wants of startup_timeout_ms.
func ownBack(own map[string]any) map[string]any {
	if len(own) == 0 {
		return nil
	}
	out := make(map[string]any, len(own))
	for k, v := range own {
		out[k] = wholeNumbers(v)
	}
	return out
}

func wholeNumbers(v any) any {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return int64(x)
		}
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = wholeNumbers(y)
		}
		return out
	case map[string]any:
		return ownBack(x)
	}
	return v
}

// keepOwn puts by what the user added to the entry of name taken out of
// the agent's file. s is the Library's server, nil when it has none by
// that name any more: nothing is kept for one.
func (a *Applied) keepOwn(f *mcpFile, s *Server, name string, e map[string]any, w timesWrote, off []string) {
	own := f.ownFields(s, e, w, off)
	if own == nil {
		return
	}
	if a.Own == nil {
		a.Own = map[string]map[string]any{}
	}
	a.Own[name] = own
}

// dropOwn forgets what was kept for the servers of names, and for those
// neither the router nor in the Library any more.
func (a *Applied) dropOwn(l *Library, names []string) {
	for name := range a.Own {
		if slices.Contains(names, name) || name != HubEntry && l.server(name) == nil {
			delete(a.Own, name)
		}
	}
	if len(a.Own) == 0 {
		a.Own = nil
	}
}

// renameOwn carries what was kept for a server over to its new name, and
// has the sync that takes its old entries out keep theirs under it.
func (l *Library) renameOwn(old, name string) {
	for _, a := range l.Applied {
		if own := a.Own[old]; own != nil {
			delete(a.Own, old)
			a.Own[name] = own
		}
	}
	if l.renamed == nil {
		l.renamed = map[string]string{}
	}
	l.renamed[old] = name
}
