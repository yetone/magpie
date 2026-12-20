package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

// What a relay's error echoes of the request is the session, not the
// vendor: a session that talks of a block page, verifying an account, a
// Go plan or an agentic harness gets none of magpie's hints for them,
// and the message is the body's own, whole (#10873; the bridge's 500 as
// _iryssss met it on X). The vendor's own words still get them.
func TestAPIErrorReadsNoEcho(t *testing.T) {
	hints := []string{BlockedHint, CommandCodeGoHint, HarnessOnlyHint, verifyAdvice}
	for _, words := range []string{
		"Sorry, you have been blocked. error code: 1020",
		"Please verify your account to continue",
		"Your Go plan doesn't include API access. Upgrade to Provider or higher",
		"this model is only available on agentic harnesses",
	} {
		req, _ := json.Marshal(map[string]any{"model": "gemini-3-pro", "messages": []any{
			map[string]any{"role": "user", "content": words},
		}})
		msg := "Error handling request Signed GenAI history contains content outside its Part layout; request payload: " + string(req)
		b, _ := json.Marshal(map[string]any{"error": map[string]any{"type": "bad_response_status_code", "message": msg}})
		if got := APIError(b, "500 Internal Server Error"); got != msg {
			t.Errorf("%s:\n got %q\nwant %q", words, got, msg)
		}
		plain := "Bridge: " + msg
		for _, h := range hints {
			if got := APIError([]byte(plain), "500 Internal Server Error"); strings.Contains(got, h) {
				t.Errorf("%s in plain text: %q", words, got)
			}
		}
	}
	echoed := `{"error":{"message":"error code: 1020"},"request_body":{"messages":[{"role":"user","content":"hi"}]}}`
	if got := APIError([]byte(echoed), "403 Forbidden"); !strings.HasSuffix(got, " — "+BlockedHint) {
		t.Fatalf("the vendor's own block: %q", got)
	}
}
