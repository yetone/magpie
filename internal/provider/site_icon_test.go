package provider

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// The website a server is part of (normalcoder_ on X): its host alone, and
// none for this computer, the network, an address, or a platform many
// people's servers are on.
func TestSiteHost(t *testing.T) {
	for raw, want := range map[string]string{
		"https://mcp.example.com/mcp":                           "mcp.example.com",
		"https://user:pw@MCP.Example.com:8443/v1/key?token=x#y": "mcp.example.com",
		"http://mcp.example.com.cn/sse":                         "mcp.example.com.cn",
		"https://mcp.example.com./mcp":                          "mcp.example.com",
		" https://github.com/mcp ":                              "github.com",
		"https://中国.cn/mcp":                                     "xn--fiqs8s.cn",
		"https://example.vercel.com/":                           "example.vercel.com",
		"https://notsmithery.ai/mcp":                            "notsmithery.ai",

		"":                                                       "",
		"mcp.example.com/mcp":                                    "",
		"ws://mcp.example.com":                                   "",
		"https://${HOST}/mcp":                                    "",
		"http://localhost:3000/mcp":                              "",
		"http://tool.localhost/mcp":                              "",
		"http://127.0.0.1:3000/mcp":                              "",
		"http://192.168.1.20/mcp":                                "",
		"http://169.254.10.1/mcp":                                "",
		"http://[::1]:3000/mcp":                                  "",
		"http://[fe80::1]:3000/mcp":                              "",
		"http://[fd00::7]/mcp":                                   "",
		"https://8.8.8.8/mcp":                                    "",
		"http://nas/mcp":                                         "",
		"http://nas.local/mcp":                                   "",
		"http://nas.lan/mcp":                                     "",
		"http://nas.home.arpa/mcp":                               "",
		"https://mcp.corp.internal/mcp":                          "",
		"https://box.tail1234.ts.net/mcp":                        "",
		"https://com.cn/mcp":                                     "",
		"https://my-mcp.workers.dev/mcp":                         "",
		"https://mcp.me.workers.dev/mcp":                         "",
		"https://my-mcp.vercel.app/mcp":                          "",
		"https://me-mcp.hf.space/sse":                            "",
		"https://x.up.railway.app/mcp":                           "",
		"https://x.ngrok-free.app/mcp":                           "",
		"https://x-1.a.run.app/mcp":                              "",
		"https://server.smithery.ai/exa/mcp":                     "",
		"https://smithery.ai/mcp":                                "",
		"https://mcp.api-inference.modelscope.net/abc/mcp":       "",
		"https://x.cn-hangzhou.fc.aliyuncs.com/mcp":              "",
		"https://x.execute-api.us-east-1.amazonaws.com/prod/mcp": "",
	} {
		if got := SiteHost(raw); got != want {
			t.Errorf("SiteHost(%q) = %q, want %q", raw, got, want)
		}
	}
}

var sitePNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR-site")

func siteIconSandbox(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	clear(siteAsks.on)
}

// standInSites has sites asked in this test, by ask, and waits for what is
// still being asked when it ends.
func standInSites(t *testing.T, ask func(host string) (string, error)) {
	t.Helper()
	siteIconSandbox(t)
	was := askSite
	siteIconsInTests = true
	askSite = func(_ context.Context, host string) (string, error) { return ask(host) }
	t.Cleanup(func() {
		siteAsks.running.Wait()
		askSite, siteIconsInTests = was, false
		clear(siteAsks.on)
	})
}

