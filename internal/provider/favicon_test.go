package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFaviconSites(t *testing.T) {
	for base, want := range map[string][]string{
		"https://api.deepseek.com/v1":          {"https://api.deepseek.com", "https://deepseek.com"},
		"https://open.bigmodel.cn/api/paas/v4": {"https://open.bigmodel.cn", "https://bigmodel.cn"},
		"https://example.com:8443/v1":          {"https://example.com:8443", "https://example.com"},
		"https://openrouter.ai/api/v1":         {"https://openrouter.ai"},
		// two labels aren't a site everywhere: com.cn and co.uk are nobody's,
		// and vercel.app's icon is Vercel's, not that of what runs on it
		"https://api.relay.com.cn/v1":     {"https://api.relay.com.cn", "https://relay.com.cn"},
		"https://relay.com.cn/v1":         {"https://relay.com.cn"},
		"https://API.Relay.co.uk/v1":      {"https://API.Relay.co.uk", "https://relay.co.uk"},
		"https://my-relay.vercel.app/v1":  {"https://my-relay.vercel.app"},
		"https://api.me.workers.dev":      {"https://api.me.workers.dev", "https://me.workers.dev"},
		"https://api.relay.com./v1":       {"https://api.relay.com.", "https://relay.com"},
		"https://203.0.114.5/v1":          {"https://203.0.114.5"},
		"https://[2606:4700::1111]:8443/": {"https://[2606:4700::1111]:8443", "https://[2606:4700::1111]"},
	} {
		if got, err := faviconSites(base); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v %v, want %v", base, got, err, want)
		}
	}
	// a space of another script typed in the host, which url.Parse lets
	// through: the walk up from it ends. One that doesn't takes gigabytes
	// a second, so the test binary goes down with it at 256 MB
	for _, base := range []string{"https://api.relay.com\u3000/v1", "https://\u3000relay.com/v1", "https://api.relay.com\u00a0/v1", "https://api.relay.com../v1", "https://api..relay.com/v1"} {
		done := make(chan []string, 1)
		go func() {
			got, _ := faviconSites(base)
			done <- got
		}()
		var m runtime.MemStats
		for start, ended := time.Now(), false; !ended; {
			select {
			case got := <-done:
				ended = true
				if len(got) > 3 {
					t.Errorf("%q: %d sites", base, len(got))
				}
			case <-time.After(5 * time.Millisecond):
				if runtime.ReadMemStats(&m); m.HeapAlloc > 256<<20 || time.Since(start) > 20*time.Second {
					panic(fmt.Sprintf("faviconSites(%q) doesn't end: %d MB", base, m.HeapAlloc>>20))
				}
			}
		}
	}
	for _, base := range []string{"", "http://127.0.0.1:11434/v1", "http://localhost:1234", "http://192.168.1.2/v1"} {
		if _, err := faviconSites(base); err == nil {
			t.Errorf("%q: looked for an icon", base)
		}
	}
	// the guard itself refuses a loopback site
	if _, err := FaviconFor(context.Background(), "http://localhost:3425/v1", ""); err == nil {
		t.Error("a local base URL's icon was fetched")
	}
}

