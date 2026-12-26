package provider

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// The ways a provider's Socket is set: SocketAuto tries the Responses
// WebSocket and leaves a host that refuses its handshake to HTTP for a
// while; SocketOn tries it every turn; SocketOff is HTTP alone, where
// the default would be the socket. "" is the default (SocketMode).
const (
	SocketAuto = "auto"
	SocketOn   = "on"
	SocketOff  = "off"
)

// ParseSocket is the Socket v sets: auto, on, off (off, no or false), or
// "" for the default (default or empty); ok is false for anything else.
func ParseSocket(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case SocketAuto:
		return SocketAuto, true
	case SocketOn, "yes", "true":
		return SocketOn, true
	case SocketOff, "no", "false":
		return SocketOff, true
	case "", "default":
		return "", true
	}
	return "", false
}

// SocketMode is how p's Responses turns go: SocketAuto, SocketOn, or ""
// for HTTP alone. A Socket the user set is kept; unset, OpenAI's own API
// is auto (SocketByDefault), as Codex's built-in OpenAI provider speaks
// its WebSocket mode to it (supports_websockets in codex-rs's
// create_openai_provider). There a conversation's next turn goes as its
// new input after previous_response_id, even with store false, where HTTP
// sends the whole conversation every turn (KawaiiZapic on X). A relay is
// HTTP alone unless set (#10309), and one set auto is held to more
// (SocketRelay): one that refuses the socket is spoken HTTP for hours,
// and a delta it doesn't answer as one is sent whole.
func (p *Provider) SocketMode() string {
	if p.AsksWhole() {
		// its replies are asked whole (StreamOff), which the socket never
		// gives
		return ""
	}
	switch p.Socket {
	case SocketOff:
		return ""
	case SocketAuto, SocketOn:
		return p.Socket
	}
	if p.SocketByDefault() {
		return SocketAuto
	}
	return ""
}

// SocketByDefault says p's turns go over the Responses WebSocket with
// Socket unset (SocketMode): ChatGPT, or a key's provider at OpenAI's own
// https Responses URL. A relay's (any other host's) go over HTTP unless
// set (#10309): its socket is a second path through it, which may cache
// and bill otherwise than its HTTP route. A New API relay that took it
// reported no cached tokens where its HTTP route did (pdzebkbd0701 on
// Discord), and in new-api the socket is a channel's own opt-in
// (responses_websocket_enabled) with one upstream socket per client
// connection, so what serves it may not be what serves HTTP. A cache
// miss costs more than the upload the delta saves, and no relay was
// found to take the delta when relays were given the socket (11-21).
func (p *Provider) SocketByDefault() bool {
	if !p.TakesSocket() || p.PluginProvider() != "" || p.IsRemoteMagpie() {
		return false
	}
	if p.ID == "codex" {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(p.Responses))
	return err == nil && u.Scheme == "https" && openAIHost(u.Host)
}

// openAIHost says host is OpenAI's own API.
func openAIHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.EqualFold(host, "api.openai.com")
}

// TakesSocket says p can have its turns go over the Responses WebSocket
// (Socket): the built-in ChatGPT subscription, or a provider of a key with
// a Responses URL (#9074). Another signed-in account or a plugin's provider
// has its own way there, and Mistral's Responses API has no socket
// (MistralResponses).
func (p *Provider) TakesSocket() bool {
	return p.ID == "codex" && p.PluginProvider() == "" ||
		p.Account == nil && p.Responses != "" && !p.IsVertex() && !p.MistralResponses()
}

type socketKey struct{}

// socketAt is where a provider's Responses turns are, and whether a host
// that refuses the socket is left to HTTP for a while; zero for a provider
// whose turns go over HTTP alone.
type socketAt struct {
	host, path string
	shun       bool
	// relay: a host other than OpenAI's own API, not set on
	// (SocketRelay)
	relay bool
	// copilot: a Copilot account's turns, at whatever API host its
	// session names (CopilotSocketTurn)
	copilot bool
}

// withSocket is ctx carrying where p's turns may go over the Responses
// WebSocket; one that has none hides any it carried before, so a
// provider never takes another's.
func withSocket(ctx context.Context, p Provider) context.Context {
	at, ok := p.socketAt()
	if !ok {
		if _, had := ctx.Value(socketKey{}).(socketAt); had {
			return context.WithValue(ctx, socketKey{}, socketAt{})
		}
		return ctx
	}
	return context.WithValue(ctx, socketKey{}, at)
}

