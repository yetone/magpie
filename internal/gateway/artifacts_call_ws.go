package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// The voice of a page's call (`claude.use("call")`) over a WebSocket:
// GET /a/{ref}/_api/call/ws?t=<shellToken>&callId=<id>.
//
// The viewer's shell sends the microphone's PCM16 and plays what comes
// back; here its events are turned into those of the Realtime API (OpenAI,
// Qwen on DashScope, OpenRouter) or of Gemini Live. The session itself is
// opened at this gateway's own /v1/realtime (callUpstream), as any
// client's is, so one place decides which models are off, which account
// answers and what a key may use, masks what goes out, holds a provider to
// its limits and counts what is spent. Nothing here dials a provider.
//
// With no realtime model a call is "pipeline": speech to text, a model's
// turn, text to speech (artifacts_call.go).

const (
	callProtoOpenAIRealtime = "openai-realtime"
	callProtoGeminiLive     = "gemini-live"

	// one chunk of the microphone's audio, as base64: over ten seconds of it
	artifactCallAudioChunk = 1 << 20
	// what a page may send in a minute that asks the model for nothing by
	// itself: frames of what the viewer shows; notes, settings, interrupts
	artifactCallFramesMost = 120
	artifactCallAsidesMost = 120
)

var (
	// artifactCallMost is how long one voice session may last. Its page
	// opens another after it.
	artifactCallMost = time.Hour
	// artifactCallCheck is how often a session asks whether its call, its
	// page and its viewer are still there.
	artifactCallCheck = 5 * time.Second
)

// realtimeCallTarget is the model a call's voice goes to.
type realtimeCallTarget struct {
	Protocol string
	Provider provider.Provider
	Model    string // the provider's own id of it
	Display  string
}

var openAIRealtimeVoices = map[string]string{
	"buttery": "alloy",
	"airy":    "shimmer",
	"glassy":  "echo",
	"rounded": "ash",
	"alloy":   "alloy",
	"ash":     "ash",
	"ballad":  "ballad",
	"coral":   "coral",
	"echo":    "echo",
	"sage":    "sage",
	"shimmer": "shimmer",
	"verse":   "verse",
}

var geminiLiveVoices = map[string]string{
	"buttery": "Aoede",
	"airy":    "Puck",
	"glassy":  "Charon",
	"rounded": "Kore",
}

func isRealtimeVoiceModelID(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return strings.Contains(low, "realtime")
}

// callNoTalk are realtime models that are none to talk with: they transcribe,
// read aloud or translate what they are given (gpt-realtime-whisper,
// qwen3-tts-flash-realtime, scribe-v2-realtime).
var callNoTalk = lazyre.New(`(?i)whisper|transcri|translat|scribe|paraformer|gummy|cosyvoice|(^|[^a-z])(asr|tts|stt)($|[^a-z])`)

func isGeminiLiveModelID(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return strings.Contains(low, "gemini") && (strings.Contains(low, "live") || strings.Contains(low, "native-audio"))
}

// geminiLiveCtx marks a realtime session as one in Gemini Live's protocol,
// which only a page's call opens.
type geminiLiveCtx struct{}

func geminiLive(ctx context.Context) bool {
	on, _ := ctx.Value(geminiLiveCtx{}).(bool)
	return on
}

// geminiLiveURL is where the provider takes a Gemini Live session, or why
// it takes none. A subscription's sign-in isn't one the Live API takes, so
// its token isn't sent there.
func geminiLiveURL(p provider.Provider) (string, string) {
	if p.Account != nil {
		return "", p.Name + " is signed in with an account, and Gemini Live takes an API key"
	}
	if p.IsRemoteMagpie() {
		return "", p.Name + " is another magpie, which has no Gemini Live"
	}
	u, err := url.Parse(strings.TrimSpace(p.Gemini))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", p.Name + " has no Gemini API, so no Gemini Live"
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"}).String(), ""
}

