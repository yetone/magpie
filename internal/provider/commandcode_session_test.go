package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func headerValsFold(h http.Header, name string) []string {
	var out []string
	for k, vs := range h {
		if strings.EqualFold(k, name) {
			out = append(out, vs...)
		}
	}
	return out
}

func commandCodeAsked(t *testing.T) func() [][2]string {
	t.Helper()
	var mu sync.Mutex
	var asked [][2]string
	rt := openCodeTransport(func(r *http.Request) (*http.Response, error) {
		if r.Body != nil {
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
		}
		var s string
		if vs := headerValsFold(r.Header, CommandCodeSessionHeader); len(vs) > 0 {
			s = vs[0]
		}
		mu.Lock()
		asked = append(asked, [2]string{r.URL.Path, s})
		mu.Unlock()
		h := http.Header{"Content-Type": {"application/json"}}
		reply, status := `{"error":{"code":"session_id_required","message":"CommandCode-Session-Id header is required"}}`, 400
		switch {
		case s == "":
		case strings.HasSuffix(r.URL.Path, "/models"):
			reply, status = `{"object":"list","data":[{"id":"claude-sonnet-4-6","object":"model"}]}`, 200
		default:
			reply, status = `{"id":"c","object":"chat.completion","model":"claude-sonnet-4-6","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`, 200
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
	})
	oldT, oldC := http.DefaultTransport, http.DefaultClient.Transport
	http.DefaultTransport, http.DefaultClient.Transport = rt, rt
	t.Cleanup(func() { http.DefaultTransport, http.DefaultClient.Transport = oldT, oldC })
	return func() [][2]string {
		mu.Lock()
		defer mu.Unlock()
		return append([][2]string(nil), asked...)
	}
}

// #10934: Command Code's Provider API requires CommandCode-Session-Id on
// every call. Stateless calls (model list, Test probe, direct Sign) each get
// a valid printable-ASCII session id; a turn's session set before Sign stays;
// a user-configured header wins; other vendors get none.
func TestCommandCodeSessionOnEveryCall(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	asked := commandCodeAsked(t)

	// Custom provider without preset pointing at api.commandcode.ai (with explicit port)
	p := Provider{
		ID: "cc", Name: "Command Code", Key: "k",
		Chat:   "https://api.commandcode.ai:443/provider/v1",
		Models: []string{"claude-sonnet-4-6"},
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if !p.IsCommandCodeAPI() {
		t.Fatal("provider at api.commandcode.ai not recognized as Command Code API")
	}
	rs := p.Test(context.Background())
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("test: %+v", rs)
	}
	got := asked()
	if len(got) != 2 || got[0][0] != "/provider/v1/models" || got[1][0] != "/provider/v1/chat/completions" {
		t.Fatalf("asked: %q", got)
	}
	if !strings.HasPrefix(got[0][1], "magpie-") || !strings.HasPrefix(got[1][1], "magpie-") || got[0][1] == got[1][1] {
		t.Errorf("list session %q, probe session %q", got[0][1], got[1][1])
	}

	sign := func(p Provider, u string) http.Header {
		t.Helper()
		req, _ := http.NewRequest("POST", u, nil)
		if err := p.Sign(context.Background(), req, Chat, nil); err != nil {
			t.Fatal(err)
		}
		return req.Header
	}
	// Preset provider behind a custom proxy URL still gets a session id
	proxied := Provider{ID: "cc-proxy", Preset: "commandcode", Key: "k", Chat: "https://proxy.example.test/provider/v1"}
	h1, h2 := sign(proxied, "https://proxy.example.test/provider/v1/chat/completions"), sign(proxied, "https://proxy.example.test/provider/v1/chat/completions")
	s1, s2 := h1.Get(CommandCodeSessionHeader), h2.Get(CommandCodeSessionHeader)
	if !strings.HasPrefix(s1, "magpie-") || !strings.HasPrefix(s2, "magpie-") || s1 == s2 {
		t.Errorf("stateless Sign sessions: %q %q", s1, s2)
	}

	// A session attached before Sign is preserved
	req, _ := http.NewRequest("POST", "https://api.commandcode.ai/provider/v1/chat/completions", nil)
	req.Header.Set(CommandCodeSessionHeader, "turn-session-42")
	if err := p.Sign(context.Background(), req, Chat, nil); err != nil || req.Header.Get(CommandCodeSessionHeader) != "turn-session-42" {
		t.Errorf("turn session became %q (%v)", req.Header.Get(CommandCodeSessionHeader), err)
	}

	// A user-configured header wins over the auto-generated session
	mine := p
	mine.Headers = map[string]string{"CommandCode-Session-Id": "user-fixed-session"}
	if vs := headerValsFold(sign(mine, "https://api.commandcode.ai/provider/v1/chat/completions"), CommandCodeSessionHeader); len(vs) != 1 || vs[0] != "user-fixed-session" {
		t.Errorf("user header: %q", vs)
	}
	if h := mine.listHeadersAt("https://api.commandcode.ai/provider/v1"); h["CommandCode-Session-Id"] != "user-fixed-session" || len(h) != 1 {
		t.Errorf("user header in list: %q", h)
	}

	// Other vendors get none
	other := Provider{ID: "other", Key: "k", Chat: "https://other.test/v1"}
	if h := sign(other, "https://other.test/v1/chat/completions"); h.Get(CommandCodeSessionHeader) != "" {
		t.Errorf("other vendor got %q", h.Get(CommandCodeSessionHeader))
	}
	if h := other.listHeadersAt("https://other.test/v1"); len(h) != 0 {
		t.Errorf("other vendor list got %q", h)
	}

	// Value normalization: printable ASCII passes; non-ASCII / control / >256 hashes deterministically
	if v := CommandCodeSessionValue("  ses_abc-123  "); v != "ses_abc-123" {
		t.Errorf("valid ASCII normalized to %q", v)
	}
	nonASCII := CommandCodeSessionValue("会话-1")
	if !strings.HasPrefix(nonASCII, "magpie-") || !isPrintableASCII(nonASCII) || nonASCII != CommandCodeSessionValue("会话-1") {
		t.Errorf("non-ASCII normalized to %q", nonASCII)
	}
	tooLong := strings.Repeat("a", 300)
	longHash := CommandCodeSessionValue(tooLong)
	if !strings.HasPrefix(longHash, "magpie-") || len(longHash) > 256 || !isPrintableASCII(longHash) || longHash != CommandCodeSessionValue(tooLong) {
		t.Errorf("long value normalized to %q", longHash)
	}
	ctrl := CommandCodeSessionValue("abc\ndef")
	if !strings.HasPrefix(ctrl, "magpie-") || !isPrintableASCII(ctrl) {
		t.Errorf("control char normalized to %q", ctrl)
	}
}
