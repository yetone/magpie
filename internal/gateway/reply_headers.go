package gateway

// The vendor's reply headers passed on to the agent (#4145): its request
// id by default, and whatever else the provider lists (ReplyHeaders).
//
// Every request that may become the agent's reply goes out through
// forward (each API, translated or not, a plugin's fetch), retrieveAs
// (embeddings, audio) or sendWith (images, video), and says what it heard
// to the try that asked (heardReply). A try's writer keeps it until its status:
// the holdWriter of a candidate's try, so a try that fails and is let go
// takes its vendor's headers with it, and the agent has those of the
// reply it is given alone. An image or video reply takes the headers of
// the member that answered before it is written; OpenAI's video content
// passes its own reply's straight.

import (
	"context"
	"net/http"
	"slices"
	"sync"

	"github.com/yetone/magpie/internal/provider"
)

type replySinkKey struct{}

// replySink is where a try's vendor replies' passed headers go: the
// provider the try is of, and what takes them.
type replySink struct {
	id  string
	put func(http.Header)
}

// withReplySink is ctx whose requests to the provider id say the headers
// their reply passes on to put, the last reply's in place of those before.
func withReplySink(ctx context.Context, id string, put func(http.Header)) context.Context {
	return context.WithValue(ctx, replySinkKey{}, replySink{id: id, put: put})
}

// heardReply tells the try of ctx the headers res passes on, when res is
// its provider's reply: none for a request the try makes elsewhere. No
// reply at all (a media key about to be asked, or one that got none)
// clears what an earlier one said.
func heardReply(ctx context.Context, p provider.Provider, res *http.Response) {
	heardReplyFor(ctx, p, "", nil, res)
}

// codexBackendReplyHeaders are the ChatGPT backend's reply headers Codex
// 0.179 reads besides the model, the request id and those magpie says of
// its own (the turn state, the account's windows, the model list's tag):
// x-reasoning-included, by its presence, says the usage counts the
// reasoning already, which Codex's context use and auto-compaction go by
// (codex-api sse/responses.rs, ServerReasoningIncluded); the safety
// buffering pair says the turn may be held back for a safety check and
// which faster model Codex may offer meanwhile (safety_buffering.rs).
// A turn on one of magpie's ChatGPT accounts dropped them, where Codex's
// own sign-in passed them (Mashiro77777777 and Archivemylife on X).
var codexBackendReplyHeaders = [...]string{
	"X-Reasoning-Included",
	"X-Codex-Safety-Buffering-Enabled",
	"X-Codex-Safety-Buffering-Faster-Model",
}

// heardReplyFor is heardReply for a request on model sent, of an agent's
// request whose headers are in: a Codex turn on one of magpie's ChatGPT
// accounts is told the model the backend moved it to, as Codex's own
// sign-in tells it (backendMovedTo), and the rest of what Codex reads off
// the backend's reply (codexBackendReplyHeaders).
func heardReplyFor(ctx context.Context, p provider.Provider, sent string, in http.Header, res *http.Response) {
	if res != nil {
		// a Remote magpie's member and route there, for the try's row
		heardThere(ctx, p, res.Header)
	}
	s, ok := ctx.Value(replySinkKey{}).(replySink)
	if !ok || s.id != p.ID {
		return
	}
	if res == nil {
		s.put(nil)
		return
	}
	passed := p.PassedReplyHeaders(res.Header)
	if own, _ := ctx.Value(codexCatalogReply{}).(bool); own {
		// The Codex route's tag is magpie's model list's, not the vendor's.
		passed.Del("X-Models-Etag")
	}
	if in != nil && fromCodex(in) && res.Request != nil && atChatGPT(res.Request.URL) {
		if m := backendMovedTo(sent, res.Header); m != "" {
			if passed == nil {
				passed = http.Header{}
			}
			passed.Set(servedModelHeaders[0], m)
		}
		// what else Codex reads off the backend's reply, as its own
		// sign-in passes it (codexBackendReplyHeaders)
		for _, k := range codexBackendReplyHeaders {
			if vs := res.Header.Values(k); len(vs) > 0 {
				if passed == nil {
					passed = http.Header{}
				}
				passed[http.CanonicalHeaderKey(k)] = slices.Clone(vs)
			}
		}
	}
	s.put(tierThere(p, res.Header, passed))
}

// passReplyHeaders puts what the vendor's reply res passes on into dst,
// for a reply written straight to the agent.
func passReplyHeaders(dst http.Header, p provider.Provider, res *http.Response) {
	if res == nil {
		return
	}
	for k, vs := range p.PassedReplyHeaders(res.Header) {
		dst[k] = vs
	}
}

// heardUpstream sets the headers the vendor's reply passes on, in place of
// those of an earlier reply of the same try (an ask again after a refused
// beta or shape). Once the try has its status they are what it is: a
// reply asked for after it (a cut reply's continuation) changes nothing.
func (h *holdWriter) heardUpstream(got http.Header) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.status != 0 {
		return
	}
	for _, k := range h.upstreamKeys {
		h.header.Del(k)
	}
	h.upstreamKeys = h.upstreamKeys[:0]
	for k, vs := range got {
		h.header[k] = slices.Clone(vs)
		h.upstreamKeys = append(h.upstreamKeys, k)
	}
}

// heardHeaders keeps the last reply's passed headers, for a try that
// writes the agent's reply itself.
type heardHeaders struct {
	mu sync.Mutex // an image request may draw several pictures at once
	h  http.Header
}

func (s *heardHeaders) put(h http.Header) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h = h
}

// into puts them into dst.
func (s *heardHeaders) into(dst http.Header) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, vs := range s.h {
		dst[k] = vs
	}
}
