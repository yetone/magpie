package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Codex's voice chat, the half of it that comes to magpie (xiax0603 on X,
// #4417). A voice call is WebRTC audio between the Codex app and OpenAI,
// set up on the ChatGPT backend with the app's own ChatGPT sign-in, which
// magpie has no part in. Codex then joins the call over a WebSocket, by
// the call's id, to hear what is handed to it and say what it did
// (openai/codex codex-rs/core/src/realtime_conversation.rs, the sideband):
//
//	GET <base>/live/<call id>                 the protocol it calls V3
//	GET <base>/realtime?intent=…&call_id=<id> V1
//
// <base> is api.openai.com/v1 whatever the model provider's address is,
// and the credentials are the model provider's. With magpie as Codex's
// provider those are magpie's key, which OpenAI doesn't know: it answered
// 404 and the voice chat ended with "realtime websocket handshake
// failed". So magpie sets Codex's experimental_realtime_ws_base_url, the
// setting Codex has for a gateway, to its own /v1 (internal/agent,
// codexVoiceSync), and joins the call here with the sign-in that made it:
// Codex's own, as codexOwnOffMagpie signs a turn.
//
// A call's id is what lets its holder listen in on it, so it is taken off
// the address before anything can log or record it (takeVoiceCall), and
// out of whatever is said of a call that failed.

// voiceLivePath is V3's address, the call's id after it.
const voiceLivePath = "/v1/live"

// voiceCallID says id reads as a call's: rtc_…, or a UUID.
func voiceCallID(id string) bool {
	for i := range len(id) {
		switch c := id[i]; {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return id != "" && len(id) <= 256
}

// voiceCallCtx holds the voice call a request's address named
// (takeVoiceCall).
type voiceCallCtx struct{}

// takeVoiceCall is r without the id of the voice call its address names,
// which is kept for codexVoice: /v1/live/rtc_… is /v1/live, and
// /v1/realtime?call_id=rtc_… is /v1/realtime. What lanGuard takes off an
// address itself (a key, the agent's name) may still be in front of it.
func takeVoiceCall(r *http.Request) *http.Request {
	path := voiceUnprefixed(r.URL.Path)
	if id, ok := strings.CutPrefix(path, voiceLivePath+"/"); ok {
		r2 := r.Clone(context.WithValue(r.Context(), voiceCallCtx{}, id))
		r2.URL.Path = strings.TrimSuffix(r.URL.Path, "/"+id)
		r2.URL.RawPath = ""
		r2.RequestURI = r2.URL.RequestURI()
		return r2
	}
	if path != "/v1/realtime" && path != "/realtime" {
		return r
	}
	id, found := "", false
	var kept []string
	for _, kv := range strings.Split(r.URL.RawQuery, "&") {
		k, v, _ := strings.Cut(kv, "=")
		if name, err := url.QueryUnescape(k); err != nil || name != "call_id" {
			kept = append(kept, kv)
			continue
		}
		found = true
		if v, err := url.QueryUnescape(v); err == nil {
			id = v
		}
	}
	if !found {
		return r
	}
	r2 := r.Clone(context.WithValue(r.Context(), voiceCallCtx{}, id))
	r2.URL.RawQuery = strings.Join(kept, "&")
	r2.RequestURI = r2.URL.RequestURI()
	return r2
}

// voiceUnprefixed is path without the keys and the agent's name lanGuard
// takes off its front (takeLocalPathKey, takeWSLPathKey, takeAgentPath).
func voiceUnprefixed(path string) string {
	for {
		seg, rest, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/")
		switch {
		case !ok:
			return path
		case strings.HasPrefix(seg, localKeyPrefix), strings.HasPrefix(seg, wslKeyPrefix):
		case "/"+seg+"/" == AgentPath:
			if _, rest, ok = strings.Cut(rest, "/"); !ok {
				return path
			}
		default:
			return path
		}
		path = "/" + rest
	}
}

// voiceCallTaken takes the call's id off the address (takeVoiceCall) for a
// Handler with no lanGuard in front of it.
func voiceCallTaken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, takeVoiceCall(r)) })
}