// liveAudio: a Gemini Live frame that is the microphone's audio and nothing
// else, which goes as it is like the Realtime API's (audioFrame).
func liveAudio(b []byte) bool {
	var f struct {
		Input struct {
			Chunks []struct {
				Mime string `json:"mimeType"`
				Data string `json:"data"`
			} `json:"mediaChunks"`
		} `json:"realtimeInput"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&f) != nil || len(f.Input.Chunks) != 1 {
		return false
	}
	c := f.Input.Chunks[0]
	return c.Mime == liveAudioType && callAudioOK(c.Data)
}

// liveAudioType is what the shell records.
const liveAudioType = "audio/pcm;rate=24000"

// callAudioOK: data is base64 and no more than a chunk of it.
func callAudioOK(data string) bool {
	if data == "" || len(data) > artifactCallAudioChunk {
		return false
	}
	_, err := base64.StdEncoding.DecodeString(data)
	return err == nil
}

// heardLive reads a Gemini Live event: the usage of the turn under way is
// kept as last said, and counted once the turn is over or calls a tool.
func (rs *realtimeSession) heardLive(b []byte) {
	if e := topGet(b, "error"); e.Exists() {
		rs.mu.Lock()
		rs.lastErr = e.Get("message").String()
		rs.mu.Unlock()
	}
	if u := topGet(b, "usageMetadata"); u.Exists() {
		in, cached := int(u.Get("promptTokenCount").Int())+int(u.Get("toolUsePromptTokenCount").Int()), int(u.Get("cachedContentTokenCount").Int())
		cached = min(cached, in)
		rs.mu.Lock()
		rs.turn = &Usage{Input: in - cached, Output: int(u.Get("responseTokenCount").Int()) + int(u.Get("thoughtsTokenCount").Int()), CacheRead: cached}
		rs.mu.Unlock()
	}
	if topGet(b, "serverContent").Get("turnComplete").Bool() || topGet(b, "toolCall").Exists() {
		rs.liveCounted()
	}
}

// liveCounted counts the turn heardLive kept, if there is one.
func (rs *realtimeSession) liveCounted() {
	rs.mu.Lock()
	u := rs.turn
	rs.turn = nil
	if u != nil {
		rs.total.Input += u.Input
		rs.total.Output += u.Output
		rs.total.CacheRead += u.CacheRead
	}
	rs.mu.Unlock()
	if u != nil && rs.done != nil {
		rs.done(http.StatusOK, *u)
	}
}

// callRealtimeTarget is the model a call's voice goes to: the one asked
// for when it is a realtime one, or the first the user has that talks
// (callNoTalk), that its vendor still serves (provider.ModelEnded), that is
// on and that the caller may use. Nil when there is none.
func callRealtimeTarget(r *http.Request, requested string) *realtimeCallTarget {
	in := sampleInner(r, nil)
	who, held := keyHolds(in)
	// a session is dialled here, past the chain that keeps an agent from
	// the providers kept to others (agentHeld)
	barred := barredFor(heldAs(in))
	of := func(p provider.Provider, model string) *realtimeCallTarget {
		if !p.On() || p.DecideOnly() || slices.Contains(barred, p.ID) {
			return nil
		}
		own := p.OwnModelID(model)
		t := &realtimeCallTarget{Provider: p, Model: own, Display: p.ID + "/" + model}
		var why string
		switch {
		case isGeminiLiveModelID(own):
			t.Protocol = callProtoGeminiLive
			_, why = geminiLiveURL(p)
		case isRealtimeVoiceModelID(own):
			t.Protocol = callProtoOpenAIRealtime
			_, why = realtimeURL(p, own)
		default:
			return nil
		}
		if why != "" {
			return nil
		}
		if _, off := idOff(t.Display); off {
			return nil
		}
		if _, off := modelOff(p, model, t.Display); off {
			return nil
		}
		if held && !modelAllowed(who, p, model) {
			return nil
		}
		return t
	}
	if requested = strings.TrimSpace(requested); requested != "" {
		if p, model, ok := provider.Resolve(requested); ok {
			if t := of(p, model); t != nil {
				return t
			}
		}
	}
	for _, p := range provider.All() {
		for _, live := range []bool{false, true} {
			for _, m := range p.Models {
				if own := p.OwnModelID(m); isGeminiLiveModelID(own) != live || p.ModelEnded(m) || callNoTalk.MatchString(own) {
					continue
				}
				if t := of(p, m); t != nil {
					return t
				}
			}
		}
	}
	return nil
}

// currentAPI: the target takes the Realtime API as OpenAI has it now, not
// its beta. OpenAI ended the beta on 2026-05-12 and closes a session that
// asks for it, whoever passes it on, so a relay's GPT model is spoken to
// the same way; Azure's and OpenRouter's docs ask for it too. DashScope's
// are of the beta's shape, and another vendor's model keeps that.
func (t *realtimeCallTarget) currentAPI() bool {
	p := t.Provider
	switch {
	case t.dashScope():
		return false
	case isOpenRouter(p), p.IsAzure(), provider.OpenAIHost(provider.HostOf(p.OpenAIBase())):
		return true
	}
	return strings.HasPrefix(t.bareModel(), "gpt-")
}

// bareModel is the model's own name, in lower case.
func (t *realtimeCallTarget) bareModel() string {
	return strings.ToLower(t.Model[strings.LastIndex(t.Model, "/")+1:])
}

// dashScope: the target takes the Realtime API as DashScope has it (the
// client events of Qwen-Omni-Realtime and Qwen-Audio-Realtime), there or
// through another magpie, which passes a session on as it is.
func (t *realtimeCallTarget) dashScope() bool {
	return dashScopeBase(t.Provider.OpenAIBase()) ||
		t.Provider.IsRemoteMagpie() && strings.HasPrefix(t.bareModel(), "qwen")
}

// micRate is the rate of the audio the model is sent, in Hz: at DashScope
// 16 kHz is the one every model takes, and what it assumes unless told.
func (t *realtimeCallTarget) micRate() int {
	if t.dashScope() {
		return 16000
	}
	return 24000
}

// routedVendor is whose model an OpenRouter one is, "" at any other
// provider.
func (t *realtimeCallTarget) routedVendor() string {
	if !isOpenRouter(t.Provider) {
		return ""
	}
	vendor, _, _ := strings.Cut(strings.ToLower(t.Model), "/")
	return vendor
}

// voice is the vendor's name for the voice the call asks for, "" to leave
// it to the model: OpenAI's names mean nothing to DashScope's or to the
// other models OpenRouter has.
func (t *realtimeCallTarget) voice(cs *callSession) string {
	if v := t.routedVendor(); v != "" && v != "openai" || t.dashScope() {
		return ""
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return mapRealtimeVoice(cs.voice, callProtoOpenAIRealtime)
}

// transcription is how the session is asked for the viewer's own words as
// text, nil for not at all: the model that writes them down is one of its
// own, which the user may have turned off.
func (t *realtimeCallTarget) transcription() map[string]any {
	model := "whisper-1"
	switch vendor := t.routedVendor(); {
	case t.dashScope():
		if !strings.Contains(t.bareModel(), "omni") {
			return nil // Qwen-Audio writes it down unasked
		}
		model = "qwen3-asr-flash-realtime" // the one it takes
	case vendor == "openai":
		model = "openai/gpt-transcribe"
	case slices.Contains([]string{"x-ai", "elevenlabs", "google", "meta"}, vendor):
		return map[string]any{} // they write it down themselves
	case vendor != "":
		return nil // OpenRouter refuses an update that asks for it, whole
	case t.currentAPI() && !t.Provider.IsAzure():
		model = "gpt-transcribe" // whisper-1 ends on 2027-02-26
	}
	if _, off := modelOff(t.Provider, model, t.Provider.ID+"/"+model); off {
		return nil
	}
	return map[string]any{"model": strings.TrimPrefix(model, "openai/")}
}

// callUpstream opens a call's voice session at this gateway's own
// /v1/realtime, in process, as the artifacts' agent: r's viewer, none of
// the page's or the browser's headers. The refusal of one that isn't
// opened is its status; what was said is in the call's record.
func (s *Server) callUpstream(ctx context.Context, r *http.Request, t *realtimeCallTarget) (*websocket.Conn, int, error) {
	if t.Protocol == callProtoGeminiLive {
		ctx = context.WithValue(ctx, geminiLiveCtx{}, true)
	}
	in := sampleInner(r.WithContext(ctx), nil)
	in.Method, in.Body, in.ContentLength = http.MethodGet, http.NoBody, 0
	in.URL = &url.URL{Path: "/v1/realtime", RawQuery: url.Values{"model": {t.Display}}.Encode()}
	in.RequestURI, in.Pattern = in.URL.String(), "GET /v1/realtime"
	for _, h := range []string{"Content-Type", "Accept", "anthropic-version"} {
		in.Header.Del(h)
	}
	if t.Protocol == callProtoOpenAIRealtime && !t.currentAPI() {
		in.Header.Set("OpenAI-Beta", "realtime=v1")
	}
	conn, res, err := websocket.Dial(ctx, "ws://127.0.0.1"+in.RequestURI, &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: ownSocket{s.realtime, in}},
	})
	if err != nil {
		code := http.StatusBadGateway
		if res != nil && res.StatusCode >= 400 {
			code = res.StatusCode
		}
		return nil, code, err
	}
	return conn, http.StatusSwitchingProtocols, nil
}

// ownSocket carries a WebSocket's handshake to a handler of this process,
// over a pipe: in is the request the handler gets, with the handshake's
// headers.
type ownSocket struct {
	serve http.HandlerFunc
	in    *http.Request
}

func (o ownSocket) RoundTrip(req *http.Request) (*http.Response, error) {
	in := o.in.Clone(o.in.Context())
	for k, v := range req.Header {
		in.Header[k] = v
	}
	here, there := net.Pipe()
	w := &ownAnswer{conn: there, header: http.Header{}, told: make(chan struct{})}
	go func() {
		defer func() {
			// a handler's panic is its connection's alone, as net/http has it
			if e := recover(); e != nil && e != http.ErrAbortHandler {
				log.Printf("realtime: a call's voice session panicked: %v\n%s", e, debug.Stack())
			}
			w.finished()
		}()
		o.serve(w, in)
	}()
	select {
	case <-w.told:
	case <-req.Context().Done():
		here.Close()
		there.Close()
		return nil, req.Context().Err()
	}
	res := &http.Response{StatusCode: w.code, Status: fmt.Sprintf("%d %s", w.code, http.StatusText(w.code)), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: w.sent, Request: req}
	if w.code == http.StatusSwitchingProtocols {
		res.Body = here
		return res, nil
	}
	here.Close()
	res.Body = io.NopCloser(bytes.NewReader(w.body.Bytes()))
	return res, nil
}

// ownAnswer is the handler's side of an ownSocket: told is closed once it
// took the socket, or ended without.
type ownAnswer struct {
	conn   net.Conn
	header http.Header
	told   chan struct{}
	// before told is closed these are the handler's alone
	code     int
	sent     http.Header
	body     bytes.Buffer
	hijacked bool
}

func (w *ownAnswer) Header() http.Header { return w.header }

func (w *ownAnswer) WriteHeader(code int) {
	if w.code != 0 {
		return
	}
	w.code, w.sent = code, w.header.Clone()
	if code == http.StatusSwitchingProtocols {
		close(w.told)
	}
}

func (w *ownAnswer) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.code == http.StatusSwitchingProtocols {
		return 0, http.ErrBodyNotAllowed
	}
	return w.body.Write(b)
}

func (w *ownAnswer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), nil
}

// finished: the handler returned.
func (w *ownAnswer) finished() {
	if !w.hijacked {
		w.conn.Close()
	}
	if w.code != http.StatusSwitchingProtocols {
		if w.code == 0 {
			w.code, w.sent = http.StatusInternalServerError, w.header
		}
		close(w.told)
	}
}

func mapRealtimeVoice(voice, protocol string) string {
	v := strings.ToLower(strings.TrimSpace(voice))
	if protocol == callProtoGeminiLive {
		if m, ok := geminiLiveVoices[v]; ok {
			return m
		}
		return "Aoede"
	}
	if m, ok := openAIRealtimeVoices[v]; ok {
		return m
	}
	return "alloy"
}

func (s *Server) artifactCallWS(w http.ResponseWriter, r *http.Request) {
	if !wantsSocket(r) {
		w.Header().Set("Upgrade", "websocket")
		artifactAPIError(w, http.StatusUpgradeRequired, "invalid_argument", "call/ws requires WebSocket upgrade")
		return
	}
	if !artifactViewerOK(r) || !sameOriginSocket(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "calls run in "+artifactViewerWhere())
		return
	}
	id, _, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact here")
		return
	}
	if !artifact.ShellTokenOK(id, r.URL.Query().Get("t")) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "only the viewer shell may open a realtime call socket")
		return
	}
	s.realtimes.enter()
	defer s.realtimes.leave()
	if s.realtimes.ending() {
		artifactAPIError(w, http.StatusServiceUnavailable, "unavailable", "magpie is restarting")
		return
	}
	cs := lookupCallSession(strings.TrimSpace(r.URL.Query().Get("callId")), id)
	if cs == nil {
		artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
		return
	}
	if !callDeclared(cs) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "this version does not declare call")
		return
	}
	target := cs.realtimeTarget
	if target == nil {
		artifactAPIError(w, http.StatusServiceUnavailable, "unavailable", "realtime voice mode is not active for this call")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), artifactCallMost)
	defer cancel()
	if !cs.takeSocket(cancel) {
		artifactAPIError(w, http.StatusConflict, "unavailable", "this call's voice is open already")
		return
	}
	defer cs.dropSocket()
	if !artifactSamples.allow(id) {
		artifactAPIError(w, http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("a page asks at most %d times a minute", artifactSampleMost))
		return
	}

	var heldBack atomic.Bool // by the masking's rules, or a key's
	up, code, err := s.callUpstream(context.WithValue(ctx, realtimeHeldBack{}, &heldBack), r, target)
	if err != nil {
		// why is in Usage and the log: a vendor's words can name the account
		errCode := "upstream_error"
		if code == http.StatusTooManyRequests {
			errCode = "rate_limited"
		}
		artifactAPIError(w, http.StatusBadGateway, errCode, "the voice model didn't open the call; Magpie's Usage says why")
		return
	}
	defer up.CloseNow()
	up.SetReadLimit(realtimeReadLimit)

	client, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer client.CloseNow()
	client.SetReadLimit(artifactCallBodyLimit)

	var clientMu, upMu sync.Mutex
	b := &callBridge{ctx: ctx, cs: cs, target: target, client: client, up: up, check: artifactCallCheck}
	b.sendClient = func(msg map[string]any) error { return callSend(ctx, &clientMu, client, msg) }
	b.sendUp = func(msg map[string]any) error { return callSend(ctx, &upMu, up, msg) }

	if err := b.sendUp(b.setup()); err != nil {
		_ = b.sendClient(map[string]any{"type": "error", "code": "upstream_error", "message": "the voice model didn't take the call"})
		return
	}
	_ = b.sendClient(map[string]any{
		"type":     "ready",
		"protocol": target.Protocol,
		"model":    target.Display,
	})

	ended := make(chan error, 3)
	go func() { ended <- unbroken("a call's page", b.fromShell) }()
	go func() { ended <- unbroken("a call's voice model", b.fromModel) }()
	go func() { ended <- unbroken("a call's watch", func() error { return b.watch(r) }) }()
	left := 2
	err = <-ended
	if errors.Is(err, errCallUnsent) { // the model's side says how it ended
		err = <-ended
		left--
	}
	var gone callModelGone
	switch code := websocket.CloseStatus(err); {
	case heldBack.Load():
		// which rule held it is in the log
		_ = b.sendClient(map[string]any{"type": "error", "code": "not_granted", "message": "Magpie ended the call: something in it may not be sent"})
	case !errors.As(err, &gone) || gone.told || code == websocket.StatusNormalClosure || code == websocket.StatusGoingAway:
	default:
		_ = b.sendClient(map[string]any{"type": "error", "code": "upstream_error", "message": "the voice model ended the call; Magpie's Usage says why"})
	}
	_ = client.Close(websocket.StatusNormalClosure, "call ended")
	_ = up.Close(websocket.StatusNormalClosure, "call ended")
	// nothing of the call runs on once its socket is over
	cancel()
	for ; left > 0; left-- {
		<-ended
	}
}

// callDeclared: the call's page is still there and the version that
// started it declares calls.
func callDeclared(cs *callSession) bool {
	a, err := artifact.Get(cs.artID)
	if err != nil {
		return false
	}
	v := a.Version(cs.version)
	return v != nil && v.Capabilities.Has("call")
}

// takeSocket makes the socket whose end is cancel the call's one; false
// when it has one.
func (cs *callSession) takeSocket(cancel context.CancelFunc) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.hangUp != nil {
		return false
	}
	cs.hangUp = cancel
	return true
}

func (cs *callSession) dropSocket() {
	cs.mu.Lock()
	cs.hangUp = nil
	cs.mu.Unlock()
}

// endSocket ends the call's socket, if it has one.
func (cs *callSession) endSocket() {
	cs.mu.Lock()
	hangUp := cs.hangUp
	cs.mu.Unlock()
	if hangUp != nil {
		hangUp()
	}
}

func callSend(ctx context.Context, mu *sync.Mutex, to *websocket.Conn, msg map[string]any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	return to.Write(ctx, websocket.MessageText, b)
}

// callBridge is one call's voice: the shell on one side, the model on the
// other.
type callBridge struct {
	ctx                context.Context
	cs                 *callSession
	target             *realtimeCallTarget
	client, up         *websocket.Conn
	check              time.Duration // artifactCallCheck as the call began
	sendClient, sendUp func(map[string]any) error
	frames, asides     callPace
	voice              string      // the vendor's name of the one asked for
	spoke              atomic.Bool // the model said something aloud
}

// callPace counts what is sent in a minute.
type callPace struct {
	since time.Time
	n     int
}

func (p *callPace) allow(most int) bool {
	if now := time.Now(); now.Sub(p.since) >= time.Minute {
		p.since, p.n = now, 0
	}
	p.n++
	return p.n <= most
}

var errCallOver = errors.New("the call is over")

// errCallUnsent is an event the model's side takes no more.
var errCallUnsent = errors.New("the voice model takes no more")

// callModelGone is the model's side ended, by its own reader's word.
type callModelGone struct {
	err  error
	told bool // the last it said was an error, which the shell has
}

func (g callModelGone) Error() string { return g.err.Error() }
func (g callModelGone) Unwrap() error { return g.err }

// watch ends the session once its call is ended, its page is gone or its
// viewer is no longer one.
func (b *callBridge) watch(r *http.Request) error {
	t := time.NewTicker(b.check)
	defer t.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return b.ctx.Err()
		case <-t.C:
			if lookupCallSession(b.cs.id, b.cs.artID) != b.cs || !callDeclared(b.cs) || !artifactViewerOK(r) {
				return errCallOver
			}
			if warn, expired, rem := b.cs.closingCheck(time.Now().UTC()); expired {
				_ = b.sendClient(map[string]any{"type": "error", "code": "time_limit", "message": "call reached its time limit"})
				endCallSession(b.cs.id, b.cs.artID)
				return errCallOver
			} else if warn {
				_ = b.sendClient(map[string]any{"type": "closing", "reason": "time_limit", "remainingMs": rem})
			}
		}
	}
}

// callFromShell is an event of the shell's.
type callFromShell struct {
	Type     string  `json:"type"`
	Data     string  `json:"data,omitempty"`
	Mime     string  `json:"mime,omitempty"`
	Text     string  `json:"text,omitempty"`
	Note     bool    `json:"note,omitempty"`
	ID       string  `json:"id,omitempty"`
	Name     string  `json:"name,omitempty"`
	Content  string  `json:"content,omitempty"`
	Voice    string  `json:"voice,omitempty"`
	Language string  `json:"language,omitempty"`
	Speed    float64 `json:"speed,omitempty"`
	Held     bool    `json:"held,omitempty"`
}

// refused is why the event goes nowhere, held to what a call's turn over
// HTTP is; nil for one that is passed on.
func (b *callBridge) refused(m *callFromShell) *sampleError {
	tooMany := func(most int, what string) *sampleError {
		return sampleRefuse(http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("a call sends at most %d %s a minute", most, what))
	}
	switch m.Type {
	case "audio":
		if !callAudioOK(m.Data) {
			return sampleRefuse(http.StatusBadRequest, "invalid_argument", "audio is base64, at most 1 MiB a chunk")
		}
		return nil
	case "frame":
		if m.Mime == "" {
			m.Mime = "image/jpeg"
		}
		if !b.frames.allow(artifactCallFramesMost) {
			return tooMany(artifactCallFramesMost, "frames")
		}
		return sampleImagesOK([]sampleImage{{Type: m.Mime, Data: m.Data}})
	case "text":
		if len(m.Text) > artifactSampleText {
			return callTooLong("a call's text")
		}
	case "toolResult":
		if len(m.Content) > artifactSampleText {
			return callTooLong("a tool's result")
		}
		if len(m.ID) > 256 || len(m.Name) > 128 {
			return sampleRefuse(http.StatusBadRequest, "invalid_argument", "a tool call's id or name is too long")
		}
	case "config":
		if len(m.Voice) > 64 || len(m.Language) > 64 {
			return sampleRefuse(http.StatusBadRequest, "invalid_argument", "language or voice is too long")
		}
	}
	// a turn counts with the page's other calls to a model
	if m.Type == "commit" || m.Type == "toolResult" || m.Type == "text" && !m.Note {
		if !artifactSamples.allow(b.cs.artID) {
			return sampleRefuse(http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("a page asks at most %d times a minute", artifactSampleMost))
		}
		return nil
	}
	if !b.asides.allow(artifactCallAsidesMost) {
		return tooMany(artifactCallAsidesMost, "notes and settings")
	}
	return nil
}

// fromShell passes the shell's events to the model until either is gone.
func (b *callBridge) fromShell() error {
	for {
		_, raw, err := b.client.Read(b.ctx)
		if err != nil {
			return err
		}
		var m callFromShell
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if e := b.refused(&m); e != nil {
			if err := b.sendClient(map[string]any{"type": "error", "code": e.code, "message": e.msg}); err != nil {
				return err
			}
			continue
		}
		events := b.openAIEvents(&m)
		if b.target.Protocol == callProtoGeminiLive {
			events = b.geminiEvents(&m)
		}
		for _, ev := range events {
			if b.sendUp(ev) != nil {
				return errCallUnsent
			}
		}
	}
}

// said is the text of a "text" event: a note says it is one. "" for none.
func (m *callFromShell) said() string {
	switch {
	case strings.TrimSpace(m.Text) == "":
		return ""
	case m.Note:
		return "[Context note] " + m.Text
	}
	return m.Text
}

// geminiEvents is m in Gemini Live's protocol.
func (b *callBridge) geminiEvents(m *callFromShell) []map[string]any {
	media := func(mime string) []map[string]any {
		return []map[string]any{{"realtimeInput": map[string]any{
			"mediaChunks": []map[string]any{{"mimeType": mime, "data": m.Data}},
		}}}
	}
	switch m.Type {
	case "audio":
		return media(liveAudioType)
	case "frame":
		return media(m.Mime)
	case "text":
		if txt := m.said(); txt != "" {
			return []map[string]any{{"clientContent": map[string]any{
				"turns":        []map[string]any{{"role": "user", "parts": []map[string]any{{"text": txt}}}},
				"turnComplete": !m.Note,
			}}}
		}
	case "toolResult":
		var response any = map[string]any{"result": m.Content}
		var parsed map[string]any
		if json.Unmarshal([]byte(m.Content), &parsed) == nil && parsed != nil {
			response = parsed
		}
		return []map[string]any{{"toolResponse": map[string]any{
			"functionResponses": []map[string]any{{"id": m.ID, "name": m.Name, "response": response}},
		}}}
	case "config":
		b.cs.configure(m) // Live takes its settings as the session opens
	case "holdTurn":
		b.cs.mu.Lock()
		b.cs.held = m.Held
		b.cs.mu.Unlock()
	case "commit":
		b.cs.mu.Lock()
		b.cs.held = false
		b.cs.mu.Unlock()
		return []map[string]any{{"realtimeInput": map[string]any{"audioStreamEnd": true}}}
	}
	return nil
}

// openAIEvents is m in the Realtime API's protocol.
func (b *callBridge) openAIEvents(m *callFromShell) []map[string]any {
	respond := map[string]any{"type": "response.create"}
	message := func(content map[string]any) map[string]any {
		return map[string]any{"type": "conversation.item.create", "item": map[string]any{
			"type": "message", "role": "user", "content": []map[string]any{content},
		}}
	}
	switch m.Type {
	case "audio":
		return []map[string]any{{"type": "input_audio_buffer.append", "audio": m.Data}}
	case "holdTurn":
		b.cs.mu.Lock()
		b.cs.held = m.Held
		b.cs.mu.Unlock()
		return []map[string]any{b.sessionUpdate()}
	case "commit":
		b.cs.mu.Lock()
		wasHeld := b.cs.held
		b.cs.held = false
		b.cs.mu.Unlock()
		if wasHeld {
			return []map[string]any{b.sessionUpdate(), {"type": "input_audio_buffer.commit"}, respond}
		}
		return []map[string]any{{"type": "input_audio_buffer.commit"}, respond}
	case "interrupt":
		return []map[string]any{{"type": "response.cancel"}, {"type": "input_audio_buffer.clear"}}
	case "frame":
		return []map[string]any{message(map[string]any{"type": "input_image", "image_url": "data:" + m.Mime + ";base64," + m.Data})}
	case "text":
		txt := m.said()
		if txt == "" {
			return nil
		}
		item := message(map[string]any{"type": "input_text", "text": txt})
		if m.Note {
			return []map[string]any{item}
		}
		return []map[string]any{item, respond}
	case "toolResult":
		return []map[string]any{{"type": "conversation.item.create", "item": map[string]any{
			"type": "function_call_output", "call_id": m.ID, "output": m.Content,
		}}, respond}
	case "config":
		b.cs.configure(m)
		return []map[string]any{b.sessionUpdate()}
	}
	return nil
}

// configure takes the settings a page changes during a call.
func (cs *callSession) configure(m *callFromShell) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if m.Voice != "" {
		cs.voice = m.Voice
	}
	if m.Language != "" {
		cs.language = m.Language
	}
	if m.Speed >= 0.7 && m.Speed <= 1.5 {
		cs.speed = m.Speed
	}
}

// setup is the first event of a session, in the model's protocol.
func (b *callBridge) setup() map[string]any {
	if b.target.Protocol == callProtoGeminiLive {
		return buildGeminiLiveSetup(b.cs, b.target)
	}
	return b.sessionUpdate()
}

// sessionUpdate has the session as the call wants it now. OpenAI refuses
// the whole of an update that names a voice once the model has spoken, so
// the voice is sent when it is new, and not after that.
func (b *callBridge) sessionUpdate() map[string]any {
	voice := b.target.voice(b.cs)
	if b.target.currentAPI() {
		if voice == b.voice || b.spoke.Load() {
			voice = ""
		} else {
			b.voice = voice
		}
	}
	return buildOpenAISessionUpdate(b.cs, b.target, voice)
}

// buildOpenAISessionUpdate is the call's settings as a session.update, with
// no voice when voice is "".
func buildOpenAISessionUpdate(cs *callSession, target *realtimeCallTarget, voice string) map[string]any {
	cs.mu.Lock()
	instr, lang, tools, held := cs.prompt, cs.language, cs.tools, cs.held
	cs.mu.Unlock()
	if lang != "" {
		instr += "\nRespond in language: " + lang
	}
	dash := target.dashScope()
	var vad map[string]any
	if !held {
		vad = map[string]any{
			"type":                "server_vad",
			"threshold":           0.5,
			"silence_duration_ms": 500,
		}
		if !dash { // its reference doesn't list it
			vad["prefix_padding_ms"] = 300
		}
	}
	heard := target.transcription()
	var sess map[string]any
	if target.currentAPI() {
		pcm := map[string]any{"type": "audio/pcm", "rate": 24000}
		in, out := map[string]any{"format": pcm, "turn_detection": vad}, map[string]any{"format": pcm}
		if heard != nil {
			in["transcription"] = heard
		}
		if voice != "" {
			out["voice"] = voice
		}
		sess = map[string]any{
			"type":              "realtime",
			"output_modalities": []string{"audio"},
			"instructions":      instr,
			"audio":             map[string]any{"input": in, "output": out},
		}
	} else {
		pcm := "pcm16"
		if dash {
			pcm = "pcm" // 16 kHz in (micRate), 24 kHz out
		}
		sess = map[string]any{
			"modalities":          []string{"text", "audio"},
			"instructions":        instr,
			"input_audio_format":  pcm,
			"output_audio_format": pcm,
			"turn_detection":      vad,
		}
		if voice != "" {
			sess["voice"] = voice
		}
		if heard != nil {
			sess["input_audio_transcription"] = heard
		}
	}
	if len(tools) > 0 {
		outTools := make([]map[string]any, 0, len(tools))
		for _, td := range tools {
			schema := td.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tool := map[string]any{"name": td.Name, "description": td.Description, "parameters": schema}
			if dash {
				tool = map[string]any{"function": tool}
			}
			tool["type"] = "function"
			outTools = append(outTools, tool)
		}
		sess["tools"] = outTools
	}
	return map[string]any{"type": "session.update", "session": sess}
}

func buildGeminiLiveSetup(cs *callSession, target *realtimeCallTarget) map[string]any {
	cs.mu.Lock()
	prompt, voice, lang, tools := cs.prompt, cs.voice, cs.language, cs.tools
	cs.mu.Unlock()
	instr := prompt
	if lang != "" {
		instr += "\nRespond in language: " + lang
	}
	modelName := target.Model
	if !strings.HasPrefix(modelName, "models/") {
		modelName = "models/" + modelName
	}
	setup := map[string]any{
		"model": modelName,
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"speechConfig": map[string]any{
				"voiceConfig": map[string]any{
					"prebuiltVoiceConfig": map[string]any{
						"voiceName": mapRealtimeVoice(voice, callProtoGeminiLive),
					},
				},
			},
		},
		"systemInstruction": map[string]any{
			"parts": []map[string]any{{"text": instr}},
		},
	}
	if len(tools) > 0 {
		decls := make([]map[string]any, 0, len(tools))
		for _, td := range tools {
			schema := td.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			decls = append(decls, map[string]any{
				"name":        td.Name,
				"description": td.Description,
				"parameters":  schema,
			})
		}
		setup["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	return map[string]any{"setup": setup}
}

// callVendorError is what the shell is told of a vendor's error. Its words
// can name the account, so they stay in Usage and the log; its code says
// enough to act on.
func callVendorError(e gjson.Result) string {
	msg := "the voice model answered with an error"
	if code := cmpOr(e.Get("code").String(), e.Get("type").String()); sampleToolName.MatchString(code) {
		msg += " (" + code + ")"
	}
	return msg
}

func emitWords(sendClient func(map[string]any) error, delta string) {
	for _, w := range strings.Fields(delta) {
		_ = sendClient(map[string]any{"type": "word", "word": w})
	}
}

// fromModel passes the model's events to the shell until either is gone.
func (b *callBridge) fromModel() error {
	sendClient := b.sendClient
	var replyBuf strings.Builder
	told := false
	for {
		_, raw, err := b.up.Read(b.ctx)
		if err != nil {
			return callModelGone{err, told}
		}
		var ev map[string]any
		if json.Unmarshal(raw, &ev) != nil {
			continue
		}
		told = ev["type"] == "error"

		if b.target.Protocol == callProtoGeminiLive {
			if sc, ok := ev["serverContent"].(map[string]any); ok {
				if interrupted, _ := sc["interrupted"].(bool); interrupted {
					replyBuf.Reset()
					_ = sendClient(map[string]any{"type": "interrupt"})
					_ = sendClient(map[string]any{"type": "state", "state": "listening"})
				}
				if mt, ok := sc["modelTurn"].(map[string]any); ok {
					if parts, ok := mt["parts"].([]any); ok {
						for _, rp := range parts {
							pm, _ := rp.(map[string]any)
							if txt, _ := pm["text"].(string); txt != "" {
								replyBuf.WriteString(txt)
								_ = sendClient(map[string]any{"type": "replyDelta", "delta": txt, "text": replyBuf.String()})
								emitWords(sendClient, txt)
							}
							if inl, ok := pm["inlineData"].(map[string]any); ok {
								if b64, _ := inl["data"].(string); b64 != "" {
									_ = sendClient(map[string]any{"type": "state", "state": "speaking"})
									_ = sendClient(map[string]any{"type": "audio", "data": b64, "sampleRate": 24000})
								}
							}
						}
					}
				}
				if tc, _ := sc["turnComplete"].(bool); tc {
					if final := strings.TrimSpace(replyBuf.String()); final != "" {
						_ = sendClient(map[string]any{"type": "reply", "text": final})
					}
					replyBuf.Reset()
					_ = sendClient(map[string]any{"type": "state", "state": "listening"})
				}
			}
			if tc, ok := ev["toolCall"].(map[string]any); ok {
				if fcs, ok := tc["functionCalls"].([]any); ok {
					for _, rf := range fcs {
						fm, _ := rf.(map[string]any)
						id, _ := fm["id"].(string)
						name, _ := fm["name"].(string)
						args, _ := fm["args"].(map[string]any)
						if args == nil {
							args = map[string]any{}
						}
						_ = sendClient(map[string]any{"type": "tool", "id": id, "name": name, "input": args})
					}
				}
			}
			continue
		}

		// OpenAI / Qwen / OpenRouter Realtime protocol
		typ, _ := ev["type"].(string)
		switch typ {
		case "input_audio_buffer.speech_started":
			// True server-VAD barge-in: immediately clear playback on shell.
			replyBuf.Reset()
			_ = sendClient(map[string]any{"type": "interrupt"})
			_ = sendClient(map[string]any{"type": "state", "state": "listening"})
		case "input_audio_buffer.speech_stopped":
			_ = sendClient(map[string]any{"type": "state", "state": "thinking"})
		case "conversation.item.input_audio_transcription.completed":
			if txt, _ := ev["transcript"].(string); strings.TrimSpace(txt) != "" {
				_ = sendClient(map[string]any{"type": "user", "text": strings.TrimSpace(txt)})
			}
		case "response.audio.delta", "response.output_audio.delta":
			if b64, _ := ev["delta"].(string); b64 != "" {
				b.spoke.Store(true)
				_ = sendClient(map[string]any{"type": "state", "state": "speaking"})
				_ = sendClient(map[string]any{"type": "audio", "data": b64, "sampleRate": 24000})
			}
		case "response.audio_transcript.delta", "response.output_audio_transcript.delta", "response.text.delta", "response.output_text.delta":
			if delta, _ := ev["delta"].(string); delta != "" {
				replyBuf.WriteString(delta)
				_ = sendClient(map[string]any{"type": "replyDelta", "delta": delta, "text": replyBuf.String()})
				emitWords(sendClient, delta)
			}
		case "response.audio_transcript.done", "response.output_audio_transcript.done", "response.text.done", "response.output_text.done":
			// the whole of what the deltas said: a masked value that fell
			// across two of them is back in this one
			whole, _ := ev["transcript"].(string)
			if whole == "" {
				whole, _ = ev["text"].(string)
			}
			if whole != "" {
				replyBuf.Reset()
				replyBuf.WriteString(whole)
			}
		case "response.function_call_arguments.done":
			callID, _ := ev["call_id"].(string)
			name, _ := ev["name"].(string)
			argsStr, _ := ev["arguments"].(string)
			inp := map[string]any{}
			if strings.TrimSpace(argsStr) != "" {
				_ = json.Unmarshal([]byte(argsStr), &inp)
			}
			_ = sendClient(map[string]any{"type": "tool", "id": callID, "name": name, "input": inp})
		case "response.done":
			if final := strings.TrimSpace(replyBuf.String()); final != "" {
				_ = sendClient(map[string]any{"type": "reply", "text": final})
			}
			replyBuf.Reset()
			if gjson.GetBytes(raw, "response.status").String() == "failed" {
				// out of credit, say: no error event comes with it
				_ = sendClient(map[string]any{"type": "error", "code": "upstream_error", "unanswered": true,
					"message": callVendorError(gjson.GetBytes(raw, "response.status_details.error"))})
			}
			_ = sendClient(map[string]any{"type": "state", "state": "listening"})
		case "error":
			_ = sendClient(map[string]any{"type": "error", "code": "upstream_error", "message": callVendorError(gjson.GetBytes(raw, "error"))})
		}
	}
}
