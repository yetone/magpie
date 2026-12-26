package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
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
	return capture, func() {
		defer capture.full.discard()
		if stream {
			_ = http.NewResponseController(w).Flush()
		}
		output, err := capture.full.read()
		// a client that hangs up once it has the whole reply (Codex, on
		// response.completed) still got it: gatewayReply judges the bytes
		if err != nil || capture.full.cut() || capture.status >= 400 {
			run.Finish(r.Context(), nil, false, body)
			return
		}
		reply, err := gatewayReply(proto, output)
		var response obj
		json.Unmarshal(reply, &response)
		success := err == nil && (len(response["error"]) == 0 || string(response["error"]) == "null") && str(response, "status") != "failed" && str(response, "status") != "incomplete"
		run.Finish(r.Context(), reply, success, body)
	}
}

// gatewayReply is the reply the client got as one whole reply in its API: a
// whole body as it is, and a stream read through the protocol's decoder into
// the reply the gateway would have rendered. A Responses stream's completed
// response is the reply itself. A stream that never ended is an error.
func gatewayReply(proto provider.Protocol, body []byte) (json.RawMessage, error) {
	body = bytes.TrimSpace(body)
	if json.Valid(body) {
		var object obj
		if err := json.Unmarshal(body, &object); err != nil || object == nil {
			return nil, errors.New("invalid model reply")
		}
		return bytes.Clone(body), nil
	}
	var c collector
	var completed json.RawMessage
	decode := decoder(proto)
	ended := false
	err := readSSE(bytes.NewReader(body), func(_ string, data string) error {
		if data == "[DONE]" {
			ended = true
			return nil
		}
		if !jsonCheck(eventBytes(data)) {
			return errors.New("invalid model stream")
		}
		// one event of a reply is its completed response: the rest say so
		// without being decoded for it, a second time each
		if proto == provider.Responses && maySay(data, "response.completed") {
			var e struct {
				Type     string          `json:"type"`
				Response json.RawMessage `json:"response"`
			}
			if json.Unmarshal([]byte(data), &e) == nil && e.Type == "response.completed" && len(e.Response) > 0 {
				completed = e.Response
			}
		}
		return decode(data, func(e Event) {
			if e.Kind == KStop {
				ended = true
			}
			c.add(e)
		})
	})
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
