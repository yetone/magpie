package gateway

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/yetone/magpie/internal/provider"
)

// A plugin's provider whose config hook sets passthrough on it
// (plugin.Provider.Passthrough) is sent the agent's request as the agent
// sent it. Jin's plugin forwards to a relay that checks what Claude Code
// sends, and turned magpie's request away: none of the agent's headers
// (x-app, x-stainless-*, the session), no ?beta=true, a body with its
// keys sorted, cache_control added, stream forced on and empty tools
// dropped. Such a plugin is given, on a request relayed in the agent's
// own API:
//   - the body's bytes as they came, the model alone named as the
//     plugin knows it (rewriteModel keeps every other byte);
//   - the path magpie sends the API at, with the agent's query;
//   - the agent's headers but its key, cookies, the connection's and
//     magpie's own (asSentHeader), and magpie's X-Magpie-* for the plugin
//     (who asked, the folder, the session), which its host never sends
//     on.
//
// The reply goes back as it came; only its usage is read. What changes
// the request on the user's say stays: a request that masking, a gateway
// hook, a middleware or magpie's held conversation (previous_response_id)
// changed goes as changed, the usual way. A request magpie itself makes
// (a title, a search, a classifier's question) is never one of these.

// agentRequest is the request as the agent sent it, kept for a plugin
// that wants it.
type agentRequest struct {
	proto provider.Protocol
	body  []byte
	// taken: serve took it for the agent's request; a request magpie
	// makes in that request's name finds it taken and goes without
	taken atomic.Bool
}

type agentRequestKey struct{}

// keepAsSent is body, the agent's request in from's API as it came, kept
// when a plugin's provider wants requests so; nil otherwise. The bytes are
// copied, as what reads the body after may change it where it lies.
func keepAsSent(from provider.Protocol, body []byte) *agentRequest {
	if !provider.AnyPluginPassesThrough() {
		return nil
	}
	return &agentRequest{proto: from, body: bytes.Clone(body)}
}

// withAsSent is r carrying a, the agent's request as it came.
func withAsSent(r *http.Request, a *agentRequest) *http.Request {
	if a == nil {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), agentRequestKey{}, a))
}

// dropAsSent is r without the agent's request: something the user asked
// for changed it, and it goes as changed.
func dropAsSent(r *http.Request) *http.Request {
	if r.Context().Value(agentRequestKey{}) == nil {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), agentRequestKey{}, (*agentRequest)(nil)))
}

// takeAsSent is serve's r: the agent's request kept for the first serve
// that takes it, and taken off a later one (magpie's own requests in its
// name).
func takeAsSent(r *http.Request) *http.Request {
	a, _ := r.Context().Value(agentRequestKey{}).(*agentRequest)
	if a == nil || a.taken.CompareAndSwap(false, true) {
		return r
	}
	return dropAsSent(r)
}

// asSentFor is the agent's request for p in proto, nil unless p is a
// plugin's that wants it and the request is relayed in the API it came in.
func asSentFor(ctx context.Context, p provider.Provider, proto provider.Protocol) *agentRequest {
	a, _ := ctx.Value(agentRequestKey{}).(*agentRequest)
	if a == nil || a.proto != proto || !p.PluginPassesThrough() {
		return nil
	}
	return a
}

type sendingAsSentKey struct{}

func sendingAsSent(ctx context.Context) bool {
	v, _ := ctx.Value(sendingAsSentKey{}).(bool)
	return v
}

// asSentHeader says whether the agent's header k goes to a plugin that
// wants the request as sent: every header but a key, a cookie, the
// connection's, a proxy's and magpie's own (provider.RequestHeaderPassable),
// with the agent's Accept and Content-Type, and never what says where the
// request came from on the network.
func asSentHeader(k string) bool {
	switch http.CanonicalHeaderKey(k) {
	case "Accept", "Content-Type":
		return true
	case "Forwarded", "Via", "X-Real-Ip", "Content-Length", "Content-Encoding":
		return false
	}
	if strings.HasPrefix(http.CanonicalHeaderKey(k), "X-Forwarded-") {
		return false
	}
	return provider.RequestHeaderPassable(k)
}

// asSentQuery is the agent's query as it came, without a key it named
// (Gemini's ?key=).
func asSentQuery(raw string) string {
	if raw == "" {
		return ""
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return ""
	}
	if !q.Has("key") {
		return raw
	}
	q.Del("key")
	return q.Encode()
}