// The site is asked as a provider's is: the host's page, then the domains
// above it, and of each only its page and the icon it names, never the
// server's path. A host on the user's network by a public name, or a
// panel with no logo of its own, gives none.
func TestSiteIconOf(t *testing.T) {
	siteIconSandbox(t)
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Host+r.URL.RequestURI())
		mu.Unlock()
		switch r.Host + r.URL.Path {
		case "example.com/":
			rw.Write([]byte(`<head><link rel="icon" href="/logo.png"></head>`))
		case "example.com/logo.png":
			rw.Write(sitePNG)
		case "panel.com/api/status":
			rw.Write([]byte(`{"success":true,"data":{"system_name":"Foo","logo":""}}`))
		case "panel.com/":
			rw.Write([]byte(`<head><link rel="icon" href="/logo.png"></head>`))
		case "panel.com/logo.png":
			rw.Write(sitePNG)
		case "huge.com/favicon.ico":
			rw.Write(append(slices.Clone(sitePNG), make([]byte, MaxIcon)...))
		default:
			http.NotFound(rw, r)
		}
	}))
	defer srv.Close()
	c := srv.Client()
	c.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify = true
	c.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, srv.Listener.Addr().String())
	}
	pass := func(s string) (string, error) { return s, nil }

	icon, err := siteIconOf(t.Context(), c, "mcp.example.com", pass)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(IconFile(strings.TrimPrefix(icon, iconPrefix))); err != nil || string(b) != string(sitePNG) {
		t.Errorf("stored %q: %q %v", icon, b, err)
	}
	for _, a := range asked {
		host, path, _ := strings.Cut(a, "/")
		if host != "mcp.example.com" && host != "example.com" || !slices.Contains([]string{"", "api/status", "favicon.ico", "logo.png"}, path) {
			t.Errorf("asked %s", a)
		}
	}
	if !slices.Contains(asked, "mcp.example.com/") {
		t.Errorf("the host itself wasn't asked: %v", asked)
	}

	if icon, err := siteIconOf(t.Context(), c, "panel.com", pass); err == nil {
		t.Errorf("a panel with no logo of its own gave %q", icon)
	}
	if icon, err := siteIconOf(t.Context(), c, "huge.com", pass); err == nil || !strings.Contains(err.Error(), "1 MB") {
		t.Errorf("a picture over MaxIcon: %q, %v", icon, err)
	}
	asked = nil
	standInNames(t, map[string]string{"mcp.inside.com": "10.0.0.7"})
	for _, host := range []string{"mcp.inside.com", "100.64.0.5"} {
		if icon, err := siteIconOf(t.Context(), c, host, pass); err == nil || len(asked) > 0 {
			t.Errorf("%s, on a private network: %q, asked %v", host, icon, asked)
		}
	}
}

