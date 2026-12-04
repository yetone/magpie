package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

const (
	readerSpec = "@acme/opencode-crawl-search@1.0.0"
	readerID   = "crawl-search:crawl"
)

// readerPlugged has plugins.json list a plugin whose search API reads
// pages too (reads), added with a key, as the host notes it after a load.
func readerPlugged(t *testing.T, reads bool) {
	t.Helper()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	r := ""
	if reads {
		r = `,"reads":true`
	}
	write("plugins.json", `{"plugins":[{"spec":"`+readerSpec+`"}]}`)
	write("plugin-searches.json", `{"`+readerSpec+`":[{"id":"crawl","name":"Crawl","keysURL":"https://crawl.example/keys"`+r+`}]}`)
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: readerID, Key: "spent-key-0001,good-key-0003"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(forgetSearchKeys)
}

// pickReader saves Settings' Read pages with.
func pickReader(t *testing.T, vendor string) {
	t.Helper()
	s := settings.Load()
	s.PageReader = vendor
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// fakeReader stands in for the plugin's read hook, noting each URL it was
// handed; answer decides what it gives back for a key.
func fakeReader(t *testing.T, answer func(key, page string) (plugin.ReadPage, error)) *[]string {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	was, wasAs := runPluginRead, runPluginReadAs
	t.Cleanup(func() { runPluginRead, runPluginReadAs = was, wasAs })
	runPluginRead = func(_ context.Context, spec, id, page, key, _ string) (plugin.ReadPage, error) {
		mu.Lock()
		asked = append(asked, key+" "+page)
		mu.Unlock()
		if spec != readerSpec || id != "crawl" {
			t.Errorf("asked %s %s", spec, id)
		}
		return answer(key, page)
	}
	runPluginReadAs = func(context.Context, string, string, string, string) (plugin.ReadPage, error) {
		t.Error("an API with keys was asked as an account")
		return plugin.ReadPage{}, errors.New("no")
	}
	return &asked
}

// publicNames has docs.example resolve to a public address, and
// intranet.test to one on the user's network.
func publicNames(t *testing.T) {
	t.Helper()
	was := lookupIP
	t.Cleanup(func() { lookupIP = was })
	lookupIP = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "docs.example":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		case "intranet.test":
			return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
}

// siteAt has magpie's own fetch reach srv whatever the URL's host, and
// says whether it was reached.
func siteAt(t *testing.T, body string) *bool {
	t.Helper()
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	was := webFetchClient
	t.Cleanup(func() { webFetchClient = was })
	webFetchClient = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}}
	return &hit
}

// iwinux on Discord: web_fetch read pages only with magpie's own fetch. A
// search API a plugin gives that reads pages too reads them when the
// user picks it in Settings' Read pages with: asked with its keys in
// turn, a refused one resting, the page it read cut as magpie's own is,
// and each ask a web_fetch row of the request log. magpie's own fetch
// isn't asked.
func TestPageReaderReadsWhenChosen(t *testing.T) {
	fresh(t)
	publicNames(t)
	hit := siteAt(t, "magpie's own fetch")
	readerPlugged(t, true)
	pickReader(t, readerID)
	asked := fakeReader(t, func(key, page string) (plugin.ReadPage, error) {
		if key == "spent-key-0001" {
			return plugin.ReadPage{}, plugin.SearchRefused{Status: 402, Msg: "no credit left on " + key}
		}
		return plugin.ReadPage{Title: " Crawled ", URL: page + "#moved", Text: strings.Repeat("abcdefghij", 30)}, nil
	})
	h := lanGuard(New().Handler())
	got, isErr := fetchText_(t, h, fetchCall("http://docs.example/page", `,"max_chars":100`))
	if isErr || !strings.HasPrefix(got, "URL: http://docs.example/page#moved\nTitle: Crawled\n\n"+strings.Repeat("abcdefghij", 10)) ||
		!strings.Contains(got, "call web_fetch with offset=100") {
		t.Fatalf("read %v %q", isErr, got)
	}
	if *hit {
		t.Error("magpie's own fetch read the page too")
	}
	if len(*asked) != 2 || (*asked)[0] != "spent-key-0001 http://docs.example/page" || (*asked)[1] != "good-key-0003 http://docs.example/page" {
		t.Fatalf("asked %q", *asked)
	}
	// the refused key rests: the next read starts from the other
	*asked = nil
	if _, isErr := fetchText_(t, h, fetchCall("http://docs.example/other", "")); isErr || len(*asked) != 1 || !strings.HasPrefix((*asked)[0], "good-key-0003") {
		t.Fatalf("after the refusal: %v %q", isErr, *asked)
	}
	rows, _ := searchRows(t)
	if len(rows) != 3 || rows[0].Kind != "web_fetch" || rows[0].Requested != "Crawl" || rows[0].Status != 402 || rows[1].Status != 200 || rows[2].Kind != "web_fetch" {
		t.Fatalf("log %+v", rows)
	}
	for _, r := range rows {
		if strings.Contains(r.Error, "spent-key-0001") || r.ProviderKeyName == "spent-key-0001" {
			t.Errorf("a row says the key: %+v", r)
		}
	}
}

