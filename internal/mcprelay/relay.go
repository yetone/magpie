// Package mcprelay is what `magpie mcp <name>` does: it passes each line of
// an agent's stdio to one of the gateway's own MCP servers over HTTP, and
// each answer back.
//
// It stands apart from internal/browsermcp because two programs run it.
// magpie does, over net/http, and so does magpie's small helper program
// (internal/helperexe), over the few lines of HTTP it carries itself: an
// agent keeps one such process per server open for as long as its session
// lasts, and most of them only ever wait. So nothing here may import
// net/http, crypto or a package of magpie's that does: how a message is
// sent, its key and the random bytes are given to it (With).
package mcprelay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

// SessionHeader names the session a server answered initialize with.
const SessionHeader = "Mcp-Session-Id"

// Ask sends body to url with POST and the header's fields. An error is
// worded as net/http's client words it: an agent shows it to its user.
type Ask func(ctx context.Context, url string, header map[string]string, body []byte) (*Reply, error)

// Reply is a server's answer, its Body read as it comes and closed by who
// asked.
type Reply struct {
	Status  int
	Length  int64  // Body's, 0 or less when the server doesn't say
	Type    string // Content-Type
	Session string // Mcp-Session-Id
	Body    io.ReadCloser
}

// Events says that r is a stream of events.
func (r *Reply) Events() bool {
	return strings.HasPrefix(strings.ToLower(r.Type), "text/event-stream")
}

type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Relay passes each line of in to s, and ends once in has and every call
// is answered.
func Relay(in io.Reader, s *Bridge) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), max(s.Most, 16<<20))
	var wg sync.WaitGroup
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		body := append([]byte(nil), line...)
		if s.Fix != nil {
			body = s.Fix(body)
		}
		if (s.Stream || s.Cancel) && m.Method == "notifications/cancelled" {
			s.cancelNotification(m.Params)
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		untrack := func() {}
		if (s.Stream || s.Cancel) && len(m.ID) > 0 {
			untrack = s.track(m.ID, cancel)
		}
		wg.Add(1)
		// calls run side by side, as an agent may send the next before the
		// last is answered (a ping during a long wait)
		go func() {
			defer wg.Done()
			defer untrack()
			defer cancel()
			// a fault in one call answers that call, and ends neither the
			// relay nor the app it may run in (Serve)
			defer func() {
				if p := recover(); p != nil && len(m.ID) > 0 {
					s.fail(m.ID, fmt.Sprintf("magpie: %v", p))
				}
			}()
			s.pass(ctx, m, body)
		}()
	}
	wg.Wait()
	return sc.Err()
}

// Bridge passes one stdio session's messages to the server at Path of
// Base, Title naming it when it can't be reached; a Session "" sends no
// session header. Most is the longest line it reads (16 MiB when 0), and
// Fix, when set, makes each message what the server is sent; Header, when
// set, adds to each request's fields. Stream, when set, asks for
// Streamable HTTP SSE responses and writes each event (such as
// notifications/progress) to Out as it arrives, cancelling in-flight
// calls on notifications/cancelled; Cancel does only the cancelling.
// KeepSession, when set, sends on every request the Mcp-Session-Id the
// server answered initialize with, and Initialized, when set, is told it
// once initialize is answered. Key is the key Base is sent, asked for each
// request, and Ask sends one.
type Bridge struct {
	Base, Path, Title, Session string
	Stream, Cancel             bool
	KeepSession                bool
	Initialized                func(sid string)
	Key                        func(base string) string
	Ask                        Ask
	Out                        io.Writer
	Most                       int
	Fix                        func([]byte) []byte
	Header                     func(set func(name, value string))

	sidMu    sync.Mutex
	sid      string
	mu       sync.Mutex
	cancelMu sync.Mutex
	cancels  map[string]context.CancelFunc
}

func (s *Bridge) track(id json.RawMessage, cancel context.CancelFunc) func() {
	key := string(bytes.TrimSpace(id))
	if key == "" || key == "null" {
		return func() {}
	}
	s.cancelMu.Lock()
	if s.cancels == nil {
		s.cancels = map[string]context.CancelFunc{}
	}
	s.cancels[key] = cancel
	s.cancelMu.Unlock()
	return func() {
		s.cancelMu.Lock()
		delete(s.cancels, key)
		s.cancelMu.Unlock()
	}
}