// Asked as magpie asks it, behind the page: through the proxy that is set,
// with nothing in the request but what says it is magpie and what it takes,
// a cookie the site gave never sent back. A picture the page names on the
// user's network, by its name or by a public one, isn't asked for.
func TestSiteAskedThroughProxy(t *testing.T) {
	siteIconSandbox(t)
	standInNames(t, map[string]string{
		"mcp.example.com": "93.184.216.34", "example.com": "93.184.216.34", "www.example.com": "93.184.216.34",
		"nas.lan": "198.18.0.6", "inside.example.com": "10.0.0.7",
	})
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`)
	var mu sync.Mutex
	var connects, asked []string
	site := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Host+r.URL.RequestURI())
		mu.Unlock()
		for name, v := range r.Header {
			switch {
			case name == "User-Agent" && slices.Equal(v, []string{"magpie"}), name == "Accept", name == "Accept-Encoding":
			case name == "Referer" && r.Host == "www.example.com" && slices.Equal(v, []string{"https://example.com/"}): // Go's, of the site's own redirect
			default:
				t.Errorf("%s%s was sent %s: %q", r.Host, r.URL, name, v)
			}
		}
		http.SetCookie(rw, &http.Cookie{Name: "seen", Value: "1", Domain: "example.com", Path: "/"})
		switch r.Host + r.URL.Path {
		case "example.com/":
			http.Redirect(rw, r, "https://www.example.com/home", http.StatusFound)
		case "www.example.com/home":
			rw.Write([]byte(`<head><link rel="icon" href="https://nas.lan/a.svg"><link rel="icon" href="https://inside.example.com/b.svg"><link rel="icon" href="/logo.svg"></head>`))
		case "www.example.com/logo.svg":
			rw.Write(svg)
		default:
			http.NotFound(rw, r)
		}
	}))
	defer site.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		connects = append(connects, r.Method+" "+r.Host)
		mu.Unlock()
		up, err := net.Dial("tcp", site.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer up.Close()
		down, buf, err := http.NewResponseController(rw).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer down.Close()
		io.WriteString(down, "HTTP/1.1 200 OK\r\n\r\n")
		go func() {
			io.Copy(up, buf)
			up.Close()
		}()
		io.Copy(down, up)
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	baseTransport(t, &http.Transport{Proxy: http.ProxyURL(pu), TLSClientConfig: &tls.Config{InsecureSkipVerify: true}})

	icon, err := askSite(t.Context(), "mcp.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(IconFile(strings.TrimPrefix(icon, iconPrefix))); err != nil || string(b) != string(svg) {
		t.Errorf("stored %q: %q %v", icon, b, err)
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(connects)
	if got := slices.Compact(connects); !slices.Equal(got, []string{"CONNECT example.com:443", "CONNECT mcp.example.com:443", "CONNECT www.example.com:443"}) {
		t.Errorf("the proxy was asked for %v", got)
	}
	if !slices.Contains(asked, "www.example.com/logo.svg") {
		t.Errorf("asked %v", asked)
	}
}

// One ask ends in siteAskWait whatever holds it, finding out where the name
// leads too, and is a miss.
func TestSiteAskEnds(t *testing.T) {
	siteIconSandbox(t)
	stop, done := make(chan struct{}), make(chan struct{})
	lookup, wait := iconLookup, siteAskWait
	siteAskWait = 50 * time.Millisecond
	iconLookup = func(ctx context.Context, _ string) ([]net.IPAddr, error) {
		select {
		case <-ctx.Done():
		case <-stop:
		}
		return nil, errors.New("no answer")
	}
	t.Cleanup(func() {
		close(stop)
		<-done
		iconLookup, siteAskWait = lookup, wait
	})
	go func() {
		defer close(done)
		if err := askAndKeep("mcp.example.com"); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("still asking")
	}
	if kept, err := siteIcons(); err != nil || kept["mcp.example.com"].Misses != 1 {
		t.Errorf("kept %v, %v", kept, err)
	}
}

// What came of asking is kept on disk, a miss too: nothing is asked again
// until it is due, and a picture found before stays through a miss.
func TestSiteIconsKept(t *testing.T) {
	icon, fail := "", error(nil)
	var mu sync.Mutex
	asks := map[string]int{}
	standInSites(t, func(host string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asks[host]++
		if host == "none.com" {
			return "", errors.New("no icon")
		}
		return icon, fail
	})
	var err error
	if icon, err = StoreIcon(sitePNG); err != nil {
		t.Fatal(err)
	}
	if AskSiteIcons(nil) || AskSiteIcons([]string{""}) {
		t.Error("asking with no host")
	}
	ask := func(want bool, hosts ...string) {
		t.Helper()
		if got := AskSiteIcons(hosts); got != want {
			t.Errorf("AskSiteIcons(%v) = %v, want %v", hosts, got, want)
		}
		siteAsks.running.Wait()
	}
	ask(true, "mcp.example.com", "none.com", "mcp.example.com")
	if got := SiteIcon("mcp.example.com"); got != icon {
		t.Errorf("SiteIcon = %q, want %q", got, icon)
	}
	if got := SiteIcon("none.com"); got != "" {
		t.Errorf("a site with no icon: %q", got)
	}
	if asks["mcp.example.com"] != 1 || asks["none.com"] != 1 {
		t.Errorf("asked %v", asks)
	}
	ask(false, "mcp.example.com", "none.com") // kept, the miss too
	if asks["mcp.example.com"] != 1 || asks["none.com"] != 1 {
		t.Errorf("asked again: %v", asks)
	}

	// aged moves host's ask back by d
	aged := func(host string, d time.Duration) {
		t.Helper()
		kept, err := siteIcons()
		if err != nil {
			t.Fatal(err)
		}
		k := kept[host]
		k.At = k.At.Add(-d)
		b := `{"` + host + `":{"icon":"` + k.Icon + `","at":"` + k.At.Format(time.RFC3339Nano) + `","misses":` + string(rune('0'+k.Misses)) + `}}`
		if err := os.WriteFile(siteIconsFile(), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	aged("none.com", siteIconRetry+time.Minute)
	ask(true, "none.com")
	aged("none.com", siteIconRetry+time.Minute) // the second miss waits longer
	ask(false, "none.com")
	aged("none.com", 3*siteIconRetry)
	ask(true, "none.com")

	ask(true, "mcp.example.com") // aged wrote none.com alone
	aged("mcp.example.com", siteIconFresh-time.Hour)
	ask(false, "mcp.example.com")
	aged("mcp.example.com", 2*time.Hour)
	fail = errors.New("down")
	ask(true, "mcp.example.com")
	if got := SiteIcon("mcp.example.com"); got != icon {
		t.Errorf("a miss took the picture found before: %q", got)
	}
	fail = nil

	// its picture gone from the disk, it is none, and asked again
	ask(true, "gone.com")
	if err := os.Remove(IconFile(strings.TrimPrefix(icon, iconPrefix))); err != nil {
		t.Fatal(err)
	}
	if got := SiteIcon("gone.com"); got != "" {
		t.Errorf("a picture that isn't there: %q", got)
	}
	ask(true, "gone.com")

	// not asked about for long, it is dropped
	aged("gone.com", siteIconStale+time.Hour)
	ask(true, "mcp.example.com")
	if kept, err := siteIcons(); err != nil || len(kept) != 1 {
		t.Errorf("kept %v, %v", kept, err)
	}

	// what is kept can't be read: unknown, so nobody is asked and it is left
	if err := os.WriteFile(siteIconsFile(), []byte(`{"none.com":`), 0o600); err != nil {
		t.Fatal(err)
	}
	ask(false, "none.com", "other.com")
	if keepSiteIcon("other.com", icon, nil) == nil {
		t.Error("written over what couldn't be read")
	}
	if b, _ := os.ReadFile(siteIconsFile()); string(b) != `{"none.com":` {
		t.Errorf("the file is now %s", b)
	}
}

// The wait after a miss grows, and stops growing; a clock set back asks.
func TestSiteIconDue(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for misses, wait := range map[int]time.Duration{1: time.Hour, 2: 4 * time.Hour, 3: 16 * time.Hour, 4: 64 * time.Hour, 5: siteIconSlow, 80: siteIconSlow} {
		k := keptSite{At: now.Add(-wait + time.Second), Misses: misses}
		if k.due(now) {
			t.Errorf("%d misses: due before %s", misses, wait)
		}
		if k.At = now.Add(-wait); !k.due(now) {
			t.Errorf("%d misses: not due after %s", misses, wait)
		}
	}
	if !(keptSite{At: now.Add(time.Hour), Misses: 1}).due(now) {
		t.Error("one asked in the future isn't due")
	}
}

// Nothing waits on a site, two pages ask it once, and one whose answer
// couldn't be kept isn't asked over and over.
func TestAskSiteIconsBehind(t *testing.T) {
	hold, in := make(chan struct{}), make(chan struct{}, 8)
	var mu sync.Mutex
	asks := 0
	standInSites(t, func(string) (string, error) {
		mu.Lock()
		asks++
		mu.Unlock()
		in <- struct{}{}
		<-hold
		return "", errors.New("no icon")
	})
	t.Cleanup(sync.OnceFunc(func() {
		select {
		case <-hold:
		default:
			close(hold)
		}
	}))
	for range 2 {
		if !AskSiteIcons([]string{"mcp.example.com"}) {
			t.Error("not asking while the site is held")
		}
	}
	// the site is being asked, so the file has been read: from here on a
	// folder where it goes keeps only the answer from being kept
	<-in
	if err := os.MkdirAll(filepath.Join(siteIconsFile(), "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	close(hold)
	siteAsks.running.Wait()
	if err := os.RemoveAll(siteIconsFile()); err != nil {
		t.Fatal(err)
	}
	if AskSiteIcons([]string{"mcp.example.com"}) {
		t.Error("asked again after its answer couldn't be kept")
	}
	siteAsks.running.Wait()
	if asks != 1 {
		t.Errorf("asked %d times", asks)
	}
}

// A test binary that doesn't stand in for the sites asks none.
func TestSiteIconsOffInTests(t *testing.T) {
	siteIconSandbox(t)
	if AskSiteIcons([]string{"mcp.example.com"}) {
		t.Error("asked from a test")
	}
}

// The hourly prune leaves the pictures kept for sites, and everything while
// what is kept can't be read.
func TestPruneIconsKeepsSiteIcons(t *testing.T) {
	siteIconSandbox(t)
	icon, err := StoreIcon(sitePNG)
	if err != nil {
		t.Fatal(err)
	}
	file1 := IconFile(strings.TrimPrefix(icon, iconPrefix))
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(file1, old, old)
	if err := keepSiteIcon("mcp.example.com", icon, nil); err != nil {
		t.Fatal(err)
	}
	pruneIcons(file{})
	if SiteIcon("mcp.example.com") != icon {
		t.Error("a site's icon was removed")
	}
	if err := os.WriteFile(filepath.Join(appdir.Cache(), "site-icons.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	pruneIcons(file{})
	if _, err := os.Stat(file1); err != nil {
		t.Errorf("removed while what is kept couldn't be read: %v", err)
	}
	if err := os.Remove(siteIconsFile()); err != nil {
		t.Fatal(err)
	}
	pruneIcons(file{})
	if _, err := os.Stat(file1); err == nil {
		t.Error("an icon no site has was kept")
	}
}
