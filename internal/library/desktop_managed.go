package library

// Claude Desktop on magpie's gateway (its 3p mode) runs only commands from
// its claude_desktop_config.json, and its Connectors' "Add custom
// connector" needs a claude.ai sign-in it doesn't have there. What it
// takes in 3p mode is its gateway profile's managedMcpServers, a list of
// servers it connects to itself (Desktop 7.37095's managedConfigSchemas:
// flatKey managedMcpServers, 3p scope from 1.2581.0): a remote server the
// library gives Desktop goes there, into each profile of magpie's Desktop
// applies (agent.DesktopProfiles), as {name, transport, url, headers}.
//
// The list is the user's too: Desktop's own window adds to it, and a
// profile the user made for magpie's gateway starts magpie's
// (desktopOwnGatewayProfile). magpie writes and takes out only the
// entries it wrote, by the names it keeps of them (Applied.Managed), in
// their place in the list; an entry of the user's by a server's name is
// left as it is and the server isn't given (errDesktopManagedOwn).
//
// Desktop drops an entry it can't read and, when it can read none of
// them, blocks every tool (failClosedValue), so only what it takes is
// written: a url of https, or of http on its loopback names alone
// (127.0.0.1, localhost, [::1]: the url rule q({allowLoopbackHttp})).
// A server magpie is signed in to is given as the gateway's
// http://127.0.0.1:<port>/mcp/<name> (through), which that rule takes.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

const desktopManagedKey = "managedMcpServers"

// desktopManagedList is the profile's managedMcpServers as Desktop reads
// it: a list, or a JSON string holding one; none when the key is missing.
func desktopManagedList(path string) ([]json.RawMessage, error) {
	raw, err := edit.Read(path)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(edit.TrimBOM(raw), &doc); err != nil || doc == nil {
		return nil, fmt.Errorf("%s: not a JSON object", path)
	}
	v, ok := doc[desktopManagedKey]
	if !ok || string(v) == "null" {
		return nil, nil
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		v = json.RawMessage(s)
	}
	var list []json.RawMessage
	if err := json.Unmarshal(v, &list); err != nil {
		return nil, fmt.Errorf("%s: %s is not a list", path, desktopManagedKey)
	}
	return list, nil
}

func desktopManagedName(raw json.RawMessage) string {
	var e struct {
		Name string `json:"name"`
	}
	json.Unmarshal(raw, &e)
	return e.Name
}

// desktopManagedEntries is each entry of the list by its name, the first
// by a name.
func desktopManagedEntries(path string) (map[string]map[string]any, error) {
	list, err := desktopManagedList(path)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for _, raw := range list {
		n := desktopManagedName(raw)
		if n == "" || out[n] != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil && m != nil {
			out[n] = m
		}
	}
	return out, nil
}

// desktopManagedPut writes o as the entry called name, in place of the
// first by that name or after the others.
func desktopManagedPut(path, name string, o ordered) error {
	list, err := desktopManagedList(path)
	if err != nil {
		return err
	}
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(list, func(r json.RawMessage) bool { return desktopManagedName(r) == name }); i >= 0 {
		list[i] = b
	} else {
		list = append(list, b)
	}
	return edit.SetJSON(path, edit.KV{Path: desktopManagedKey, Value: list})
}

// desktopManagedDel takes the first entry called name out of the list,
// the others as they are, and the key with the last one.
func desktopManagedDel(path, name string) error {
	list, err := desktopManagedList(path)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(r json.RawMessage) bool { return desktopManagedName(r) == name })
	if i < 0 {
		return nil
	}
	list = slices.Delete(list, i, i+1)
	if len(list) == 0 {
		return edit.DelJSON(path, desktopManagedKey)
	}
	return edit.SetJSON(path, edit.KV{Path: desktopManagedKey, Value: list})
}

// desktopURLOK is a server url Desktop's managedMcpServers takes: https,
// or http to 127.0.0.1, localhost or [::1].
func desktopURLOK(u string) bool {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Host == "" {
		return false
	}
	switch p.Scheme {
	case "https":
		return true
	case "http":
		h := strings.ToLower(p.Hostname())
		return h == "127.0.0.1" || h == "localhost" || h == "::1"
	}
	return false
}

var errDesktopURL = errors.New("Claude Desktop connects to a remote server only over https, or over http on this computer")

// errDesktopManagedOwn: Desktop's profile has a server by this name the
// user added, which magpie leaves as it is.
var errDesktopManagedOwn = errors.New("Claude Desktop has a server by this name of its own, which magpie leaves as it is: give the server another name to give it to Claude Desktop")

