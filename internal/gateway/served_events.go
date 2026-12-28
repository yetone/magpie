package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/usage"
)

// The model a stream event names (servedInEvent) is read by Codex as its
// reply's openai-model header is: on every event of the turn, from the
// response's headers, else the event's own (codex-rs ResponsesStreamEvent
// response_model). The ChatGPT backend's socket names it so in its
// response.metadata frame, which goes on to Codex as an event of the
// stream. servedOnlyMoved kept magpie's own move off the reply's headers
// only, so a turn magpie put on another model (a subagent on its lead's
// model) still told Codex, in that event, it was moved, and Codex told
// its user the account was flagged. The events of such a turn now lose
// a served-model member that names the model magpie sent; one naming a
// model the backend moved the turn to, or the one Codex asked for, goes
// as it came. A turn magpie sent as asked is passed byte for byte.

// codexEventsOnlyMoved has res's stream, the reply to a Codex turn asked
// on model asked and sent on model sent, say only the backend's moves in
// its events: res as it was when magpie sent the model asked.
func codexEventsOnlyMoved(res *http.Response, asked, sent string) {
	if res == nil || res.Body == nil || res.StatusCode >= 300 || asked == "" || sent == "" || strings.EqualFold(asked, sent) {
		return
	}
	res.Body = &servedEventsFilter{ReadCloser: res.Body, br: bufio.NewReaderSize(res.Body, 32<<10), asked: asked, sent: sent}
}

// codexEventsOnlyMovedFor is codexEventsOnlyMoved for a reply forward got
// from the ChatGPT backend to the turn of ctx, of an agent's request whose
// headers are in: Codex's own only.
func codexEventsOnlyMovedFor(ctx context.Context, sent string, in http.Header, res *http.Response) {
	if in == nil || !fromCodex(in) || res == nil || res.Request == nil || !atChatGPT(res.Request.URL) {
		return
	}
	codexEventsOnlyMoved(res, codexAskedOf(ctx), sent)
}

// servedEventsFilter is a stream whose data lines lose the served-model
// members that name the model sent and not the one asked (eventOnlyMoved).
type servedEventsFilter struct {
	io.ReadCloser
	br          *bufio.Reader
	asked, sent string
	out         []byte
	err         error
}

func (f *servedEventsFilter) Read(p []byte) (int, error) {
	for len(f.out) == 0 {
		if f.err != nil {
			return 0, f.err
		}
		line, err := f.read()
		f.err = err
		f.out = f.line(line)
	}
	n := copy(p, f.out)
	f.out = f.out[n:]
	return n, nil
}

// read is the stream's next line, none longer than magpie holds.
func (f *servedEventsFilter) read() ([]byte, error) {
	var line []byte
	for {
		part, err := f.br.ReadSlice('\n')
		line = append(line, part...)
		if err != bufio.ErrBufferFull {
			return line, err
		}
		if len(line) > eventMost {
			return nil, errEventTooLong
		}
	}
}

// line is one line of the stream as it goes on.
func (f *servedEventsFilter) line(b []byte) []byte {
	rest, ok := bytes.CutPrefix(b, []byte("data:"))
	if !ok || !bytes.Contains(bytes.ToLower(rest), []byte("openai-model")) {
		return b
	}
	end := len(rest)
	for end > 0 && (rest[end-1] == '\n' || rest[end-1] == '\r') {
		end--
	}
	data := bytes.TrimLeft(rest[:end], " ")
	nd, changed := eventOnlyMoved(data, f.asked, f.sent)
	if !changed {
		return b
	}
	out := make([]byte, 0, len(b))
	out = append(out, "data: "...)
	out = append(out, nd...)
	return append(out, rest[end:]...)
}

// eventOnlyMoved is a stream event's data without the served-model
// members, in its response's headers and its own, that name the model
// sent where Codex asked for another, and whether any went.
func eventOnlyMoved(data []byte, asked, sent string) ([]byte, bool) {
	var ev map[string]json.RawMessage
	if json.Unmarshal(data, &ev) != nil {
		return data, false
	}
	changed := false
	if h, ok := ev["headers"]; ok {
		if nh, c := headersOnlyMoved(h, asked, sent); c {
			ev["headers"], changed = nh, true
		}
	}
	if r, ok := ev["response"]; ok {
		var resp map[string]json.RawMessage
		if json.Unmarshal(r, &resp) == nil {
			if h, ok := resp["headers"]; ok {
				if nh, c := headersOnlyMoved(h, asked, sent); c {
					resp["headers"] = nh
					if b, err := json.Marshal(resp); err == nil {
						ev["response"], changed = b, true
					}
				}
			}
		}
	}
	if !changed {
		return data, false
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return data, false
	}
	return b, true
}

// headersOnlyMoved is an event's headers object without its served-model
// members that name the model sent, when that isn't the one asked.
func headersOnlyMoved(raw json.RawMessage, asked, sent string) (json.RawMessage, bool) {
	var h map[string]json.RawMessage
	if json.Unmarshal(raw, &h) != nil {
		return raw, false
	}
	changed := false
	for k, v := range h {
		if !strings.EqualFold(k, "openai-model") && !strings.EqualFold(k, "x-openai-model") {
			continue
		}
		var m string
		if json.Unmarshal(v, &m) != nil {
			continue
		}
		m = strings.TrimSpace(m)
		if m == "" || usage.Swapped(sent, m) || strings.EqualFold(m, asked) {
			continue // the backend's own move, or the model asked
		}
		delete(h, k)
		changed = true
	}
	if !changed {
		return raw, false
	}
	b, err := json.Marshal(h)
	if err != nil {
		return raw, false
	}
	return b, true
}
