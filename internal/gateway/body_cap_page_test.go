package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// nginx502 is the page an nginx in front of a relay serves when what it
// proxies to gave up on a request, as chenxiang0010's relay did for an
// 8.2 MB Claude Code turn.
const nginx502 = "<html>\r\n<head><title>502 Bad Gateway</title></head>\r\n<body>\r\n<center><h1>502 Bad Gateway</h1></center>\r\n<hr><center>nginx</center>\r\n</body>\r\n</html>\r\n"

// bigMessages is a Claude Code turn of about mib MiB of text, to model.
func bigMessages(model string, mib int, stream bool) string {
	s := "false"
	if stream {
		s = "true"
	}
	return `{"model":"` + model + `","stream":` + s + `,"max_tokens":10,"messages":[{"role":"user","content":"` + strings.Repeat("word ", mib<<20/5) + `"}]}`
}

// A relay whose proxy answers a very large request with its own 502 page
// refused it for its size: the client is told the request is too large
// for the provider and to compact, once, not handed a 502 it asks again
// with the same body (chenxiang0010 on Discord: "Retrying … attempt 4/9",
// and every --resume of the session the same).
func TestBigBodyProxyPageIsByteCap(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, page := range []struct{ name, ctype, body string }{
			{"nginx", "text/html", nginx502},
		} {
			name := page.name
			if stream {
				name += "/stream"
			}
			t.Run(name, func(t *testing.T) {
				fresh(t)
				up := &capped{proto: provider.Chat, most: 1 << 20, status: 502, ctype: page.ctype, body: page.body}
				cappedOn(t, up)
				code, body := postMessages(t, bigMessages("fake/m1", 5, stream))
				if code != 413 || !strings.Contains(body, "request_too_large") {
					t.Fatalf("a proxy's page for a 5 MB request: %d %.600s", code, body)
				}
				for _, want := range []string{"the request is 5.0 MB", "1017dp answered", "/compact"} {
					if !strings.Contains(body, want) {
						t.Errorf("the error lacks %q: %.600s", want, body)
					}
				}
				if n := len(up.calls()); n != 1 {
					t.Fatalf("the same body was sent %d times", n)
				}
			})
		}
	}
}

// An empty reply to a large request says nothing of its size: an
// upstream that went away answers so whatever was asked. It reaches the
// agent as the gateway error it was, asked once, with no cap learned, as
// it does after a page had the request fitted. Said as a 413, Codex read
// context_length_exceeded and compacted a session that wasn't too large
// (#9084).
func TestEmptyReplyToABigBodyIsNotByteCap(t *testing.T) {
	for _, status := range []int{502, 503, 504} {
		for _, c := range []struct {
			name      string
			images    bool
			replies   []reply
			wantCalls int
		}{
			{"text", false, []reply{{status, "", ""}}, 1},
			{"history images", true, []reply{{status, "", ""}}, 1},
			{"whitespace", true, []reply{{status, "", " \r\n\t"}}, 1},
			{"after a page", true, []reply{{502, "text/html", nginx502}, {status, "", ""}}, 2},
		} {
			t.Run(fmt.Sprintf("%d/%s", status, c.name), func(t *testing.T) {
				fresh(t)
				up := &scripted{replies: c.replies}
				vendor := httptest.NewServer(up)
				t.Cleanup(vendor.Close)
				p := provider.Provider{ID: "fake", Name: "Relay", Key: "k", Responses: vendor.URL}
				// 5 MiB either way; with images, what is left without them
				// fits under the cap a page is taken for
				body, text := `{"model":"m1","input":[`, 5<<20
				if c.images {
					body += `{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + strings.Repeat("A", 3<<20) + `"}]},`
					text = 2 << 20
				}
				body += `{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", text) + `"}]}]}`
				s := New()
				res, err := s.forward(context.Background(), p, provider.Responses, "m1", "/v1/responses", []byte(body), http.Header{})
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				got, _ := io.ReadAll(res.Body)
				if res.StatusCode != status || string(got) != c.replies[len(c.replies)-1].body {
					t.Fatalf("an empty %d became %d: %.600s", status, res.StatusCode, got)
				}
				if up.n != c.wantCalls {
					t.Errorf("asked %d times, want %d", up.n, c.wantCalls)
				}
				if n := s.bodyCaps.of(p.ID); n > 0 {
					t.Errorf("learned a cap of %d", n)
				}
			})
		}
	}
}

// Codex's own view of it: the stream fails with the 502, never a context
// overflow it would compact for.
func TestCodexBigBodyEmpty502IsGatewayError(t *testing.T) {
	fresh(t)
	up := &scripted{replies: []reply{{502, "", ""}}}
	vendor := httptest.NewServer(up)
	t.Cleanup(vendor.Close)
	p := provider.Provider{ID: "fake", Name: "Relay", Key: "k", Models: []string{"m1"}, Responses: vendor.URL, Patience: provider.PatienceOff}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	body := `{"model":"fake/m1","stream":true,"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + strings.Repeat("A", 3<<20) + `"}]},{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", 2<<20) + `"}]}]}`
	code, out := postResponses(t, New(), body)
	if code != 502 || !strings.Contains(out, "502") {
		t.Fatalf("an empty 502 to Codex became %d: %.600s", code, out)
	}
	for _, wrong := range []string{"request_too_large", "context_length_exceeded", "context_window_exceeded"} {
		if strings.Contains(out, wrong) {
			t.Errorf("the error says %q: %.600s", wrong, out)
		}
	}
}

