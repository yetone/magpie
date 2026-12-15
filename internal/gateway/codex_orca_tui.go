package gateway

import (
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// orcaCodexName is the client name Orca gives the Codex app-server it runs
// (clientInfo, Orca's codex-app-server-handshake.ts), which Codex sends as
// its originator and in its User-Agent: "orca_desktop/0.172.0 (Mac OS
// 26.2.0; arm64) ghostty (orca_desktop; 0.0.0)".
const orcaCodexName = "orca_desktop"

// codexTUIName is the name the Codex TUI gives its own app-server (codex-rs
// tui/src/lib.rs, client_name "codex-tui" and client_version its build's
// CARGO_PKG_VERSION), so its originator, and its User-Agent as
// login/src/auth/default_client.rs builds it: "codex-tui/0.172.0 (Mac OS
// 26.2.0; arm64) ghostty (codex-tui; 0.172.0)".
const codexTUIName = "codex-tui"

// orcaAsTUI puts the Codex TUI's name on h, the headers of a request going
// upstream that Orca's Codex sent, when the user turned
// settings.OrcaCodexAsTUI on in Orca's row (ALL on Discord). Only the
// originator and the User-Agent's client name change; every other header,
// the body and the version Codex said it is go as they came. Off, or for
// any other client, h is left alone.
func orcaAsTUI(h http.Header) {
	if !provider.OrcaCodexAsTUI() {
		return
	}
	if v := h.Get("originator"); v != "" {
		h.Set("originator", tuiOriginator(v))
	}
	if v := h.Get("User-Agent"); v != "" {
		h.Set("User-Agent", tuiUserAgent(v))
	}
}

// orcaUAAsTUI is ua as orcaAsTUI would send it.
func orcaUAAsTUI(ua string) string {
	if !provider.OrcaCodexAsTUI() {
		return ua
	}
	return tuiUserAgent(ua)
}

// tuiOriginator is o with Orca's name as the Codex TUI's.
func tuiOriginator(o string) string {
	if strings.TrimSpace(o) == orcaCodexName {
		return codexTUIName
	}
	return o
}

// tuiUserAgent is ua, one of Orca's Codex's, with the client name the TUI
// gives in its place: the product, and the suffix codex-rs adds after the
// terminal (`(name; version)`), whose version for the TUI is its build's,
// the one the product carries. Any other User-Agent is left as it is.
func tuiUserAgent(ua string) string {
	rest, ok := strings.CutPrefix(ua, orcaCodexName+"/")
	if !ok {
		return ua
	}
	ver, _, _ := strings.Cut(rest, " ")
	suffix := " (" + orcaCodexName + "; "
	if i := strings.LastIndex(rest, suffix); i >= 0 && strings.HasSuffix(rest, ")") && !strings.Contains(rest[i+len(suffix):], "(") {
		rest = rest[:i] + " (" + codexTUIName + "; " + ver + ")"
	}
	return codexTUIName + "/" + rest
}
