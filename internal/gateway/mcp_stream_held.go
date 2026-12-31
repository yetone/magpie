package gateway

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/access"
)

// mcpStreamCheck is how often an open MCP event stream asks whether its
// caller may still have it.
var mcpStreamCheck = 5 * time.Second

// mcpStreamHeld is r with a context that ends once r's caller may no
// longer have server's event stream, and what stops the look at it, which
// is over once that returns, so nothing of r is read after its request. A
// GET's stream (streamable HTTP) goes on for as long as both sides like,
// and what lets it in was asked only as it opened: a gateway key turned
// off, removed, expired or given a new secret, one since held to other MCP
// servers, or a machine magpie no longer answers (stillTaken) went on being
// told what the server says, with the user's sign-in. Any other method's
// answer ends by itself, so r is given back as it came. lent, when it isn't
// nil, is whether the server is still lent to r's caller at all.
func mcpStreamHeld(r *http.Request, server string, lent func(*http.Request) bool) (*http.Request, func()) {
	if r.Method != http.MethodGet {
		return r, func() {}
	}
	who := access.Caller(r.Context())
	if who.KeyID == "" && local(r) {
		return r, func() {} // this computer's own, held to nothing
	}
	_, every := who.MCPServer(server)
	may := func() bool {
		if who.KeyID != "" {
			now, on := access.Lately(who)
			if !on {
				return false
			}
			// the hub is every key's, and holds each call by the server
			// behind it (mcpKeyServe)
			if ok, all := now.MCPServer(server); server != hubServerName && (!ok || all != every) {
				return false
			}
		}
		return stillTaken(r) && (lent == nil || lent(r))
	}
	ctx, end := context.WithCancel(r.Context())
	over := make(chan struct{})
	go func() {
		defer close(over)
		defer end() // nothing looks from here
		defer func() { panicked("the look at an MCP stream's key", recover()) }()
		t := time.NewTicker(mcpStreamCheck)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !may() {
					log.Printf("the event stream of the MCP server %s is closed: gateway key %q may no longer have it", server, who.KeyName)
					return
				}
			}
		}
	}()
	return r.WithContext(ctx), func() {
		end()
		<-over
	}
}