// relayAsSent is passthrough for a plugin's provider that wants the
// agent's request as sent (a): sent so, and its reply written as it came.
// An error goes as passthrough's does, and one another member answers
// leaves the request to it (done false).
func (s *Server) relayAsSent(w http.ResponseWriter, r *http.Request, p provider.Provider, proto provider.Protocol, model string, a *agentRequest, u *Usage) (status int, msg string, done bool) {
	r = r.WithContext(provider.WithModel(r.Context(), p.ID, model))
	// as sent, but at a level the calling key may use (key_levels.go)
	asked := s.withinKeyLevels(r.Context(), proto, a.body, p, model)
	upstream := provider.UpstreamNameAsIn(wiresOf(r.Context()), p.ID, model, sentIDFor(r.Context(), p, model, sentEffortIf(p, model, proto, asked)))
	body := heldBody(r, p, proto, upstream, asked)
	if proto == provider.Anthropic && (keyHeldAt(r, p) != nil || advisorOff(r, p, body)) {
		// as sent, but for an advisor the key may not use, or one the user
		// turned off (advisor.go)
		body = advisorTools(r, body, p, upstream, wiresOf(r.Context()), advisorAllowed(r, p))
	}
	body = rewriteModel(body, upstream)
	r = r.WithContext(provider.WithSentName(r.Context(), p.ID, upstream))
	path := upstreamPath(p, proto, model, upstream)
	if q := asSentQuery(r.URL.RawQuery); q != "" {
		path += "?" + q
	}
	ctx := context.WithValue(r.Context(), sendingAsSentKey{}, true)
	res, err := s.forward(ctx, p, proto, model, path, body, r.Header)
	if err != nil {
		return writeForwardDone(w, proto, p, err)
	}
	defer res.Body.Close()
	u.RequestID = requestID(res.Header)
	if res.StatusCode >= 400 && p.PassesErrors() {
		status, msg := passError(w, p, proto, proto, res, u)
		return status, msg, true
	}
	if res.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		msg := explained(p, model, res, b)
		if s.noChannelElsewhere(p, model, proto, res.StatusCode, b) {
			s.markNoChannel(p.ID, model, proto)
			u.RequestID = ""
			return res.StatusCode, msg, false
		}
		if wrongEndpoint(res.StatusCode, b) {
			s.markUnfit(p.ID, model, proto)
			s.markAPI(p.ID, proto, res.StatusCode, b)
			if len(s.usable(p, model)) > 0 {
				u.RequestID = ""
				return res.StatusCode, msg, false
			}
			msg += wrongAPINote(p, model, res, b)
		}
		keepRetry(w.Header(), res.Header, b)
		u.ErrType = provider.ErrorType(b)
		return writeVendorErrorFrom(w, proto, proto, p, res, msg, b), msg, true
	}
	rd, sse := eventStream(res)
	h := w.Header()
	for _, k := range []string{"Content-Type", "Request-Id", "X-Request-Id"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	notAPage(h)
	if sse {
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
	}
	w.WriteHeader(res.StatusCode)
	f, _ := w.(http.Flusher)
	sniff := newSniffer(proto, res.Header.Get("Content-Type"))
	defer func() { u.add(sniff.usage()) }()
	// a message_start that counts no prompt tells the request's estimate
	// to a client that reads the prompt from it alone (start_usage.go)
	fill := startFillFor(r, proto, sse, body)
	buf := make([]byte, 32<<10)
	var rerr error
	for {
		n, err := rd.Read(buf)
		if n > 0 {
			sniff.write(buf[:n])
			out := buf[:n]
			if fill != nil {
				out = fill.write(out)
			}
			if _, werr := w.Write(out); werr != nil {
				return res.StatusCode, notTaken(p.Name, werr), true
			}
			if sse && f != nil {
				f.Flush()
			}
		}
		if err != nil {
			rerr = err
			break
		}
	}
	if !sse && rerr == errWholeTooLong {
		// half a JSON body is no reply, as relay has it
		msg := cutMidReply(p.Name, rerr)
		if hw := holdOf(w); hw != nil && hw.failWhole(proto, msg) {
			return http.StatusBadGateway, msg, true
		}
		return res.StatusCode, msg, true
	}
	if fill != nil {
		w.Write(fill.flush())
	}
	if sse && rerr != io.EOF && r.Context().Err() == nil {
		// the upstream died mid-reply: said in the stream, after what
		// came, rather than ended as if whole (#370)
		failed := cutMidReply(p.Name, rerr)
		tail := sniff.resp
		tail.model = model
		w.Write(append([]byte("\n\n"), streamFailureAt(proto, failed, tail)...))
		if f != nil {
			f.Flush()
		}
		return res.StatusCode, failed, true
	}
	return res.StatusCode, sniff.failed, true
}

// forwardAsSent is forwardOnce for a plugin's provider that wants the
// agent's request as sent: body and the agent's headers (asSentHeader) as
// they came, and magpie's for the plugin.
func (s *Server) forwardAsSent(ctx context.Context, p provider.Provider, to provider.Protocol, path string, body []byte, in http.Header) (*http.Response, error) {
	ctx = s.metered(p.Via(ctx), p, "")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Base(to)+path, nil)
	if err != nil {
		return nil, err
	}
	provider.SetBody(req, body)
	defer provider.LetGo(req)
	for k, vs := range in {
		if len(vs) > 0 && asSentHeader(k) {
			req.Header[http.CanonicalHeaderKey(k)] = slices.Clone(vs)
		}
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if ua := agentUA(ctx, in); ua != "" {
		// from another magpie, the agent's that magpie named
		req.Header.Set("User-Agent", ua)
	}
	req.Header.Set(provider.ConversationHeader, conversationID(in, body))
	tellPluginSession(ctx, req.Header, in, body)
	tellWorkPlace(ctx, req.Header, to, body)
	tellCaller(ctx, req.Header)
	if hasFallback(ctx) {
		req.Header.Set(provider.FallbackHeader, "1")
	}
	if err := p.Sign(ctx, req, to, body); err != nil {
		return nil, err
	}
	if why, ok := provider.RevokedSignIn(p.Account, req); ok {
		return revokedReply(req, why), nil
	}
	sentUp(ctx, len(body), len(body))
	said, letGo := saidBody(p, req, body)
	defer letGo()
	res, err := p.Do(s.client, said)
	return gotDown(ctx, res), err
}

// saidBody is req, to a plugin's provider, saying body is what it was made
// of: the plugin's fetch then takes body as it is once the request's body
// reads the same, rather than reading it into a copy of its own
// (provider/plugin_sent_body.go). Any other request goes as it is. The
// func lets go of body once the request was answered: its reply, which
// keeps the request's context, streams for minutes.
func saidBody(p provider.Provider, req *http.Request, body []byte) (*http.Request, func()) {
	if !p.IsPlugin() || req.Body == nil || req.ContentLength != int64(len(body)) {
		return req, func() {}
	}
	ctx, letGo := provider.WithSentBody(req.Context(), body)
	return req.WithContext(ctx), letGo
}
