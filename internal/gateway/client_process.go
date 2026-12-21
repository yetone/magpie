package gateway

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/clientapp"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// connCaller is the app on this computer that holds one connection to
// the gateway, found once, on the first request of the connection that
// needs it (processApp).
type connCaller struct {
	client, server netip.AddrPort
	once           sync.Once
	name           string
	// named: whether the user named a library (userNames), asked once a
	// connection for the library its calls say
	mu    sync.Mutex
	named map[string]bool
}

type connCallerKey struct{}

// callerConn is the gateway server's ConnContext: a connection from
// loopback gets a connCaller, which costs nothing until a request on it
// names no client of its own. One from anywhere else gets none, so a
// remote or LAN caller is never looked up.
func callerConn(ctx context.Context, c net.Conn) context.Context {
	client, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil || !client.Addr().Unmap().IsLoopback() {
		return ctx
	}
	server, err := netip.ParseAddrPort(c.LocalAddr().String())
	if err != nil {
		return ctx
	}
	return context.WithValue(ctx, connCallerKey{}, &connCaller{client: client, server: server})
}

// processApp is the app whose process holds r's connection, by the name
// its record keeps (clientWord of the name the system shows it by), for a
// request from this computer only (local: not passed on by a proxy or a
// tunnel here, nor through the page port). Looked up once a connection,
// never once a request: an HTTP/1.1 connection carries every request of
// a client in turn. "" when it can't be told: no connection noted, a
// process magpie can't see, a runtime or a script with no app, a browser.
func processApp(r *http.Request) string {
	c, ok := r.Context().Value(connCallerKey{}).(*connCaller)
	if !ok || !local(r) {
		return ""
	}
	c.once.Do(func() { c.name = appOfConn(c.client, c.server) })
	return c.name
}

// appOfConn names the app that holds the connection from client to
// server (lookUpConn). A var: the tests' TestMain turns it off, so a
// test's own processes are never looked up and named.
var appOfConn = lookUpConn

// lookUpConn names the app that holds the connection from client to
// server, and keeps its name and icon as the client's look until the
// user gives one (clientapp.Remember).
func lookUpConn(client, server netip.AddrPort) string {
	pid, err := proc.ConnOwner(client, server)
	if err != nil {
		return ""
	}
	a, ok := appOfPid(pid)
	if !ok {
		return ""
	}
	n := clientWord(a.Name)
	if n != "" {
		clientapp.Remember(n, a, provider.StoreIcon)
	}
	return n
}

// appOfPid is clientapp.Of, a var so a test names its own child.
var appOfPid = clientapp.Of

// processAppOver is processApp for a call whose User-Agent is a
// library's (as): the app, unless the user named the library
// (userNames), asked once a connection and only once an app is found.
func processAppOver(r *http.Request, as string) string {
	n := processApp(r)
	if n == "" {
		return ""
	}
	c := r.Context().Value(connCallerKey{}).(*connCaller)
	c.mu.Lock()
	defer c.mu.Unlock()
	named, ok := c.named[as]
	if !ok {
		named = userNames(as)
		if c.named == nil {
			c.named = map[string]bool{}
		}
		c.named[as] = named
	}
	if named {
		return ""
	}
	return n
}

// userNames says the user named client (a library's id, "python-httpx")
// in a setting that goes by it: counted as an agent or given a look on
// the Usage pages, an agent's effort, suffix, masking, compaction or
// context window, or a routing rule's agents. A call of such a client keeps its
// name, so what the user set goes on matching it.
func userNames(client string) bool {
	is := func(id string) bool { return strings.EqualFold(strings.TrimSpace(id), client) }
	s := settings.Shared()
	if anyKey(settings.ClientAgentsNow(), is) || anyKey(settings.ClientLooksNow(), is) ||
		anyKey(s.AgentSuffix, is) || anyKey(s.AgentRedact, is) || anyKey(s.AgentCompacts, is) || anyKey(s.AgentCompactPcts, is) ||
		anyKey(s.AgentContexts, is) || anyKey(s.AgentEfforts, is) {
		return true
	}
	for _, g := range provider.Groups() {
		for _, rule := range g.Rules {
			if slices.ContainsFunc(rule.Agents, is) {
				return true
			}
			for _, c := range rule.Where {
				if c.Field == "agent" && slices.ContainsFunc(strings.Split(c.Value, ","), is) {
					return true
				}
			}
		}
	}
	return false
}

func anyKey[V any](m map[string]V, is func(string) bool) bool {
	for k := range m {
		if is(k) {
			return true
		}
	}
	return false
}
