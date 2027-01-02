package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// gatewayResponse observes the bytes delivered to the client without changing
// them. The caller runs done after middleware has finished writing its reply.
func gatewayResponse(w http.ResponseWriter, r *http.Request, proto provider.Protocol, body []byte, run *plugin.GatewayRun) (http.ResponseWriter, func()) {
	capture := &conversationWriter{captureResponseWriter: &captureResponseWriter{
		ResponseWriter: w, full: &spool{limit: conversationBodyMax, pattern: "magpie-hook-*"},
	}}
	// asked while the request is served: once it is answered nothing is known
	// of its body, and all of it was checked again for this one field
	stream := streamOf(body)
	if run != nil && run.Forgets {
		body = nil
	}
	return capture, func() {
		defer capture.full.discard()
		if stream {
			_ = http.NewResponseController(w).Flush()
		}
		output, size, err := capture.full.open()
		// a client that hangs up once it has the whole reply (Codex, on
		// response.completed) still got it: gatewayReply judges the bytes
		if err != nil || capture.full.cut() || capture.status >= 400 {
			run.Finish(r.Context(), nil, false, body)
			return
		}
		reply, err := spooledReply(proto, output, size)
		capture.full.discard()
		var response obj
		json.Unmarshal(reply, &response)
		success := err == nil && (len(response["error"]) == 0 || string(response["error"]) == "null") && str(response, "status") != "failed" && str(response, "status") != "incomplete"
		run.Finish(r.Context(), reply, success, body)
	}
}

// lastItemOnly is a request with only the last item of its conversation and
// the rest of it as it came: what request hooks that read no more of it are
// sent. nil when body is no JSON object.
func lastItemOnly(body []byte) []byte {
	raw, members, ok := topMembers(body)
	if !ok {
		return nil
	}
	var parts [][]byte
	at := 0
	for _, m := range members {
		if !talkKey(raw[m.k0:m.k1]) || raw[m.v0] != '[' {
			continue
		}
		list := raw[m.v0:m.v1]
		var last []byte
		keep := func(el []byte) bool {
			last = el
			return true
		}
		if ends, ok := talkEndsOf(list); ok && ends.len() > 0 {
			ends.each(list, ends.len()-1, keep)
		} else {
			eachElement(list, keep)
		}
		parts = append(parts, raw[at:m.v0+1], last)
		at = m.v1 - 1
	}
	if parts == nil {
		return raw
	}
	return slices.Concat(append(parts, raw[at:])...)
}

// spooledReply is gatewayReply of a reply kept in a spool. A stream is read a
// piece at a time where it lies: it was read back whole first, a copy of the
// reply for the reading alone. A body that may be one JSON value is read
// whole, as is one too short to say.
func spooledReply(proto provider.Protocol, kept io.Reader, size int64) (json.RawMessage, error) {
	if kept == nil {
		return gatewayReply(proto, nil)
	}
	head := make([]byte, min(size, 512))
	if _, err := io.ReadFull(kept, head); err != nil {
		return nil, err
	}
	if size > int64(len(head)) && startsStream(head) {
		return streamedReply(proto, io.MultiReader(bytes.NewReader(head), kept))
	}
	body := head
	if size > int64(len(head)) {
		body = make([]byte, size)
		if _, err := io.ReadFull(kept, body[copy(body, head):]); err != nil {
			return nil, err
		}
	}
	return gatewayReply(proto, body)
}

// startsStream is whether a body begins with a line of an event stream (a
// field or a comment), which no JSON value begins with.
func startsStream(head []byte) bool {
	head = bytes.TrimLeft(head, " \t\r\n")
	for _, field := range [...]string{":", "event:", "data:", "id:", "retry:"} {
		if hasPrefix(head, field) {
			return true
		}
	}
	return false
}

// gatewayReply is the reply the client got as one whole reply in its API: a
// whole body as it is, and a stream as streamedReply reads it.
func gatewayReply(proto provider.Protocol, body []byte) (json.RawMessage, error) {
	body = bytes.TrimSpace(body)
	if json.Valid(body) {
		var object obj
		if err := json.Unmarshal(body, &object); err != nil || object == nil {
			return nil, errors.New("invalid model reply")
		}
		return bytes.Clone(body), nil
	}
	return streamedReply(proto, bytes.NewReader(body))
}

// streamedReply is a stream read through the protocol's decoder into the
// reply the gateway would have rendered. A Responses stream's completed
// response is the reply itself. A stream that never ended is an error.
func streamedReply(proto provider.Protocol, body io.Reader) (json.RawMessage, error) {
	var c collector
	var completed json.RawMessage
	decode := decoder(proto)
	var pieces *responsesDecoder // a Responses reply's decoder, given its pieces as read
	if proto == provider.Responses {
		pieces = &responsesDecoder{}
		decode = pieces.decode
	}
	ended := false
	add := func(e Event) {
		if e.Kind == KStop {
			ended = true
		}
		c.add(e)
	}
	err := readSSEViews(body, func(_ string, line []byte) error {
		if pieces != nil {
			if p, ok := pieceOf(bytesStr(line)); ok {
				p.delta = strings.Clone(p.delta) // line is the reader's own
				return pieces.decodePiece(p, bytesStr(line), add)
			}
		}
		data := string(line)
		if data == "[DONE]" {
			ended = true
			return nil
		}
		if !jsonCheck(line) {
			return errors.New("invalid model stream")
		}
		// one event of a reply is its completed response: the rest say so
		// without being decoded for it, a second time each
		if proto == provider.Responses && maySay(data, "response.completed") {
			var e struct {
				Type     string          `json:"type"`
				Response json.RawMessage `json:"response"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == "response.completed" && len(e.Response) > 0 {
				completed = e.Response
			}
		}
		return decode(data, add)
	}, nil)
	if err != nil {
		return nil, err
	}
	if !ended {
		return nil, errors.New("incomplete model stream")
	}
	if c.err != "" {
		return nil, errors.New(c.err)
	}
	if completed != nil {
		return completed, nil
	}
	res := c.finish()
	return render(proto, res, &Request{Model: res.Model}), nil
}

// maySay is whether a string of the JSON data may be word, which holds
// nothing JSON escapes but as \u: false only when none is.
func maySay(data, word string) bool {
	return strings.Contains(data, word) || strings.Contains(data, `\u`)
}