// codexVoice serves GET /v1/live/<call id>, and /v1/realtime for a request
// that names a call: Codex joining a voice call it is having. The session
// is one of the Realtime API's to every guard (realtimeUpgrade), and is
// passed on frame by frame as those are.
func (s *Server) codexVoice(w http.ResponseWriter, r *http.Request) {
	if !wantsSocket(r) {
		w.Header().Set("Upgrade", "websocket")
		writeError(w, provider.Chat, http.StatusUpgradeRequired, "Codex joins a voice call over a WebSocket: open GET /v1/live/<call id> with Upgrade: websocket")
		return
	}
	s.realtimes.enter()
	defer s.realtimes.leave()
	start := time.Now()
	id, _ := r.Context().Value(voiceCallCtx{}).(string)
	who := callerOf(r)
	call := Call{Time: start, From: provider.Chat, To: provider.Chat, Agent: who.agent, Via: who.via, Model: "realtime", headers: headerLogOf(r.Context())}
	usage.Saw(agentOf(r))
	refuse := func(code int, msg string) {
		call.Status, call.Error, call.Millis = code, msg, time.Since(start).Milliseconds()
		writeError(w, provider.Chat, code, msg)
		s.record(call)
	}
	// turnAway is refuse before OpenAI is asked: magpie's own
	turnAway := func(code int, msg string) {
		call.refused = true
		refuse(code, msg)
	}
	// a page of another origin, as realtime turns it away
	if !sameOriginSocket(r) {
		turnAway(http.StatusForbidden, "magpie joins a voice call only for a client that isn't a web page, or a page at magpie's own address")
		return
	}
	if s.realtimes.ending() {
		turnAway(http.StatusServiceUnavailable, "magpie is restarting")
		return
	}
	if !voiceCallID(id) {
		turnAway(http.StatusBadRequest, "name the voice call to join: /v1/live/<call id>, the id OpenAI gave the call when it was set up")
		return
	}
	if code, why := voiceRefused(r); code != 0 {
		turnAway(code, why)
		return
	}
	h := http.Header{}
	copyHeaders(h, r.Header)
	orcaAsTUI(h) // Orca's Codex as the Codex TUI, when the user asked for it
	for k := range h {
		// the handshake with magpie, which isn't the one with OpenAI
		if strings.HasPrefix(k, "Sec-Websocket-") || k == "Origin" {
			delete(h, k)
		}
	}
	// magpie's key and the header that names magpie Codex's provider are
	// magpie's own, never sent on to OpenAI
	for _, k := range []string{"X-Api-Key", "X-Goog-Api-Key", "X-Openai-Actor-Authorization"} {
		h.Del(k)
	}
	if !ownOpenAISignIn(r.Header.Get("Authorization")) {
		tok, acct, err := codexSignInToken()
		if err == nil && tok == "" {
			err = errors.New("Codex is signed out")
		}
		if err != nil {
			turnAway(http.StatusUnauthorized, "magpie can't join Codex's voice call on Codex's own ChatGPT sign-in, which made the call: "+err.Error())
			return
		}
		h.Set("Authorization", "Bearer "+tok)
		h.Del("Chatgpt-Account-Id")
		if acct != "" {
			h.Set("Chatgpt-Account-Id", acct)
		}
	}
	call.Provider, _ = codexServed(provider.CodexBase, h, nil)

	mask, err := realtimeMaskFor(r, codexRouteUnmasked(nil))
	if err != nil {
		refuse(maskStatus(err), err.Error())
		return
	}
	// said without the call's id, nor the sign-in it was asked with
	told := strings.NewReplacer(id, "<call id>", strings.TrimPrefix(h.Get("Authorization"), "Bearer "), "<sign-in>")

	// the session lives past the handshake: its context ends when the
	// handler returns
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	up, code, err := s.dialVoice(provider.ViaSignedIn(ctx, "codex"), voiceURL(r, id), h, realtimeSubprotocols(r.Header))
	if err != nil {
		// as OpenAI said it, for Codex to act on: it asks again on a 404,
		// for a call not there yet. No account is rested for it
		code, err = agentLeft(r, code, errors.New(told.Replace(err.Error())))
		refuse(code, err.Error())
		return
	}
	defer up.CloseNow()
	up.SetReadLimit(realtimeReadLimit)
	sess := &realtimeSession{to: call.Provider, host: provider.HostOf(codexAPIBase), mask: mask}
	if !keyLevels(r.Context()).Open() {
		sess.levels = func(b []byte) []byte {
			return s.realtimeWithinKeyLevels(r.Context(), b, provider.Provider{ID: "codex"}, "")
		}
	}
	status, why := s.relayRealtime(ctx, w, r, up, sess)
	if status == 0 {
		return
	}
	call.Status, call.Millis = status, time.Since(start).Milliseconds()
	call.Error = told.Replace(cmpOr(why, sess.lastErr))
	s.record(call)
}