// syncDesktopManaged gives Claude Desktop the remote servers ticked for
// it, in the managedMcpServers of each profile of magpie's it applies, and
// takes out the entries magpie wrote there for servers it no longer
// gives it. Off magpie's gateway it has no such profile: the entries
// magpie wrote went with the profile (desktopOff keeps it, and puts it
// back when Desktop is on magpie again), so their names stay recorded,
// to be taken out then if no longer given.
func (l *Library) syncDesktopManaged(t *Target, b *backups, res *Result) {
	if t.MCP.Format != fmtDesktop || t.Gone {
		return
	}
	id := t.Agent.ID
	var given []*Server
	for _, s := range l.MCP {
		if slices.Contains(s.Agents, id) && s.Remote() {
			given = append(given, s)
		}
	}
	paths := t.MCP.Managed
	a := l.Applied[id]
	if (a == nil || len(a.Managed) == 0) && len(given) == 0 {
		desktopSeen.note(id, "", false)
		return
	}
	desktopSeen.note(id, strings.Join(paths, "\n"), true)
	if len(paths) == 0 {
		for _, s := range given {
			res.unfit(id, "mcp:"+s.Name, errNoRemote)
		}
		return
	}
	a = l.applied(id)
	if slices.ContainsFunc(given, givesSecret) {
		for _, p := range paths {
			edit.HoldsSecret(p)
		}
	}
	lists := make([]map[string]map[string]any, len(paths))
	for i, p := range paths {
		e, err := desktopManagedEntries(p)
		if err != nil {
			res.fail(id, "mcp", err)
			return
		}
		lists[i] = e
	}
	write := func(what, p string, f func() error) bool {
		if err := b.keep(id, p); err != nil {
			res.fail(id, what, err)
			return false
		}
		if err := f(); err != nil {
			res.fail(id, what, err)
			return false
		}
		res.changed(id)
		return true
	}
	// Desktop's main process connects to the server itself, on this
	// computer: a server magpie signed in to is the gateway's loopback
	// address, which takes no key from here
	base := gateway.URL()
	var mine []string
	for _, name := range a.Managed {
		if slices.ContainsFunc(given, func(s *Server) bool { return s.Name == name && t.MCP.supports(through(s, base)) == nil }) {
			continue
		}
		kept := false
		for i, p := range paths {
			if _, ok := lists[i][name]; ok && !write("mcp:"+name, p, func() error { return desktopManagedDel(p, name) }) {
				kept = true
			}
		}
		if kept {
			mine = append(mine, name)
		}
	}
	for _, s := range given {
		s = through(s, base)
		if err := t.MCP.supports(s); err != nil {
			res.cant(id, "mcp:"+s.Name, err)
			continue
		}
		ours := slices.Contains(a.Managed, s.Name)
		if !ours && slices.ContainsFunc(lists, func(e map[string]map[string]any) bool { return e[s.Name] != nil }) {
			res.fail(id, "mcp:"+s.Name, errDesktopManagedOwn)
			continue
		}
		in := ours
		for i, p := range paths {
			old := lists[i][s.Name]
			e := desktopManagedEntry(s, old)
			if old != nil && desktopSame(old, e) {
				in = true
				continue
			}
			if write("mcp:"+s.Name, p, func() error { return desktopManagedPut(p, s.Name, e) }) {
				in = true
			}
		}
		if in {
			mine = append(mine, s.Name)
		}
	}
	a.Managed = mine
}

// desktopManagedEntry is s as an entry of managedMcpServers, with what
// else the entry magpie wrote had in it since (Desktop's toolPolicy, an
// icon) kept.
func desktopManagedEntry(s *Server, old map[string]any) ordered {
	o := ordered{{"name", s.Name}, {"transport", s.Transport}, {"url", s.URL}}
	if len(s.Headers) > 0 {
		o = append(o, kv{"headers", s.Headers})
	}
	var rest []string
	for k := range old {
		switch k {
		case "name", "transport", "url", "headers":
		default:
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		o = append(o, kv{k, old[k]})
	}
	return o
}

// desktopSame is whether old reads as o does.
func desktopSame(old map[string]any, o ordered) bool {
	b, err := json.Marshal(o)
	if err != nil {
		return false
	}
	var m map[string]any
	return json.Unmarshal(b, &m) == nil && reflect.DeepEqual(old, m)
}

// desktopSeen is, for each Claude Desktop given a remote server or
// holding one magpie gave it, the profiles its last sync found
// (Target.MCP.Managed): KeepLinked syncs again once they change, Desktop
// put on magpie's gateway or taken off it, which no change of the
// library's does. In memory: the app's start syncs every agent.
var desktopSeen = seenProfiles{m: map[string]string{}}

type seenProfiles struct {
	sync.Mutex
	m map[string]string
}

func (p *seenProfiles) note(id, paths string, keep bool) {
	p.Lock()
	defer p.Unlock()
	if keep {
		p.m[id] = paths
	} else {
		delete(p.m, id)
	}
}

// moved is whether a Desktop noted has other profiles now.
func (p *seenProfiles) moved() bool {
	p.Lock()
	seen := maps.Clone(p.m)
	p.Unlock()
	h := home()
	for id, was := range seen {
		if strings.Join(agent.DesktopProfiles(h, id == agent.DesktopTwinID), "\n") != was {
			return true
		}
	}
	return false
}

// keepDesktopManaged is KeepLinked's: Claude Desktop, put on magpie's
// gateway, gets the remote servers ticked for it, and a profile of
// magpie's it was given back loses those it no longer has.
func keepDesktopManaged() {
	if !desktopSeen.moved() {
		return
	}
	res, err := changeMCP(func(*Library) error { return nil })
	if err != nil {
		log.Println("library: Claude Desktop's gateway:", err)
		return
	}
	for _, p := range Failed(res.Problems) {
		log.Println("library: Claude Desktop's gateway:", p.Agent, p.What, p.Error)
	}
}
