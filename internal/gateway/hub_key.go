package gateway

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
)

// HubKeyHeader carries the hub key (HubKey) in the hub's entry magpie
// writes for an agent on this computer whose MCP client goes out through
// Chromium's network stack.
const HubKeyHeader = "X-Magpie-Hub-Key"

// HubKey is what an agent on this computer that magpie gave the hub
// sends it to be told apart from a web page (hubFromPage). PI-Desktop
// (0.24) is an Electron app whose main process fetches through
// Electron's net.fetch, so every request carries Chromium's own
// Mozilla/ agent and Sec-Fetch-Site: none, which the app can't take off
// (Nameinvalid on Discord, #5522): read as a page, it was never given
// magpie-memory, magpie-sessions and the rest of HereOnly. The key is
// made from this magpie's secret (selfSecret), so every magpie process
// here writes and checks the same one, and is kept in the agent's own
// config file, which a web page can't read. It is hashed under a name of
// its own, not an HMAC of the secret: GET /?self= answers that HMAC for
// any nonce. "" when there is no secret.
func HubKey() string {
	k := selfSecret()
	if k == nil {
		return ""
	}
	sum := sha256.Sum256(append([]byte("magpie mcp hub key\x00"), k...))
	return hex.EncodeToString(sum[:])
}

// hubKeyed is whether r, from this computer, carries the hub key.
func hubKeyed(r *http.Request) bool {
	got := r.Header.Get(HubKeyHeader)
	if got == "" || !local(r) {
		return false
	}
	want := HubKey()
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
