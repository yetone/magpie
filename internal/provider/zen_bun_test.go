package provider

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/plugin"
)

// zenBunCase is a transport of Dispatch's that dials nothing, and the
// requests the plugin host's fetch was handed.
func zenBunCase(t *testing.T, fetchErr error, bun bool) (*http.Client, *[]plugin.FetchRequest, *int) {
	t.Helper()
	var got []plugin.FetchRequest
	dials := 0
	was, wasBun := bunFetch, hasBun
	t.Cleanup(func() { bunFetch, hasBun = was, wasBun })
	bunFetch = func(_ context.Context, r plugin.FetchRequest) (*http.Response, error) {
		got = append(got, r)
		if fetchErr != nil {
			return nil, fetchErr
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	}
	hasBun = func() bool { return bun }
	base := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		dials++
		return nil, errors.New("dialed")
	}}
	return &http.Client{Transport: netproxy.Dispatch(base)}, &got, &dials
}

// The reporter's case: a free model with the user's own key, asked at
// Zen's free tier, goes out through Bun's fetch, with the request's
// headers and body as they are, and is never dialed by Go.
func TestZenFreeTierGoesThroughBun(t *testing.T) {
	c, got, dials := zenBunCase(t, nil, true)
	body := `{"model":"deepseek-v4.1-flash-free","messages":[{"role":"user","content":"hi"}]}`
	req, _ := http.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer sk-user-own")
	req.Header.Set("User-Agent", "opencode/latest/2.2.5/cli")
	req.Header.Set("x-opencode-session", "ses_1")
	res, err := c.Do(req)
	if err != nil {
		t.Fatalf("free tier: %v (dials %d)", err, *dials)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(b) != `{"ok":true}` {
		t.Fatalf("reply %d %s", res.StatusCode, b)
	}
	if *dials != 0 || len(*got) != 1 {
		t.Fatalf("dials %d, Bun fetches %d: want 0 and 1", *dials, len(*got))
	}
	r := (*got)[0]
	if r.URL != "https://opencode.ai/inference/openai/v1/chat/completions" || r.Method != "POST" || string(r.Body) != body {
		t.Fatalf("sent %s %s %s", r.Method, r.URL, r.Body)
	}
	if r.Headers["authorization"] != "Bearer sk-user-own" || r.Headers["user-agent"] != "opencode/latest/2.2.5/cli" || r.Headers["x-opencode-session"] != "ses_1" {
		t.Fatalf("headers %v", r.Headers)
	}
	if r.Provider != zenBunProvider || r.Account != "" || !r.Bare {
		t.Fatalf("told the host provider %q account %q bare %v", r.Provider, r.Account, r.Bare)
	}
}

// OpenCode's Console is asked through Bun's fetch too, as a request no
// plugin serves: without Bare the host refuses one.
func TestOpenCodeConsoleIsAskedBare(t *testing.T) {
	_, got, _ := zenBunCase(t, nil, true)
	res, err := openCodeConsoleDo(context.Background(), "GET", "https://console.opencode.ai/api/config", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(*got) != 1 || !(*got)[0].Bare || (*got)[0].Provider != zenBunProvider {
		t.Fatalf("told the host %+v", *got)
	}
}

// Everything else, Zen's paid paths and OpenCode Go included, goes
// through Go's transport as before. Go's presets' URLs are under
// /inference too (/inference/go/openai/v1 and beside it): every Go
// request went through Bun, and where Bun's connection to opencode.ai
// was reset each one failed (L_8ang on X).
func TestZenPaidAndOthersStayInGo(t *testing.T) {
	c, got, dials := zenBunCase(t, nil, true)
	urls := []string{
		"https://opencode.ai/zen/v1/chat/completions",
		"https://opencode.ai/zen/go/v1/chat/completions",
		"https://opencode.ai/zen/v1/models",
		"https://api.example.test/inference/openai/v1/chat/completions",
		OpenCodeGoChat + "/chat/completions",
		OpenCodeGoChat + "/models",
		OpenCodeGoAnthropic + "/v1/messages",
		OpenCodeGoGemini + "/models/gemini-3.5-flash:streamGenerateContent?alt=sse",
		"https://opencode.ai/inference/go/v1/chat/completions",
		"https://opencode.ai/inference/custom/acme/v1/chat/completions",
	}
	for _, u := range urls {
		req, _ := http.NewRequest("POST", u, strings.NewReader("{}"))
		if _, err := c.Do(req); err == nil || !strings.Contains(err.Error(), "dialed") {
			t.Fatalf("%s: %v, want Go's own dial", u, err)
		}
	}
	if len(*got) != 0 || *dials != len(urls) {
		t.Fatalf("Bun fetches %d, dials %d: want 0 and %d", len(*got), *dials, len(urls))
	}
	// Zen's free tier beside Go's, where a Go key's free models are
	// asked (openCodeGoToZenFree), still goes through Bun
	for _, u := range []string{
		ZenFreeOnGoURL(OpenCodeGoChat+"/chat/completions", Chat),
		ZenFreeOnGoURL(OpenCodeGoAnthropic+"/v1/messages", Anthropic),
	} {
		req, _ := http.NewRequest("POST", u, strings.NewReader("{}"))
		if _, err := c.Do(req); err != nil || !strings.HasPrefix(u, "https://opencode.ai/inference/") {
			t.Fatalf("%s: %v, want Bun's fetch", u, err)
		}
	}
	if len(*got) != 2 {
		t.Fatalf("Bun fetches %d, want 2", len(*got))
	}
}

// Where Bun can't be had, the request still goes, through Go, body and
// all; where it can, the host's error is the request's.
func TestZenFreeTierWithoutBun(t *testing.T) {
	c, got, dials := zenBunCase(t, errors.New("downloading Bun 1.4.2 to run plugins: offline"), false)
	req, _ := http.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", strings.NewReader(`{"a":1}`))
	if _, err := c.Do(req); err == nil || !strings.Contains(err.Error(), "dialed") || *dials != 1 || len(*got) != 1 {
		t.Fatalf("no Bun: %v, dials %d, fetches %d", err, *dials, len(*got))
	}
	c, _, dials = zenBunCase(t, errors.New("ECONNRESET"), true)
	req, _ = http.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", strings.NewReader(`{"a":1}`))
	if _, err := c.Do(req); err == nil || !strings.Contains(err.Error(), "ECONNRESET") || *dials != 0 {
		t.Fatalf("Bun's error: %v, dials %d", err, *dials)
	}
}