func TestFavicon(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	pages := map[string]string{}
	status := map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		if st, ok := status[r.Host]; ok && r.URL.Path == "/api/status" {
			rw.Write([]byte(st))
			return
		}
		if p, ok := pages[r.Host]; ok && r.URL.Path == "/" {
			rw.Write([]byte(p))
			return
		}
		switch r.URL.Path {
		case "/logo.png": // a panel's own
			rw.Write(png)
			return
		case "/static/touch.png", "/favicon.ico":
			if strings.HasPrefix(r.Host, "bare.") || r.URL.Path == "/static/touch.png" {
				rw.Write(png)
				return
			}
		case "/logo.svg":
			rw.Write(svg)
			return
		}
		// a site that answers every path with its page, the icon's too
		rw.Write([]byte("<html><body>not found</body></html>"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	// every site is the test server, told apart by the Host it is asked as
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, srv.Listener.Addr().String())
	}}}
	site := func(h string) string { return "http://" + h + port }
	pass := func(s string) (string, error) { return s, nil }
	stored := func(icon string, want []byte) {
		t.Helper()
		b, err := os.ReadFile(IconFile(strings.TrimPrefix(icon, iconPrefix)))
		if err != nil || string(b) != string(want) {
			t.Errorf("stored %q: %q %v, want %q", icon, b, err, want)
		}
	}

	// an SVG link is taken before the touch icon, whatever the order
	pages["svg.test"+port] = `<head><link rel="apple-touch-icon" href="/static/touch.png"><link rel="icon" type="image/svg+xml" href="/logo.svg"></head>`
	icon, err := favicon(context.Background(), c, []string{site("svg.test")}, "", pass)
	if err != nil {
		t.Fatal(err)
	}
	stored(icon, svg)

	// a relative apple-touch-icon, in single quotes and odd case
	pages["touch.test"+port] = `<HEAD><LINK REL='apple-touch-icon' HREF='static/touch.png'></HEAD>`
	if icon, err = favicon(context.Background(), c, []string{site("touch.test")}, "", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, png)

	// a data: URI icon (#12)
	pages["data.test"+port] = `<head><link rel="shortcut icon" href="data:image/svg+xml,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%2F%3E"></head>`
	if icon, err = favicon(context.Background(), c, []string{site("data.test")}, "", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, svg)

	// the API host has nothing; the domain above it has /favicon.ico
	if icon, err = favicon(context.Background(), c, []string{site("api.none"), site("bare.test")}, "", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, png)

	// a page answered for the icon is not a picture: nothing is found
	if _, err = favicon(context.Background(), c, []string{site("api.none")}, "", pass); err == nil {
		t.Error("an HTML page was kept as the icon")
	}
	// a link in the body is taken when the head names none (gaubeebangeel
	// on X), before /favicon.ico
	pages["body.test"+port] = `<head></head><body><link rel="icon" href="/logo.svg"></body>`
	if icon, err = favicon(context.Background(), c, []string{site("body.test")}, "", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, svg)
	// a page that names none, on a site with /favicon.ico: that is kept
	pages["bare.test"+port] = `<html><head><title>x</title></head><body>hi</body></html>`
	if icon, err = favicon(context.Background(), c, []string{site("bare.test")}, "", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, png)

	// a new-api panel: its logo is in /api/status, not on its page, whose
	// icon is the panel's own (wiixdede on X)
	newapi := `<head><link rel="icon" href="/logo.png"></head>`
	pages["brand.test"+port] = newapi
	status["brand.test"+port] = `{"success":true,"data":{"system_name":"Foo","logo":"/logo.svg"}}`
	if icon, err = favicon(context.Background(), c, []string{site("brand.test")}, "", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, svg)

	// one with no logo of its own gets the provider's letters, not the panel's icon
	letters := func(host, name, want string) {
		t.Helper()
		pages[host+port] = newapi
		icon, err := favicon(context.Background(), c, []string{site(host)}, name, pass)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(IconFile(strings.TrimPrefix(icon, iconPrefix)))
		if !strings.HasPrefix(string(b), "<svg") || !strings.Contains(string(b), ">"+want+"</text>") {
			t.Errorf("%s %q: %s, want the letters %q", host, name, b, want)
		}
	}
	status["plain.test"+port] = `{"success":true,"data":{"system_name":"New API","logo":""}}`
	letters("plain.test", "Foo Relay", "FR")
	letters("plain.test", "akash", "Ak")
	letters("plain.test", "中转 A", "中")
	letters("plain.test", "", "Pl") // the panel's default name says nothing: the domain's
	status["named.test"+port] = `{"success":true,"data":{"system_name":"Kiwi API"}}`
	letters("named.test", "", "KA")
	// a logo that can't be fetched leaves the letters too
	status["gone.test"+port] = `{"success":true,"data":{"system_name":"x","logo":"/missing.png"}}`
	letters("gone.test", "Gone", "Go")
	// a junk logo, but an icon its page was given by hand (api.v3.cm)
	status["hand.test"+port] = `{"success":true,"data":{"system_name":"V-API","logo":"svg"}}`
	pages["hand.test"+port] = `<head><link rel="icon" href="/static/touch.png"></head>`
	if icon, err = favicon(context.Background(), c, []string{site("hand.test")}, "", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, png)
	// a site whose /api/status is something else is looked at as before
	status["other.test"+port] = `{"status":"ok"}`
	pages["other.test"+port] = `<head><link rel="icon" href="/logo.svg"></head>`
	if icon, err = favicon(context.Background(), c, []string{site("other.test")}, "Other", pass); err != nil {
		t.Fatal(err)
	}
	stored(icon, svg)
}

