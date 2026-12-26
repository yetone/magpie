package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
)

// CommandCodeHost is Command Code's Provider API host. Starting 2026-12-23
// 00:00 UTC, every request to it must carry a session id in
// CommandCode-Session-Id (or X-Claude-Code-Session-Id) or it answers
// 400 {"error":{"code":"session_id_required"}} (#10934).
const CommandCodeHost = "api.commandcode.ai"

// CommandCodeSessionHeader is the session id header accepted on every
// Command Code Provider API protocol (Anthropic Messages, OpenAI Chat
// Completions, OpenAI Responses).
const CommandCodeSessionHeader = "CommandCode-Session-Id"

// CommandCodeURL reports whether u targets Command Code's Provider API host.
func CommandCodeURL(u string) bool {
	pu, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSuffix(pu.Hostname(), "."), CommandCodeHost)
}

// IsCommandCodeAPI reports whether p is an API-key or custom provider
// targeting Command Code's Provider API (preset "commandcode" or host
// api.commandcode.ai). Subscription plugins manage their own session
// headers and return false.
func (p *Provider) IsCommandCodeAPI() bool {
	if p.Account != nil || p.IsPlugin() {
		return false
	}
	return p.Preset == "commandcode" || commandCodeAt(p.Host())
}

// commandCodeAt is CommandCodeURL for a host as Host gives it, with any
// userinfo and :port stripped without allocating.
func commandCodeAt(h string) bool {
	if i := strings.LastIndexByte(h, '@'); i >= 0 {
		h = h[i+1:]
	}
	if strings.HasPrefix(h, "[") {
		return false
	}
	if i := strings.IndexByte(h, ':'); i >= 0 {
		h = h[:i]
	}
	return strings.EqualFold(strings.TrimSuffix(h, "."), CommandCodeHost)
}

// CommandCodeSessionValue normalizes raw into a valid CommandCode-Session-Id
// value: non-empty printable ASCII (0x20..0x7e), 1..256 bytes. Valid values
// pass as trimmed; values containing non-ASCII or control characters, or
// longer than 256 bytes, are hashed deterministically so every turn of the
// same session shares one valid id.
func CommandCodeSessionValue(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	if len(v) <= 256 && isPrintableASCII(v) {
		return v
	}
	sum := sha256.Sum256([]byte("commandcode-session\x00" + v))
	return "magpie-" + hex.EncodeToString(sum[:16])
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// CommandCodeSession ensures a signed stateless request to Command Code's
// Provider API (such as the Test probe, System One decisions, or direct
// provider calls) carries a valid CommandCode-Session-Id header when the
// gateway has not already attached the conversation's session. A header the
// user configured on the provider (PutUserHeader) runs after this and wins.
func CommandCodeSession(h http.Header, p Provider, u string) {
	if p.Account != nil || p.IsPlugin() {
		return
	}
	if p.Preset != "commandcode" && !CommandCodeURL(u) {
		return
	}
	for k, vs := range h {
		if strings.EqualFold(k, CommandCodeSessionHeader) && len(vs) > 0 && strings.TrimSpace(vs[0]) != "" {
			return
		}
	}
	h.Set(CommandCodeSessionHeader, OwnConversation("magpie-").Session)
}
