package plugin

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
)

// abcd___1 on Discord: magpie's proxy, or an account's own, reaches a
// plugin's fetches, its HTTP/2 sessions and the programs it starts, and a
// plugin that opens a WebSocket or a node:https request, or hands a CLI its
// --proxy, had no way to learn it. magpie.proxy(url) answers what a fetch
// of that url made there would take: the call's own proxy, magpie's, or ""
// for a host reached directly.
func TestPluginAsksForTheProxy(t *testing.T) {
	sandbox(t)
	for _, k := range []string{"ALL_PROXY", "all_proxy", "https_proxy", "http_proxy", "no_proxy", "FAKE_H2"} {
		t.Setenv(k, "")
	}
	t.Setenv("HTTPS_PROXY", "http://ann:s3cret@127.0.0.1:7001")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:7002")
	t.Setenv("NO_PROXY", "direct.invalid")
	asked := []string{
		"https://vendor.invalid/v1", "wss://vendor.invalid/ws", "vendor.invalid", "vendor.invalid:443",
		"http://vendor.invalid", "ws://vendor.invalid/ws",
		"wss://a.direct.invalid", "ws://127.0.0.1:9", "localhost:9", "https://192.168.7.9", "-", "https://",
	}
	t.Setenv("FAKE_PROXY_OF", strings.Join(asked, " "))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	said := func(ctx context.Context) string {
		t.Helper()
		res, err := Fetch(ctx, FetchRequest{Provider: "fakeco", Model: "fake-1", NPM: "@ai-sdk/openai-compatible",
			URL: "https://vendor.invalid/v1/chat/completions", Method: "POST", Body: []byte(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	// want gives each address the proxy it takes, in full and redacted
	want := func(of func(u string) (string, string)) string {
		var out []string
		for _, u := range asked {
			if u == "https://" {
				out = append(out, u+" magpie.proxy: https:// is no address")
				continue
			}
			p, r := of(u)
			out = append(out, u+" "+p+" "+r)
		}
		return strings.Join(out, "\n")
	}

	magpies := want(func(u string) (string, string) {
		switch u {
		case "http://vendor.invalid", "ws://vendor.invalid/ws":
			return "http://127.0.0.1:7002", "http://127.0.0.1:7002"
		case "wss://a.direct.invalid", "ws://127.0.0.1:9", "localhost:9", "https://192.168.7.9":
			return "", ""
		}
		return "http://ann:s3cret@127.0.0.1:7001", "http://***@127.0.0.1:7001"
	})
	if got := said(ctx); got != magpies {
		t.Errorf("under magpie's proxy:\n%s\nwant\n%s", got, magpies)
	}
	// an account's own is taken for every host but this computer's, as its
	// fetches take it
	own := want(func(u string) (string, string) {
		if u == "ws://127.0.0.1:9" || u == "localhost:9" {
			return "", ""
		}
		return "http://bob:pw@127.0.0.1:7003", "http://***@127.0.0.1:7003"
	})
	if got := said(netproxy.With(ctx, "http://bob:pw@127.0.0.1:7003")); got != own {
		t.Errorf("under the account's own:\n%s\nwant\n%s", got, own)
	}
	none := want(func(string) (string, string) { return "", "" })
	if got := said(netproxy.With(ctx, "direct")); got != none {
		t.Errorf("set to direct:\n%s\nwant\n%s", got, none)
	}
}