// A picture's address typed for a custom provider's icon (usrname1833) is
// kept when it is a picture, and anything else leaves the name's letters
// with the reason: a page, a missing file, one over MaxIcon, one too slow,
// an address that isn't public https, and no address at all.
func TestIconFromURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	mux := http.NewServeMux()
	mux.HandleFunc("/icon.png", func(rw http.ResponseWriter, r *http.Request) { rw.Write(png) })
	mux.HandleFunc("/page", func(rw http.ResponseWriter, r *http.Request) { rw.Write([]byte("<html><body>hi</body></html>")) })
	mux.HandleFunc("/huge.png", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write(append(append([]byte{}, png...), make([]byte, MaxIcon)...))
	})
	mux.HandleFunc("/slow.png", func(rw http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pass := func(s string) (string, error) { return s, nil }
	read := func(icon string) string {
		t.Helper()
		b, err := os.ReadFile(IconFile(strings.TrimPrefix(icon, iconPrefix)))
		if err != nil {
			t.Fatalf("%q isn't stored: %v", icon, err)
		}
		return string(b)
	}

	icon, failed, err := iconFromURL(context.Background(), srv.Client(), srv.URL+"/icon.png", "My Relay", pass)
	if err != nil || failed != "" || read(icon) != string(png) {
		t.Fatalf("a picture: %q %q %v", icon, failed, err)
	}
	for _, c := range []struct {
		path, why string
		timeout   bool
	}{
		{"/page", "couldn't find the site's icon", false}, // a website with none
		{"/missing.png", "404", false},
		{"/huge.png", "over 1 MB", false},
		{"/slow.png", "could not fetch", true},
	} {
		ctx, cancel := context.Background(), func() {}
		if c.timeout {
			ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
		}
		icon, failed, err := iconFromURL(ctx, srv.Client(), srv.URL+c.path, "My Relay", pass)
		cancel()
		if err != nil || !strings.Contains(failed, c.why) || !strings.Contains(read(icon), ">MR</text>") {
			t.Errorf("%s: %q %q %v, want the letters MR and %q", c.path, read(icon), failed, err, c.why)
		}
	}
	// none typed: the letters, with nothing to say
	if icon, failed, err := iconFromURL(context.Background(), srv.Client(), " ", "My Relay", pass); err != nil || failed != "" || !strings.Contains(read(icon), ">MR</text>") {
		t.Errorf("no address: %q %q %v", icon, failed, err)
	}
	// the guard: only a public https address is fetched, and with no name
	// the letters are the base URL's site's
	for _, raw := range []string{"http://example.com/icon.png", srv.URL + "/icon.png", "https://localhost/icon.png", "https://user@example.com/i.png"} {
		icon, failed, err := IconFromURL(context.Background(), raw, "", "https://api.kiwi.dev/v1")
		if err != nil || !strings.Contains(failed, "not an https address") || !strings.Contains(read(icon), ">Ki</text>") {
			t.Errorf("%s: %q %q %v, want it refused and the letters Ki", raw, read(icon), failed, err)
		}
	}
}

// An address that answers with a web page is the vendor's website, and its
// site's icon is kept (big fish on Discord: https://www.deepseek.com typed
// into the Image URL box failed as "not a picture").
func TestIconFromWebsite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="4"/></svg>`)
	page := `<!DOCTYPE html><html><head><title>Vendor</title><link rel="icon" type="image/svg+xml" href="/brand.svg"></head><body>hi</body></html>`
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.Host, "jump.test"):
			// a site that sends its visitors to another host
			http.Redirect(rw, r, "http://lan.test"+r.Host[strings.LastIndex(r.Host, ":"):]+"/", http.StatusFound)
		case r.URL.Path == "/brand.svg":
			rw.Header().Set("Content-Type", "image/svg+xml")
			rw.Write(svg)
		case r.URL.Path == "/", r.URL.Path == "/zh":
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			rw.Write([]byte(page))
		case r.URL.Path == "/untyped":
			// a page sent as something else: told by its bytes
			rw.Header().Set("Content-Type", "application/octet-stream")
			rw.Write([]byte(page))
		default:
			http.NotFound(rw, r)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, srv.Listener.Addr().String())
	}}}
	var checked []string
	pass := func(s string) (string, error) { checked = append(checked, s); return s, nil }
	stored := func(icon string) {
		t.Helper()
		b, err := os.ReadFile(IconFile(strings.TrimPrefix(icon, iconPrefix)))
		if err != nil || string(b) != string(svg) {
			t.Errorf("stored %q: %q %v, want the site's SVG", icon, b, err)
		}
	}

	// the home page, a page under it and one sent with the wrong type all
	// give the icon the site's home page names
	for _, path := range []string{"/", "/zh", "/untyped"} {
		checked = nil
		icon, failed, err := iconFromURL(context.Background(), c, "http://www.vendor.test"+port+path, "Vendor", pass)
		if err != nil || failed != "" {
			t.Fatalf("%s: %q %q %v", path, icon, failed, err)
		}
		stored(icon)
		// the origin and the icon's own address were vetted before they
		// were fetched, as the typed address was
		if want := []string{"http://www.vendor.test" + port + path, "http://www.vendor.test" + port + "/", "http://www.vendor.test" + port + "/brand.svg"}; !reflect.DeepEqual(checked, want) {
			t.Errorf("%s: vetted %q, want %q", path, checked, want)
		}
	}

	// a site that redirects elsewhere: the origin judged is where the page
	// came from, and one the check refuses is never asked for its icon
	refuse := func(s string) (string, error) {
		if strings.Contains(s, "lan.test") {
			return "", errors.New("not public")
		}
		return s, nil
	}
	icon, failed, err := iconFromURL(context.Background(), c, "http://jump.test"+port+"/", "Vendor", refuse)
	if err != nil || !strings.Contains(failed, "lan.test") || !strings.Contains(failed, "not an https address") {
		t.Errorf("a redirect to a refused host: %q %q %v", icon, failed, err)
	}

	// a site typed without https:// is asked for at its https address
	checked = nil
	iconFromURL(context.Background(), c, "www.deepseek.com", "DeepSeek", func(s string) (string, error) {
		checked = append(checked, s)
		return "", errors.New("stop here")
	})
	if !reflect.DeepEqual(checked, []string{"https://www.deepseek.com"}) {
		t.Errorf("a bare site name was vetted as %q, want https://www.deepseek.com", checked)
	}
}

// The pictures a home page names come best first (gaubeebangeel on X):
// the <head>'s before the body's, an SVG first, then the smallest at least
// 64px, then smaller ones, then those of no known size; every address is
// resolved against the page it was found on.
func TestPageIcons(t *testing.T) {
	pages := map[string]string{
		"/head/": `<html><head><link rel="icon" sizes="16x16" href="/head16.png"></head>` +
			`<body><link rel="icon" type="image/svg+xml" href="/body.svg"><link rel="apple-touch-icon" href="/body-touch.png"></body></html>`,
		"/svg/": `<head><link rel="icon" sizes="64x64" href="/64.png"><link rel="icon" href="/mark.SVG?v=2">` +
			`<link rel="icon" sizes="any" type="image/svg+xml" href="/typed"></head>`,
		"/size/": `<head><link rel="icon" sizes="16x16" href="/16.png"><link rel="icon" sizes="32x32" href="/32.png">` +
			`<link rel="shortcut icon" href="/favicon.ico"><link rel="apple-touch-icon" href="/touch.png">` +
			`<link rel="icon" sizes="192x192" href="/192.png"><link rel="icon" href="/android-chrome-128x128.png">` +
			`<link rel="icon" sizes="16x16 48X48" href="/multi.ico"><link rel="icon" sizes="96x96" href="/96.png"></head>`,
		"/rel/en/": `<head><link rel="icon" href="icon.png"><link rel=icon href=../up.png sizes=32x32>` +
			`<link rel="apple-touch-icon" href="//cdn.test/t.png"><link rel="icon" href="https://abs.test/a.png" sizes="16x16"></head>`,
		"/none/": `<!DOCTYPE html><html><head><title>none</title><link rel="stylesheet" href="/s.css"><link rel="mask-icon" href="/m.svg"></head><body>hi</body></html>`,
		// github.com's, literally: an attribute ending in href is not the href
		"/github/": `<link rel="alternate icon" class="js-site-favicon" type="image/png" href="https://github.githubassets.com/favicons/favicon.png">` + "\n" +
			`<link rel="icon" class="js-site-favicon" type="image/svg+xml" href="https://github.githubassets.com/favicons/favicon.svg" data-base-href="https://github.githubassets.com/favicons/favicon">`,
		"/comment/": `<head><!-- <link rel="icon" href="/old.svg"> --><link rel="icon" href="/new.png"></head>`,
		"/late/":    `<head>` + strings.Repeat("<meta name=x content=y>", (pageMax+1024)/23) + `<link rel="icon" href="/late.png"></head>`,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		if p, ok := pages[r.URL.Path]; ok {
			rw.Write([]byte(p))
			return
		}
		http.NotFound(rw, r)
	})
	mux.HandleFunc("/rel/{$}", func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, "/rel/en/", http.StatusFound) // a page that moved: hrefs are its new address's
	})
	// a page that never ends: its head is read, the rest left
	mux.HandleFunc("/endless/", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(`<html><head><link rel="icon" href="/endless.png"></head><body>`))
		chunk := []byte(strings.Repeat("<p>more</p>", 1000))
		for r.Context().Err() == nil {
			if _, err := rw.Write(chunk); err != nil {
				return
			}
		}
	})
	// a page that stops coming: what arrived is read once the wait is over
	mux.HandleFunc("/stall/", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(`<html><head><link rel="icon" href="/early.png">`))
		rw.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer func(w time.Duration) { pageWait = w }(pageWait)
	pageWait = 2 * time.Second

	for path, want := range map[string][]string{
		"/head":    {"/head16.png", "/body.svg", "/body-touch.png"},
		"/svg":     {"/mark.SVG?v=2", "/typed", "/64.png"},
		"/size":    {"/96.png", "/android-chrome-128x128.png", "/touch.png", "/192.png", "/multi.ico", "/32.png", "/16.png", "/favicon.ico"},
		"/rel":     {"http://cdn.test/t.png", "/rel/up.png", "https://abs.test/a.png", "/rel/en/icon.png"},
		"/none":    nil,
		"/comment": {"/new.png"},
		"/github":  {"https://github.githubassets.com/favicons/favicon.svg", "https://github.githubassets.com/favicons/favicon.png"},
		"/late":    nil, // past pageMax
		"/missing": nil, // 404
	} {
		var full []string
		for _, w := range want {
			if strings.HasPrefix(w, "/") {
				w = srv.URL + w
			}
			full = append(full, w)
		}
		if got := pageIcons(context.Background(), srv.Client(), srv.URL+path); !slices.Equal(got, full) {
			t.Errorf("%s:\n got %q\nwant %q", path, got, full)
		}
	}
	start := time.Now()
	if got := pageIcons(context.Background(), srv.Client(), srv.URL+"/endless"); !reflect.DeepEqual(got, []string{srv.URL + "/endless.png"}) {
		t.Errorf("an endless page: %q", got)
	}
	if took := time.Since(start); took >= pageWait {
		t.Errorf("an endless page was read until the wait ran out (%v)", took)
	}
	start = time.Now()
	if got := pageIcons(context.Background(), srv.Client(), srv.URL+"/stall"); !reflect.DeepEqual(got, []string{srv.URL + "/early.png"}) {
		t.Errorf("a stalled page: %q", got)
	}
	if took := time.Since(start); took < pageWait || took > pageWait+20*time.Second {
		t.Errorf("a stalled page took %v, want the wait of %v", took, pageWait)
	}
}