// A route's next member may take what one member's proxy turned away.
func TestBigBodyProxyPageTriesAnotherMember(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{502, "text/html", nginx502}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	body := `{"model":"group/g","messages":[{"role":"user","content":"` + strings.Repeat("word ", 5<<20/5) + `"}]}`
	code, out := postAs(t, New(), "", body)
	if code != 200 || !strings.Contains(out, "hello") || a.n != 1 || b.n != 1 {
		t.Fatalf("the next member wasn't asked: %d %.300s (a %d, b %d)", code, out, a.n, b.n)
	}
}

// A small request's page is the relay's own trouble, not its size, and
// a vendor's own words are never a page.
func TestPageOverSize(t *testing.T) {
	for _, c := range []struct {
		status, sent int
		body         string
		want         bool
	}{
		{502, 8 << 20, nginx502, true},
		{413, 8 << 20, nginx413, true},
		{504, 8 << 20, "", false},
		{502, 8 << 20, "", false},
		{503, 8 << 20, " \r\n\t", false},
		{524, 8 << 20, "<!DOCTYPE html><html><head><title>A timeout occurred</title></head></html>", true},
		{502, 64 << 10, nginx502, false},
		{502, 8 << 20, `{"error":{"message":"upstream error"}}`, false},
		{429, 8 << 20, nginx502, false},
		{401, 8 << 20, "", false},
		{400, 8 << 20, nginx502, false},
	} {
		if got := pageOverSize(c.status, []byte(c.body), c.sent); got != c.want {
			t.Errorf("%d %d %.40q: %v", c.status, c.sent, c.body, got)
		}
	}
}

// cloudflare520 models a Cloudflare proxy error page containing a hex ray ID
// whose trailing digits+b (e.g. a1363148b -> 1.3 MB) previously tripped capSizes.
const cloudflare520 = `<!DOCTYPE html><html><head><title>example.com | 520: Web server is returning an unknown error</title></head><body><div>Cloudflare Ray ID: <strong>9f8a1363148b</strong></div><div>asset 1.3 MB</div></body></html>`

// statedCap must not read hex suffixes (like a Cloudflare Ray ID) as byte
// counts, and a proxy HTML page must never have arbitrary numbers scraped from
// its markup as the provider's stated byte limit.
func TestStatedCapIgnoresHexSuffixAndHTMLPage(t *testing.T) {
	if got := statedCap([]byte("Cloudflare Ray ID: 9f8a1363148b"), 7<<20); got != 0 {
		t.Fatalf("statedCap matched hex suffix: %d", got)
	}
	if got := statedCap([]byte("Request body is 40.1 MB, over the 32 MB limit"), 41<<20); got != 32<<20 {
		t.Fatalf("statedCap missed real limit: %d", got)
	}
	fresh(t)
	up := &capped{proto: provider.Chat, most: 1 << 20, status: 520, ctype: "text/html", body: cloudflare520}
	cappedOn(t, up)
	code, body := postMessages(t, bigMessages("fake/m1", 5, false))
	if code != 413 || !strings.Contains(body, "request_too_large") {
		t.Fatalf("5 MB first-time 520 page: %d %.600s", code, body)
	}
	if strings.Contains(body, "1.3 MB") {
		t.Fatalf("413 scraped a fake cap from the HTML page: %.600s", body)
	}
	if !strings.Contains(body, "over what 1017dp takes in one request") {
		t.Fatalf("413 should not name an invented cap for a proxy page: %.600s", body)
	}
}