func (p *Provider) socketAt() (socketAt, bool) {
	// ChatGPT's turns go to the Codex backend, where SocketTurn reads its
	// saved socket= (#9074)
	if p.ID == "codex" {
		return socketAt{}, false
	}
	if p.copilotSocket() {
		return socketAt{copilot: true, shun: true}, true
	}
	mode := p.SocketMode()
	if mode == "" || !p.TakesSocket() {
		return socketAt{}, false
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(p.Base(Responses)), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return socketAt{}, false
	}
	return socketAt{host: u.Host, path: u.Path + "/responses", shun: mode != SocketOn,
		relay: mode != SocketOn && !openAIHost(u.Host)}, true
}

// SocketRelay says req's turn goes to a relay's socket (SocketTurn): any
// host but OpenAI's own API, with Socket auto or unset. Most relays
// refuse the handshake (DeepSeek 405, OpenRouter, AiHubMix and OpenCode
// Go 404, tried 11-21), so one that refuses is spoken HTTP for hours,
// not minutes; and one that takes it is trusted with a delta only while
// it says it answered after the response named (response.created's
// previous_response_id), as OpenAI's own backend does: DeepSeek's
// Responses API answers a previous_response_id it ignores, a made-up one
// too, with a 200 that has lost the conversation.
func SocketRelay(req *http.Request) bool {
	if req == nil {
		return false
	}
	at, _ := req.Context().Value(socketKey{}).(socketAt)
	return at.relay && !at.copilot
}

// SocketTurn says req is a Responses turn that may go over the Responses
// WebSocket: one to chatgpt.com's Codex backend, or to the Responses URL
// of a provider whose Socket is set (its ctx made by Via). shun says a
// refused handshake leaves the host to HTTP for a while.
func SocketTurn(req *http.Request) (ok, shun bool) {
	if req == nil || req.URL == nil {
		return false, false
	}
	if codexTurnURL(req.URL) {
		// ChatGPT's saved socket=, Codex's own pass-through included
		// (#9074); storedFile keeps the parsed file between requests
		p, _ := find(storedFile().Providers, "codex")
		switch p.Socket {
		case SocketOff:
			return false, false
		case SocketOn:
			return true, false
		default:
			return true, true
		}
	}
	at, _ := req.Context().Value(socketKey{}).(socketAt)
	if at.copilot {
		return req.URL.Path == "/responses", true
	}
	if at.host == "" || !strings.EqualFold(req.URL.Host, at.host) || req.URL.Path != at.path {
		return false, false
	}
	return true, at.shun
}

// A Copilot account's Responses turn goes over Copilot's Responses
// WebSocket, at the same /responses address, for a model whose
// supported_endpoints list "ws:/responses", as Copilot Chat sends it
// (microsoft/vscode extensions/copilot chatEndpoint.ts: useWebSocket,
// ModelSupportedEndpoint.WebSocketResponses). There a conversation's next
// turn goes on the same socket as its new input after
// previous_response_id with store false, where over HTTP Copilot answers
// previous_response_id 400 "previous_response_id is not supported" and
// every turn goes whole (yuushabu_buyinn on X: 129 GB up for 31 GB down).
// Socket "off" keeps an account's turns on HTTP.
func (p *Provider) copilotSocket() bool {
	return p.Account != nil && p.Account.Agent == "copilot" && p.Socket != SocketOff
}

// CopilotSocketTurn says req is a Copilot account's Responses turn that
// may go over Copilot's WebSocket (SocketTurn), its model aside
// (CopilotSocketModel).
func CopilotSocketTurn(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	at, _ := req.Context().Value(socketKey{}).(socketAt)
	return at.copilot && req.URL.Path == "/responses"
}

// CopilotSocketModel says Copilot's list named model served over its
// Responses WebSocket ("ws:/responses" in its supported_endpoints).
func CopilotSocketModel(model string) bool {
	copilotSeenMu.Lock()
	defer copilotSeenMu.Unlock()
	return copilotSeenWS[model]
}
