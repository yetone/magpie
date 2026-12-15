package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What HeavenZhi's request log had (#10287, on X): a relay behind
// Cloudflare answered a DeepSeek request 502, its error type Cloudflare's
// page for the 502 and its words Cloudflare's guess. The problem+json
// body is built from the log's fields (type, status, the detail word for
// word); the relay's own wrapping of it is the second form.
const (
	cloudflare502Detail = "The origin web server returned an invalid or incomplete response to Cloudflare. This typically indicates the origin is overloaded or misconfigured."
	cloudflare502       = `{"type":"https://developers.cloudflare.com/support/troubleshooting/http-status-codes/cloudflare-5xx-errors/error-502/","title":"Error 502: Bad gateway","status":502,"detail":"` + cloudflare502Detail + `"}`
	relayed502          = `{"error":{"code":null,"message":"relay: ` + cloudflare502Detail + `","type":"https://developers.cloudflare.com/support/troubleshooting/http-status-codes/cloudflare-5xx-errors/error-502/"}}`
)

// A CDN's guess at why the server behind it failed is not a vendor
// saying it is overloaded: Cloudflare's 502 is a busy moment as any
// 502 is. Read as an overload, a lone provider was never asked again in
// place, rested on the overload ladder, and the requests after it were
// answered "(overloaded: not asked again before …)" without a try.
func TestCDNOriginGuessIsNoOverload(t *testing.T) {
	for _, body := range []string{cloudflare502, relayed502} {
		if vendorOverloaded(502, []byte(body)) || saidOverloaded(502, cloudflare502Detail) {
			t.Errorf("Cloudflare's 502 read as the vendor overloaded: %s", body)
		}
	}
	if got := streamStatus(cloudflare502Detail); got != http.StatusBadGateway {
		t.Errorf("Cloudflare's words in a stream stand for %d, want 502", got)
	}
	// a vendor that says it is overloaded still is
	for _, x := range []struct {
		status int
		body   string
	}{
		{503, `{"error":{"code":503,"message":"The model is overloaded. Please try again later.","status":"UNAVAILABLE"}}`},
		{529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`},
		{500, `{"error":{"message":"The server is overloaded, the origin is overloaded too"}}`},
	} {
		if !vendorOverloaded(x.status, []byte(x.body)) {
			t.Errorf("%d %s no longer an overload", x.status, x.body)
		}
	}

	for _, body := range []string{cloudflare502, relayed502} {
		// one 502, then an answer: asked again in place, the agent never
		// sees the 502
		fresh(t)
		a := &scripted{replies: []reply{{502, "application/problem+json", body}, {200, "", chatOK}}}
		scriptedLone(t, a)
		if code, out := postAs(t, New(), "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`); code != 200 || a.n != 2 {
			t.Errorf("one 502: %d after %d tries, want it asked again in place and answered: %s", code, a.n, out)
		}

		// 502 every time: the agent is told after the retries, and the
		// next request is asked, not answered from an overload's rest
		fresh(t)
		a = &scripted{replies: []reply{{502, "application/problem+json", body}}}
		scriptedLone(t, a)
		s := New()
		code, out := postAs(t, s, "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
		if code != 502 || a.n != 1+lastRetries {
			t.Errorf("502s: %d after %d tries, want 502 after %d: %s", code, a.n, 1+lastRetries, out)
		}
		restingUntil.Lock()
		for k, r := range restingUntil.note {
			if overloadRested(r) {
				t.Errorf("%s rests for an overload: %+v", k, r)
			}
		}
		restingUntil.Unlock()
		asked := a.n
		code, out = postAs(t, s, "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
		if a.n == asked || strings.Contains(out, "not asked again") {
			t.Errorf("the next request answered %d without asking: %s", code, out)
		}
	}
}

// scriptedLone saves a, a provider of its own with no patience's rounds,
// as "a" with model "m".
func scriptedLone(t *testing.T, a *scripted) {
	t.Helper()
	up := httptest.NewServer(a)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", Patience: provider.PatienceOff}); err != nil {
		t.Fatal(err)
	}
}