// Once a provider has already accepted a large request, a transient 502/520
// proxy HTML page on a request of the same size (or a tiny turn-to-turn growth)
// is an upstream/CDN hiccup, not a fixed proxy byte cap. Explicit 413 pages and
// requests well beyond the largest accepted size still turn into 413.
func TestProxyPageAfterAcceptedBigBodyIsNotByteCap(t *testing.T) {
	for _, status := range []int{502, 520} {
		t.Run(fmt.Sprintf("%d/same-size-after-ok", status), func(t *testing.T) {
			fresh(t)
			page := nginx502
			if status == 520 {
				page = cloudflare520
			}
			up := &scripted{replies: []reply{
				{200, "application/json", `{"id":"resp_1","status":"completed","output":[]}`},
				{status, "text/html", page},
			}}
			vendor := httptest.NewServer(up)
			t.Cleanup(vendor.Close)
			p := provider.Provider{ID: "fake", Name: "Relay", Key: "k", Responses: vendor.URL}
			s := New()

			first := `{"model":"m1","input":[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", 7<<20) + `"}]}]}`
			res1, err := s.forward(context.Background(), p, provider.Responses, "m1", "/v1/responses", []byte(first), http.Header{})
			if err != nil {
				t.Fatal(err)
			}
			res1.Body.Close()
			if res1.StatusCode != 200 {
				t.Fatalf("first request status = %d, want 200", res1.StatusCode)
			}

			// Slightly larger next turn (e.g. +16 KiB tool output) hitting a transient proxy page.
			second := `{"model":"m1","input":[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", (7<<20)+(16<<10)) + `"}]}]}`
			res2, err := s.forward(context.Background(), p, provider.Responses, "m1", "/v1/responses", []byte(second), http.Header{})
			if err != nil {
				t.Fatal(err)
			}
			defer res2.Body.Close()
			got, _ := io.ReadAll(res2.Body)
			if res2.StatusCode != status {
				t.Fatalf("transient %d page after accepted 7 MiB became %d: %.400s", status, res2.StatusCode, got)
			}
			if up.n != 2 {
				t.Errorf("upstream calls = %d, want 2", up.n)
			}
		})
	}

	t.Run("explicit-413-page-still-413", func(t *testing.T) {
		fresh(t)
		up := &scripted{replies: []reply{
			{200, "application/json", `{"id":"resp_1","status":"completed","output":[]}`},
			{413, "text/html", nginx413},
		}}
		vendor := httptest.NewServer(up)
		t.Cleanup(vendor.Close)
		p := provider.Provider{ID: "fake", Name: "Relay", Key: "k", Responses: vendor.URL}
		s := New()

		body := `{"model":"m1","input":[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", 5<<20) + `"}]}]}`
		res1, err := s.forward(context.Background(), p, provider.Responses, "m1", "/v1/responses", []byte(body), http.Header{})
		if err != nil {
			t.Fatal(err)
		}
		res1.Body.Close()
		res2, err := s.forward(context.Background(), p, provider.Responses, "m1", "/v1/responses", []byte(body), http.Header{})
		if err != nil {
			t.Fatal(err)
		}
		defer res2.Body.Close()
		if res2.StatusCode != 413 {
			t.Fatalf("explicit 413 page status = %d, want 413", res2.StatusCode)
		}
	})

	t.Run("much-larger-body-still-413", func(t *testing.T) {
		fresh(t)
		up := &scripted{replies: []reply{
			{200, "application/json", `{"id":"resp_1","status":"completed","output":[]}`},
			{502, "text/html", nginx502},
		}}
		vendor := httptest.NewServer(up)
		t.Cleanup(vendor.Close)
		p := provider.Provider{ID: "fake", Name: "Relay", Key: "k", Responses: vendor.URL}
		s := New()

		small := `{"model":"m1","input":[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", 4500<<10) + `"}]}]}`
		res1, err := s.forward(context.Background(), p, provider.Responses, "m1", "/v1/responses", []byte(small), http.Header{})
		if err != nil {
			t.Fatal(err)
		}
		res1.Body.Close()
		big := `{"model":"m1","input":[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", 8<<20) + `"}]}]}`
		res2, err := s.forward(context.Background(), p, provider.Responses, "m1", "/v1/responses", []byte(big), http.Header{})
		if err != nil {
			t.Fatal(err)
		}
		defer res2.Body.Close()
		if res2.StatusCode != 413 {
			t.Fatalf("8 MiB 502 page after 4.5 MiB ok became %d, want 413", res2.StatusCode)
		}
	})
}

// Codex's Responses stream must see a transient Cloudflare 520 page after an
// accepted large turn as a 520 gateway error (retryable), never a 413 /
// context_length_exceeded that kills the turn.
func TestCodexBigBodyCloudflare520AfterSuccessIsGatewayError(t *testing.T) {
	fresh(t)
	okSSE := "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"output\":[]}}\n\n"
	up := &scripted{replies: []reply{
		{200, "text/event-stream", okSSE},
		{520, "text/html", cloudflare520},
	}}
	vendor := httptest.NewServer(up)
	t.Cleanup(vendor.Close)
	p := provider.Provider{ID: "fake", Name: "Relay", Key: "k", Models: []string{"m1"}, Responses: vendor.URL, Patience: provider.PatienceOff}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := New()
	first := `{"model":"fake/m1","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", 6<<20) + `"}]}]}`
	code1, out1 := postResponses(t, s, first)
	if code1 != 200 {
		t.Fatalf("first turn = %d %.300s", code1, out1)
	}
	second := `{"model":"fake/m1","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", (6<<20)+(8<<10)) + `"}]}]}`
	code2, out2 := postResponses(t, s, second)
	if code2 != 520 {
		t.Fatalf("transient 520 page to Codex became %d: %.600s", code2, out2)
	}
	for _, wrong := range []string{"request_too_large", "context_length_exceeded", "context_window_exceeded"} {
		if strings.Contains(out2, wrong) {
			t.Errorf("the error says %q: %.600s", wrong, out2)
		}
	}
}
