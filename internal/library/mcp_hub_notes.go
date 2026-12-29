package library

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// A call through the router whose agent asked to be told its progress, or
// its server's log lines (gateway.HubNoteOf), is sent to its server with a
// progressToken of magpie's own, one for each call, so two calls on one
// server, an agent's each or two agents', never take each other's: the
// server's notifications/progress under that token, and its
// notifications/message about that call, are handed to the call's
// gateway.HubNote, which tells them to its agent (#7920).
//
// Which call a log line is about: on a streamable HTTP server, the call
// whose POST's event stream it came on; on a command or an SSE server, whose
// replies share one stream, the one request waiting then, and none while
// two or more are, since it can't be told whose it is.

// callNotes is where one call's notifications from its server go, and
// how its agent is asked what the server asks during it (hub_ask.go): ctx
// is the call's. note or ask may be nil.
type callNotes struct {
	token string
	note  gateway.HubNote
	ctx   context.Context
	ask   gateway.HubAsk
}

var progressTokens atomic.Int64

// newCallNotes is a call's notes, with a progressToken no other call has.
func newCallNotes(note gateway.HubNote) *callNotes {
	return &callNotes{token: fmt.Sprintf("magpie-%d", progressTokens.Add(1)), note: note}
}

type callNotesKey struct{}

func withNotes(ctx context.Context, n *callNotes) context.Context {
	return context.WithValue(ctx, callNotesKey{}, n)
}

func notesOf(ctx context.Context) *callNotes {
	n, _ := ctx.Value(callNotesKey{}).(*callNotes)
	return n
}

// progressTokenOf is the progressToken a notifications/progress names,
// when it is one magpie gives (a string).
func progressTokenOf(m *rpcMsg) string {
	var p struct {
		Token json.RawMessage `json:"progressToken"`
	}
	var tok string
	if json.Unmarshal(m.Params, &p) != nil || json.Unmarshal(p.Token, &tok) != nil {
		return ""
	}
	return tok
}

// take hands m to the call when it is about it: its progress, under its
// own token, or a log line. Anything else is let be.
func (n *callNotes) take(m *rpcMsg) {
	if n == nil || n.note == nil {
		return
	}
	switch m.Method {
	case "notifications/progress":
		if progressTokenOf(m) != n.token {
			return
		}
	case "notifications/message":
	default:
		return
	}
	n.note(m.Method, m.Params)
}

// A server's requests being answered at once, and the bytes of them: past
// either, one isn't answered. The server decides how many it sends, and
// each has a goroutine, and over HTTP a connection, of its own.
const (
	serverAsksMost     = 256
	serverAsksMostHeld = 4 * messageMost
)

// serverAsks is the requests one server made of magpie that are being
// answered now.
type serverAsks struct {
	mu      sync.Mutex
	n, held int
}

// take is room for a request of size bytes, and whether there is any.
func (a *serverAsks) take(size int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.n >= serverAsksMost || a.held+size > serverAsksMostHeld {
		return false
	}
	a.n++
	a.held += size
	return true
}

func (a *serverAsks) free(size int) {
	a.mu.Lock()
	a.n--
	a.held -= size
	a.mu.Unlock()
}

// answer answers a request the server made of magpie, m, with send,
// off the goroutine that reads the server: ping, and a question for the
// user (gateway.HubAsked) asked of the agent of the call it is about
// (whose; nil when it can't be told), when it can be asked. Anything else
// is a method magpie doesn't offer, as before (#6137).
func (a *serverAsks) answer(m *rpcMsg, whose func() *callNotes, send func(context.Context, []byte) error) {
	id, method := json.RawMessage(bytes.TrimSpace(m.ID)), m.Method
	var params json.RawMessage
	var n *callNotes
	if slices.Contains(gateway.HubAsked, method) {
		n, params = whose(), m.Params
	}
	size := len(id) + len(method) + len(params)
	if !a.take(size) {
		return
	}
	// not the whole message, whose bytes these may be (rpcMsg.view)
	id, method, params = bytes.Clone(id), strings.Clone(method), bytes.Clone(params)
	go func() {
		defer a.free(size)
		reply := map[string]any{"jsonrpc": "2.0", "id": id}
		refuse := func(why string) {
			reply["error"] = map[string]any{"code": -32601, "message": why}
		}
		switch {
		case method == "ping":
			reply["result"] = map[string]any{}
		case n != nil && n.ask != nil:
			res, rpcErr, err := n.ask(n.ctx, method, params)
			switch {
			case err != nil:
				refuse("magpie's hub couldn't ask the agent " + method + ": " + err.Error())
			case len(rpcErr) > 0:
				reply["error"] = rpcErr
			default:
				if len(res) == 0 {
					res = json.RawMessage("{}")
				}
				reply["result"] = res
			}
		default:
			refuse("magpie's hub doesn't offer " + method)
		}
		out, _ := json.Marshal(reply)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = send(ctx, out)
	}()
}