// voiceRefused is why r may not join a voice call, 0 when it may. The call
// is joined on the ChatGPT account Codex is signed in to on this computer,
// around routing, so it is for this computer's Codex alone and for no key
// that a limit or a list holds, as codexOwnOffMagpie has it; a key's limit
// too, since OpenAI doesn't say here what a voice call used.
func voiceRefused(r *http.Request) (int, string) {
	if !local(r) {
		return http.StatusForbidden, "a voice call is joined with the ChatGPT sign-in Codex has on the computer magpie runs on, so only Codex on that computer may ask magpie to join one"
	}
	if !fromCodex(r.Header) && agentOf(r) != "codex" {
		return http.StatusForbidden, "magpie joins a voice call for Codex only, on Codex's own ChatGPT sign-in. For a realtime model, open GET /v1/realtime?model=<provider>/<model>"
	}
	who, held := keyHolds(r)
	if who.Bars("codex") {
		return http.StatusForbidden, "ChatGPT is kept to other agents (the provider's settings in magpie, Advanced, Allowed agents), and a voice call goes on Codex's own ChatGPT sign-in"
	}
	if held || accountHoldsOn(r, "codex") {
		return http.StatusForbidden, "the gateway key " + quoteName(who.KeyName) + " is held to some models or accounts, and a voice call goes on Codex's own ChatGPT sign-in, outside them"
	}
	if who.Limited() {
		return http.StatusForbidden, "the gateway key " + quoteName(who.KeyName) + " has a limit, and OpenAI doesn't tell magpie what a voice call used, so it can't be counted in it"
	}
	return 0, ""
}

// ownOpenAISignIn says auth, a request's Authorization, is a sign-in or a
// key of OpenAI's that Codex sent of its own (a thread begun on Codex's
// built-in provider), which goes on as it came. A key of magpie's, one no
// longer on included, never does.
func ownOpenAISignIn(auth string) bool {
	scheme, token, _ := strings.Cut(strings.TrimSpace(auth), " ")
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	if !strings.EqualFold(scheme, "Bearer") {
		return true // Codex's agent identity; magpie's keys are bearers
	}
	if access.Named(token) || access.Default(token) {
		return false
	}
	// an API key, a personal access token, or a ChatGPT sign-in's, a JWT
	return strings.HasPrefix(token, "sk-") || strings.HasPrefix(token, "at-") || strings.HasPrefix(token, "eyJ") && strings.Count(token, ".") == 2
}

// voiceURL is where OpenAI has the call r joins, on the path r came by,
// with what else r's query says less a key of magpie's (callerKeys).
func voiceURL(r *http.Request, id string) string {
	base := strings.TrimRight(codexAPIBase, "/")
	q := r.URL.Query()
	q.Del("key")
	if r.URL.Path == voiceLivePath {
		base += "/live/" + id
	} else {
		base += "/realtime"
		q.Set("call_id", id)
	}
	if e := q.Encode(); e != "" {
		base += "?" + e
	}
	return base
}

// dialVoice joins the call at u with h as it is. The connection lives as
// long as ctx; the handshake has realtimeDial. A refusal's code is
// OpenAI's.
func (s *Server) dialVoice(ctx context.Context, u string, h http.Header, subprotocols []string) (*websocket.Conn, int, error) {
	dctx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(realtimeDial, cancel)
	conn, res, err := websocket.Dial(dctx, u, &websocket.DialOptions{
		HTTPClient:   &http.Client{Transport: s.client.Transport, CheckRedirect: provider.KeepsCredentials},
		HTTPHeader:   h,
		Subprotocols: subprotocols,
	})
	inTime := timer.Stop()
	if err == nil {
		// the connection is the session's: cancel ends it with ctx
		context.AfterFunc(ctx, cancel)
		return conn, http.StatusSwitchingProtocols, nil
	}
	cancel()
	host := provider.HostOf(u)
	switch {
	case res != nil && res.StatusCode >= 300:
		var b []byte
		if res.Body != nil {
			b, _ = io.ReadAll(io.LimitReader(res.Body, 64<<10))
			res.Body.Close()
		}
		return nil, res.StatusCode, fmt.Errorf("%s: %d %s%s", host, res.StatusCode, http.StatusText(res.StatusCode), vendorSaid(vendorMessage(bytes.TrimSpace(b))))
	case !inTime && ctx.Err() == nil:
		return nil, http.StatusGatewayTimeout, fmt.Errorf("%s didn't open the session in %s", host, realtimeDial)
	}
	return nil, http.StatusBadGateway, fmt.Errorf("%s: %v", host, err)
}