// When the reader fails, reads no text or isn't answering, magpie's own
// fetch reads the page, and what the agent gets is that.
func TestPageReaderFallsBackToOwnFetch(t *testing.T) {
	fresh(t)
	publicNames(t)
	hit := siteAt(t, "read by magpie")
	readerPlugged(t, true)
	pickReader(t, readerID)
	for _, fail := range []func() (plugin.ReadPage, error){
		func() (plugin.ReadPage, error) { return plugin.ReadPage{}, errors.New("the crawler broke") },
		func() (plugin.ReadPage, error) { return plugin.ReadPage{Title: "empty", Text: "  \n"}, nil },
		func() (plugin.ReadPage, error) {
			return plugin.ReadPage{}, plugin.SearchRefused{Status: 401, Msg: "bad key"}
		},
	} {
		*hit = false
		asked := fakeReader(t, func(string, string) (plugin.ReadPage, error) { return fail() })
		got, isErr := fetchText_(t, lanGuard(New().Handler()), fetchCall("http://docs.example/page", ""))
		if isErr || !strings.HasSuffix(got, "\n\nread by magpie") || !*hit || len(*asked) == 0 {
			t.Fatalf("fell back: %v %q hit %v asked %q", isErr, got, *hit, *asked)
		}
		forgetSearchKeys()
	}
}

// A URL at this computer, the user's network or the cloud's metadata
// address, or a name that resolves to one, is never handed to the plugin
// (and so to its vendor): magpie's own fetch judges it, and refuses it.
// A name that doesn't resolve isn't handed on either.
func TestPageReaderNeverGetsPrivateURL(t *testing.T) {
	fresh(t)
	publicNames(t)
	readerPlugged(t, true)
	pickReader(t, readerID)
	asked := fakeReader(t, func(_, page string) (plugin.ReadPage, error) {
		return plugin.ReadPage{Text: "leaked " + page}, nil
	})
	was := lookupIP
	lookupIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
		if host == "nowhere.test" {
			return nil, errors.New("no such host")
		}
		return was(ctx, host)
	}
	h := lanGuard(New().Handler())
	for _, u := range []string{"http://localhost:8080/", "http://127.0.0.1/admin", "http://intranet.test/", "http://169.254.169.254/latest/meta-data/",
		"http://[::1]/", "http://192.168.1.1/", "http://[::ffff:10.0.0.1]/", "http://nowhere.test/"} {
		got, _ := fetchText_(t, h, fetchCall(u, ""))
		if strings.Contains(got, "leaked") {
			t.Fatalf("%s: %q", u, got)
		}
	}
	if len(*asked) != 0 {
		t.Fatalf("the plugin was handed %q", *asked)
	}
	// the guard is what keeps them back: a public page does reach it
	if got, _ := fetchText_(t, h, fetchCall("http://docs.example/", "")); !strings.Contains(got, "leaked http://docs.example/") {
		t.Fatalf("public page: %q", got)
	}
}

// With Read pages with left at magpie's own fetch, as it starts, or set
// to an API that doesn't read pages, the plugin is never asked: web_fetch
// reads as before.
func TestPageReaderDefaultUnchanged(t *testing.T) {
	for _, c := range []struct {
		name   string
		reads  bool
		reader string
	}{{"default", true, ""}, {"an API that doesn't read", false, readerID}, {"an API not added", true, "nobody:none"}} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			publicNames(t)
			hit := siteAt(t, "read by magpie")
			readerPlugged(t, c.reads)
			pickReader(t, c.reader)
			asked := fakeReader(t, func(string, string) (plugin.ReadPage, error) { return plugin.ReadPage{Text: "the plugin"}, nil })
			got, isErr := fetchText_(t, lanGuard(New().Handler()), fetchCall("http://docs.example/page", ""))
			if isErr || !strings.HasSuffix(got, "read by magpie") || !*hit || len(*asked) != 0 {
				t.Fatalf("%v %q hit %v asked %q", isErr, got, *hit, *asked)
			}
			if rows, _ := searchRows(t); len(rows) != 0 {
				t.Fatalf("rows %+v", rows)
			}
		})
	}
}