func (s *Bridge) cancelNotification(params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	key := string(bytes.TrimSpace(p.RequestID))
	if key == "" {
		return
	}
	s.cancelMu.Lock()
	cancel := s.cancels[key]
	s.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// mcpSession is the session the server gave, given is set when it is
// the first one.
func (s *Bridge) mcpSession(given string) string {
	s.sidMu.Lock()
	defer s.sidMu.Unlock()
	if s.sid == "" {
		s.sid = strings.TrimSpace(given)
	}
	return s.sid
}

func (s *Bridge) write(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Out.Write(append(bytes.TrimSpace(b), '\n'))
}

func (s *Bridge) fail(id json.RawMessage, msg string) {
	if len(id) == 0 {
		return
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32603, "message": msg}})
	s.write(b)
}

// ReadSSE writes each event of body to s.Out, until it ends.
func (s *Bridge) ReadSSE(body io.Reader) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64<<10), max(s.Most, 16<<20))
	var data bytes.Buffer
	flush := func() {
		if data.Len() == 0 {
			return
		}
		if b := bytes.TrimSpace(data.Bytes()); len(b) > 0 {
			s.write(b)
		}
		data.Reset()
	}
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if v, ok := strings.CutPrefix(line, "data:"); ok {
			v = strings.TrimPrefix(v, " ")
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(v)
		}
	}
	flush()
}

func (s *Bridge) pass(ctx context.Context, m message, body []byte) {
	h := map[string]string{"Content-Type": "application/json", "Accept": "application/json"}
	if s.Stream {
		h["Accept"] = "application/json, text/event-stream"
	}
	// A non-loopback MAGPIE_ADDR requires the LAN sharing key, just like an
	// agent wired to that address. The built-in token is accepted only on
	// loopback and made every stdio MCP call fail with 401 otherwise. Only
	// this computer's own gateway gets the key: MAGPIE_GATEWAY naming
	// another computer is never handed it, only the key given for that one
	// in MAGPIE_REMOTE_KEY (agent.ClientKeyAt)
	h["Authorization"] = "Bearer " + s.Key(s.Base)
	if s.Session != "" {
		h[BrowserSessionHeader] = CallerSession(body, s.Session)
	}
	if s.Header != nil {
		s.Header(func(name, value string) { h[name] = value })
	}
	if s.KeepSession {
		if sid := s.mcpSession(""); sid != "" {
			h[SessionHeader] = sid
		}
	}
	resp, err := s.Ask(ctx, s.Base+s.Path, h, body)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		s.fail(m.ID, "magpie isn't running, so "+s.Title+" can't be reached: start magpie ("+err.Error()+")")
		return
	}
	defer resp.Body.Close()
	if s.KeepSession && m.Method == "initialize" && resp.Status == 200 {
		if sid := s.mcpSession(resp.Session); sid != "" && s.Initialized != nil {
			s.Initialized(sid)
		}
	}
	if resp.Status == 200 && s.Stream && resp.Events() {
		s.ReadSSE(resp.Body)
		return
	}
	b := readReply(resp)
	if len(m.ID) == 0 || resp.Status == 202 {
		return
	}
	if resp.Status != 200 {
		s.fail(m.ID, fmt.Sprintf("magpie answered %d: %s", resp.Status, strings.TrimSpace(string(b))))
		return
	}
	s.write(b)
}

// replyMost is the most of an answer that is passed on.
const replyMost = 128 << 20

// readReply is resp's body as far as it came, read into a buffer of its
// length when the gateway says it: an answer with a picture in it is
// megabytes, and a buffer grown to that is written over several times.
func readReply(resp *Reply) []byte {
	in := io.LimitReader(resp.Body, replyMost)
	if resp.Length <= 0 || resp.Length > replyMost {
		b, _ := io.ReadAll(in)
		return b
	}
	b := make([]byte, resp.Length)
	n, _ := io.ReadFull(in, b)
	return b[:n]
}
