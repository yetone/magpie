package cli

import (
	"net"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gui"
)

// magpie web on loopback behind a reverse proxy (#1479) prints the proxy's
// link with the key when told the proxy's address, so nobody joins
// "/?k=…" onto it by hand: MAGPIE_WEB_URL, else MAGPIE_PUBLIC_URL with no
// port, or https on a port while magpie serves http (#8014); one with a
// port otherwise names a published Docker port. None without either.
func TestWebProxyLink(t *testing.T) {
	key := "/?k=0123456789abcdef"
	t.Setenv("MAGPIE_WEB_URL", "")
	for _, c := range []struct{ env, want string }{
		{"https://magpie.example.com", "https://magpie.example.com/?k=0123456789abcdef"},
		{"https://magpie.example.com/", "https://magpie.example.com/?k=0123456789abcdef"},
		{"magpie.example.com", "http://magpie.example.com/?k=0123456789abcdef"},
		{"https://example.com/magpie/", "https://example.com/magpie/?k=0123456789abcdef"},
		{"http://192.168.1.20:3425", ""},
		{"https://magpie.example.com:666", "https://magpie.example.com:666/?k=0123456789abcdef"}, // #8014
		{"", ""},
	} {
		t.Setenv("MAGPIE_PUBLIC_URL", c.env)
		if got := proxyLink(key); got != c.want {
			t.Errorf("MAGPIE_PUBLIC_URL=%q: %q, want %q", c.env, got, c.want)
		}
	}
	// the page's own proxy address, when the gateway's is elsewhere
	t.Setenv("MAGPIE_PUBLIC_URL", "https://api.example.com")
	for _, c := range []struct{ env, want string }{
		{"https://magpie.example.com/", "https://magpie.example.com/?k=0123456789abcdef"},
		{"magpie.example.com:8443", "https://magpie.example.com:8443/?k=0123456789abcdef"},
		{"https://magpie.example.com/?x=1", ""},
		{"ftp://magpie.example.com", ""},
	} {
		t.Setenv("MAGPIE_WEB_URL", c.env)
		if got := proxyLink(key); got != c.want {
			t.Errorf("MAGPIE_WEB_URL=%q: %q, want %q", c.env, got, c.want)
		}
	}
}

// `magpie web` opens the app's page when the app serves it on the port it
// would take, and starts its own on any other.
func TestWebSamePort(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"127.0.0.1:3430", "127.0.0.1:3430", true},
		{"0.0.0.0:3430", "127.0.0.1:3430", true},
		{"127.0.0.1:3430", "0.0.0.0:3431", false},
		{"", "127.0.0.1:3430", false},
		{"127.0.0.1:3430", "3430", false},
	} {
		if got := samePort(c.a, c.b); got != c.want {
			t.Errorf("samePort(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// A log keeps what magpie prints as it starts, and people paste logs into
// reports (sppp on Discord): with MAGPIE_WEB_KEY set, the page's addresses
// go there without the key, on every address printed, and `magpie web link`
// is named for the link with it. On a terminal, and for a key made for one
// run, which is nowhere else, the links carry it as before.
func TestWebKeyStaysOutOfALog(t *testing.T) {
	const key = "0123456789abcdef-kept"
	old := stdoutKept
	t.Cleanup(func() { stdoutKept = old })
	t.Setenv("MAGPIE_WEB_URL", "")
	for _, c := range []struct {
		name, env, addr, proxy string
		kept, carries          bool
	}{
		{"a log", key, "127.0.0.1:3430", "", true, false},
		{"a log, on the network", key, "0.0.0.0:3430", "", true, false},
		{"a log, on the network behind a proxy", key, "0.0.0.0:3430", "https://magpie.example.com", true, false},
		{"a log, on loopback behind a proxy", key, "127.0.0.1:4430", "https://magpie.example.com", true, false},
		{"a terminal", key, "0.0.0.0:3430", "https://magpie.example.com", false, true},
		{"a log, a key made for this run", "", "0.0.0.0:3430", "https://magpie.example.com", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			stdoutKept = func() bool { return c.kept }
			t.Setenv("MAGPIE_WEB_KEY", c.env)
			t.Setenv("MAGPIE_PUBLIC_URL", c.proxy)
			w := &gui.Web{Addr: c.addr, Link: webLink(c.addr, key)}
			out, _ := captureStdout(t, func() error { printWeb(w); return nil })
			if strings.Contains(out, key) != c.carries || strings.Contains(out, "?k=") != c.carries {
				t.Errorf("the key is in it: %v, want %v:\n%s", !c.carries, c.carries, out)
			}
			if strings.Contains(out, "magpie web link") == c.carries {
				t.Errorf("magpie web link named: %v, want %v:\n%s", c.carries, !c.carries, out)
			}
			_, port, _ := net.SplitHostPort(c.addr)
			if !strings.Contains(out, "magpie web on http://127.0.0.1:"+port+"/") {
				t.Errorf("the page's address is missing:\n%s", out)
			}
			if c.proxy != "" && !strings.Contains(out, c.proxy+"/") {
				t.Errorf("the proxy's address is missing:\n%s", out)
			}
		})
	}
}

// magpie web link prints the link a log leaves the key out of.
func TestWebLinkPrintsTheKey(t *testing.T) {
	const key = "0123456789abcdef-kept"
	t.Setenv("MAGPIE_WEB_URL", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "https://magpie.example.com")
	t.Setenv("MAGPIE_WEB_KEY", key)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"link"}, "http://127.0.0.1:3430/?k=" + key},
		{[]string{"link", "--addr", "0.0.0.0:4430"}, "http://127.0.0.1:4430/?k=" + key},
		{[]string{"link", "--addr=127.0.0.1:4430"}, "http://127.0.0.1:4430/?k=" + key},
	} {
		out, err := captureStdout(t, func() error { return webCmd(c.args) })
		if err != nil || !strings.Contains(out, c.want+"\n") || !strings.Contains(out, "https://magpie.example.com/?k="+key+"\n") {
			t.Errorf("web %v: %v, want %s:\n%s", c.args, err, c.want, out)
		}
	}
	for _, args := range [][]string{{"link", "--addr", "3430"}, {"link", "--lan"}} {
		if _, err := captureStdout(t, func() error { return webCmd(args) }); err == nil {
			t.Errorf("web %v was taken", args)
		}
	}
	for env, want := range map[string]string{"": "MAGPIE_WEB_KEY isn't set", "short": "at least"} {
		t.Setenv("MAGPIE_WEB_KEY", env)
		if out, err := captureStdout(t, func() error { return webCmd([]string{"link"}) }); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(out, "?k=") {
			t.Errorf("MAGPIE_WEB_KEY=%q: %v, want %q:\n%s", env, err, want, out)
		}
	}
}
