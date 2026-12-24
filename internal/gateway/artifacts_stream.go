package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// pageStream is a stream of events, each a JSON object, to an artifact's
// page or its viewer shell. They ask for it as a WebSocket: a browser
// opens six HTTP/1.1 connections to a host, all its tabs together, and
// server-sent events keep one for as long as their page is open, so with
// a few artifacts open the next one waited for ever (chiyan171, #9043). A
// WebSocket isn't one of the six. Server-sent events are still answered,
// to a page loaded before an update and where a proxy passes no
// WebSocket on (stream in runtime.js and shell.js).
type pageStream struct {
	ctx context.Context // done once the page is gone
	w   http.ResponseWriter
	rc  *http.ResponseController
	ws  *websocket.Conn // nil: server-sent events
}

// openPageStream answers r, whose token and viewer are judged already,
// with the stream it asks for. false: it couldn't, and r is answered.
//
// shell: the stream is the viewer shell's, and a socket for it is opened
// from the shell's own origin alone. The page's origin is opaque (Origin:
// null), and its token is what lets it in, as for its room (artifactLive).
func openPageStream(w http.ResponseWriter, r *http.Request, shell bool) (*pageStream, bool) {
	p := &pageStream{ctx: r.Context(), w: w, rc: http.NewResponseController(w)}
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		if shell && !sameOriginSocket(r) && r.Header.Get("Origin") != viewerOrigin(r) {
			artifactAPIError(w, http.StatusForbidden, "not_granted", "this isn't the artifact's viewer")
			return nil, false
		}
		// whose page it is has been judged
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return nil, false
		}
		// the page only listens; reading is what tells that it left
		p.ws, p.ctx = ws, ws.CloseRead(r.Context())
		return p, true
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if !p.write("retry: 2000\n: magpie\n\n") {
		p.close()
		return nil, false
	}
	return p, true
}

// pageStreamWrite is how long one write to a page may take.
const pageStreamWrite = 10 * time.Second

func (p *pageStream) write(s string) bool {
	_ = p.rc.SetWriteDeadline(time.Now().Add(pageStreamWrite))
	if _, err := io.WriteString(p.w, s); err != nil {
		return false
	}
	return p.rc.Flush() == nil
}

// send tells the page each event; false: the page is gone.
func (p *pageStream) send(events ...any) bool {
	for _, e := range events {
		b, err := json.Marshal(e)
		if err != nil {
			return false
		}
		if p.ws == nil {
			if !p.write("data: " + string(b) + "\n\n") {
				return false
			}
			continue
		}
		ctx, done := context.WithTimeout(p.ctx, pageStreamWrite)
		err = p.ws.Write(ctx, websocket.MessageText, b)
		done()
		if err != nil {
			return false
		}
	}
	return true
}

// beat keeps the stream open past what lets an idle connection go, and
// finds out that the page is gone; false: it is.
func (p *pageStream) beat() bool {
	if p.ws == nil {
		return p.write(": beat\n\n")
	}
	ctx, done := context.WithTimeout(p.ctx, pageStreamWrite)
	defer done()
	return p.ws.Ping(ctx) == nil
}

func (p *pageStream) close() {
	if p.ws != nil {
		// the page opens another, unless it is the one that left
		p.ws.Close(websocket.StatusGoingAway, "")
		return
	}
	_ = p.rc.SetWriteDeadline(time.Time{})
}
