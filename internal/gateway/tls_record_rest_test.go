package gateway

import (
	"net/http"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A TLS record that doesn't decrypt is the stream under it mangled, by the
// far side or by a box between (netproxy.recordError). The vendor never read
// a request it could answer, so the account is not the one that failed: read
// as the account's own failure, a proxy between magpie and a healthy vendor
// rested the provider, and a group lost a member that was never asked.
func TestTLSRecordErrorDoesNotRest(t *testing.T) {
	for _, body := range []string{
		`Post "https://api.commandcode.ai/provider/v1/responses": remote error: tls: bad record MAC`,
		`local error: tls: bad record MAC`,
		`tls: received record with version eaf1 when expecting version 303`,
		`tls: oversized record received with length 20000`,
		// a plugin's fetch, in Bun 1.4.4's words for the same mangled
		// stream, as the Devin plugin answers it (buaoye on Discord)
		`{"error":{"message":"the reply broke off: EPROTO: The TLS handshake failed. Does the server speak TLS on this port?","type":"devin_error","code":502}}`,
		// and Node's
		`write EPROTO 80D0B3E1F87F0000:error:0A00010B:SSL routines:ssl3_get_record:wrong version number`,
	} {
		if got := failure(http.StatusBadGateway, []byte(body)); got != failProxy {
			t.Errorf("failure(%q) = %q, want %q: the stream was mangled before the vendor could answer it", body, got, failProxy)
		}
	}
	// A vendor's own failure is still its own: only the 502 a mangled TLS
	// stream makes is nobody's.
	if got := failure(http.StatusInternalServerError, []byte("tls: bad record MAC")); got == failProxy {
		t.Errorf("a 500 read as the proxy's: %q", got)
	}
	if got := failure(http.StatusBadGateway, []byte(`{"error":{"message":"upstream is down"}}`)); got == failProxy {
		t.Errorf("a plain 502 read as the proxy's: %q", got)
	}
}

// Devin's 502 past the window is read as the conversation too long
// (unsaidStatus), but a reply the network broke is no answer of Devin's at
// any length: in Bun 1.4.4's words (EPROTO, which 1.4.3 said as
// ECONNRESET) it went to Codex as "prompt is too long" and had it compact
// a conversation Devin never refused.
func TestBrokenReplyIsNoOverflow(t *testing.T) {
	devin := provider.PluginForTest("devin", "devin")
	devin.Name, devin.Contexts = "Devin", map[string]int{"m": 2000}
	for _, body := range []string{
		`{"error":{"message":"the reply broke off: EPROTO: The TLS handshake failed. Does the server speak TLS on this port?","type":"devin_error","code":502}}`,
		`{"error":{"message":"the reply broke off: ECONNRESET: The socket connection was closed unexpectedly. For more information, pass ` + "`verbose: true`" + ` in the second argument to fetch()","type":"devin_error","code":502}}`,
	} {
		if said, ok := tooLongUnsaid(devin, "m", 3000, 0, http.StatusBadGateway, []byte(body)); ok {
			t.Errorf("%s: told as too long: %s", body, said)
		}
		if !transportFailed([]byte(body)) {
			t.Errorf("%s: not read as the transport's", body)
		}
	}
}
