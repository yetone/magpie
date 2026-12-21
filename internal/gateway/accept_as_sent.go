package gateway

// The agent's own Accept on a body magpie relays in the API it came in
// (#8954). forwardOnce writes magpie's Accept, "application/json,
// text/event-stream", for the replies it reads back itself: a translated
// body asks another API's reply than the agent's, and its Accept is
// magpie's to say. A relayed one asks the reply the agent asked, so its
// Accept is the agent's, as it would send it to the vendor itself. An
// Anthropic relay that tells the official Claude Code by its headers
// turned away a real, unmodified Claude Code (Accept: application/json)
// with 403 "Third-party apps are not allowed" through magpie, and served
// it directly.
//
// Not where magpie changes what the reply is: a Messages client's one
// body asked streamed (passthrough's wholeMessages, gathered) or a stream
// asked whole (forwardOnce's askedWhole) keep magpie's. Accept-Encoding is
// never the agent's: Go's transport asks gzip and decodes it, and every
// reader of a reply (usage, the stream's translation, the vendors'
// envelope fixes) reads it decoded.

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

type agentAcceptKey struct{}

// withAgentAccept is ctx for a request whose body goes on in the API the
// agent sent it in, asking the reply the agent asked.
func withAgentAccept(ctx context.Context) context.Context {
	return context.WithValue(ctx, agentAcceptKey{}, true)
}

// agentAccept puts the agent's Accept, from in, into h when ctx says the
// body is relayed as it came; it leaves magpie's when the agent sent none
// or only a wildcard (*/*), which Cloudflare in front of api.anthropic.com
// rejects at the edge with 429 (#10945).
func agentAccept(ctx context.Context, in, h http.Header) {
	if on, _ := ctx.Value(agentAcceptKey{}).(bool); !on {
		return
	}
	if vs := in.Values("Accept"); hasConcreteAccept(vs) {
		h["Accept"] = slices.Clone(vs)
	}
}

// hasConcreteAccept reports whether vs names at least one concrete media
// range rather than being empty or wildcard-only (e.g. "*/*" or "*/*;q=0.8").
func hasConcreteAccept(vs []string) bool {
	for _, v := range vs {
		for part := range strings.SplitSeq(v, ",") {
			media, _, _ := strings.Cut(part, ";")
			media = strings.TrimSpace(media)
			if media != "" && media != "*/*" && media != "*" {
				return true
			}
		}
	}
	return false
}
