package gui

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	xhtml "golang.org/x/net/html"
)

// pagePlugins writes plugins.json with the example page plugin
// (testdata/page-plugin), on, and a copy of it switched off; it answers
// their specs.
func pagePlugins(t *testing.T) (on, off string) {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".local", "share"))
	t.Setenv("MAGPIE_BUN", "")
	t.Setenv("PATH", "")
	copyDir := func(to string) {
		t.Helper()
		err := filepath.WalkDir("testdata/page-plugin", func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel("testdata/page-plugin", p)
			if d.IsDir() {
				return os.MkdirAll(filepath.Join(to, rel), 0o755)
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(to, rel), b, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	on, off = filepath.Join(h, "src", "glance"), filepath.Join(h, "src", "glance-off")
	copyDir(on)
	copyDir(off)
	// a file of the plugin's own, but out of its page's folder, and one out
	// of the plugin, which a link in the page's folder points to
	if err := os.WriteFile(filepath.Join(h, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h, "secret.txt"), filepath.Join(on, "page", "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"plugins": []map[string]any{{"spec": on}, {"spec": off, "off": true}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return on, off
}

func pageMux() http.Handler {
	mux := http.NewServeMux()
	pluginPageRoutes(mux, false)
	mux.HandleFunc("GET /api/state", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, map[string]string{"secret": "the window's"})
	})
	return noFramedAPI(mux)
}

func do(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// A plugin's page's files are served by a token of this run, with a policy
// that keeps it to its own folder and off the network; nothing outside its
// page's folder is served, nor anything of a plugin switched off, nor
// anything by a token made up.
func TestPluginPageServedShutIn(t *testing.T) {
	on, off := pagePlugins(t)
	h := pageMux()
	var pages []pluginPage
	w := do(h, httptest.NewRequest("GET", "/api/plugin-pages", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &pages); err != nil || len(pages) != 1 {
		t.Fatalf("pages: %s %v", w.Body, err)
	}
	p := pages[0]
	if p.Spec != on || p.Key != "plugin-magpie-usage-glance" || p.Title != "Usage glance" || len(p.Reads) != 1 || p.Reads[0] != "usage:summary" {
		t.Fatalf("page %+v", p)
	}
	tok := strings.Split(strings.TrimPrefix(p.URL, pluginPagePrefix), "/")[0]
	r := httptest.NewRequest("GET", p.URL, nil)
	r.Host = "127.0.0.1:3437"
	w = do(h, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Usage glance") {
		t.Fatalf("the page: %d %s", w.Code, w.Body)
	}
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"sandbox allow-scripts", "default-src 'none'", "connect-src 'none'", "script-src https://127.0.0.1:3437" + pluginPagePrefix + tok + "/ http://127.0.0.1:3437" + pluginPagePrefix + tok + "/;", "form-action 'none'", "frame-src 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("policy %q has no %q", csp, want)
		}
	}
	if strings.Contains(csp, "allow-same-origin") || strings.Contains(csp, "'unsafe-eval'") {
		t.Errorf("policy %q lets the page out", csp)
	}
	// the sandboxed frame is an origin of its own: a resource policy of
	// same-origin or same-site blocks the page's own scripts and styles
	if c := w.Header().Get("Cross-Origin-Resource-Policy"); c != "" && c != "cross-origin" {
		t.Errorf("Cross-Origin-Resource-Policy %q keeps the page from its own files", c)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("no nosniff")
	}
	if w := do(h, httptest.NewRequest("GET", pluginPagePrefix+tok+"/"+pluginBridgePath, nil)); w.Code != 200 || !strings.Contains(w.Body.String(), "postMessage") {
		t.Errorf("the bridge: %d", w.Code)
	}
	// out of the page's folder, through a link, by another token
	for _, path := range []string{
		pluginPagePrefix + tok + "/../package.json",
		pluginPagePrefix + tok + "/link.txt",
		pluginPagePrefix + pageToken(off) + "/index.html",
		pluginPagePrefix + strings.Repeat("0", 32) + "/index.html",
		pluginPagePrefix + tok,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path = path
		w := httptest.NewRecorder()
		servePluginPage(w, r, false)
		if w.Code == 200 || strings.Contains(w.Body.String(), "SECRET") || strings.Contains(w.Body.String(), `"name"`) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

// What a page didn't declare it reads is refused by the server too, not
// only by the window; a page sets its own options and no other plugin's.
func TestPluginPageReadsWhatItDeclared(t *testing.T) {
	on, off := pagePlugins(t)
	h := pageMux()
	post := func(path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		return do(h, r)
	}
	spec, _ := json.Marshal(on)
	if w := post("/api/plugin-pages/read", `{"spec":`+string(spec)+`,"read":"providers:list"}`); w.Code != http.StatusForbidden {
		t.Errorf("an undeclared read: %d %s", w.Code, w.Body)
	}
	w := post("/api/plugin-pages/read", `{"spec":`+string(spec)+`,"read":"usage:summary","params":{"period":"today"}}`)
	var sum map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sum) != nil || sum["period"] != "today" {
		t.Errorf("a declared read: %d %s", w.Code, w.Body)
	}
	for _, k := range []string{"callerKeys", "accounts", "sessions", "providerKeys"} {
		if _, ok := sum[k]; ok {
			t.Errorf("usage:summary gave the page %s", k)
		}
	}
	offSpec, _ := json.Marshal(off)
	if w := post("/api/plugin-pages/read", `{"spec":`+string(offSpec)+`,"read":"usage:summary"}`); w.Code == 200 {
		t.Errorf("a plugin switched off read: %d", w.Code)
	}
	if w := post("/api/plugin-pages/options", `{"spec":`+string(spec)+`,"options":{"hideCost":true}}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"hideCost":true`) {
		t.Fatalf("options set: %d %s", w.Code, w.Body)
	}
	// the first set's time, moved an hour on: the second set is refused
	// however long the first one took to answer on a busy machine
	pageSets.Lock()
	_, ok := pageSets.at[on]
	pageSets.at[on] = time.Now().Add(time.Hour)
	pageSets.Unlock()
	t.Cleanup(func() {
		pageSets.Lock()
		delete(pageSets.at, on)
		pageSets.Unlock()
	})
	if !ok {
		t.Error("the first set left no time in the limiter")
	}
	if w := post("/api/plugin-pages/options", `{"spec":`+string(spec)+`,"options":{"hideCost":false}}`); w.Code != http.StatusTooManyRequests {
		t.Errorf("a second set within the second: %d", w.Code)
	}
	if w := post("/api/plugin-pages/options", `{"spec":`+string(spec)+`}`); !strings.Contains(w.Body.String(), `"hideCost":true`) {
		t.Errorf("options get: %s", w.Body)
	}
	if w := post("/api/plugin-pages/options", `{"spec":`+string(offSpec)+`,"options":{"x":1}}`); w.Code == 200 {
		t.Errorf("another plugin's options set: %d", w.Code)
	}
	// a key of this run's own: the limiter is package state, and the
	// last call leaves "t0 + 2s" in it for the next -count round. One
	// held t0: two time.Now() calls can be a second apart under load
	key := "x" + time.Now().String()
	t0 := time.Now()
	if !pageSetAllowed(key, t0) || pageSetAllowed(key, t0.Add(500*time.Millisecond)) || !pageSetAllowed(key, t0.Add(2*time.Second)) {
		t.Error("pageSetAllowed")
	}
}

func TestPluginPageUsageSummaryMergesModelsBeforeTop20(t *testing.T) {
	sandboxHome(t)
	at := time.Now()
	add := func(provider, model string, input, output int) {
		cost := 0.125
		usage.Append(usage.Record{Time: at, Agent: "opencode", Provider: provider, Model: model,
			Input: input, Output: output, Source: usage.SourceReported, OwnCost: &cost, Status: 200})
	}
	// Each of these rows is smaller than every other model, but together
	// they have more calls than either model with the same token total.
	for i := range 22 {
		add(fmt.Sprintf("relay-%02d", i), "shared-model", 2, 3)
	}
	add("relay-00", "largest-model", 111, 0)
	add("relay-00", "a-tied-model", 110, 0)
	add("relay-00", "z-tied-model", 0, 110)
	for i := range 18 {
		add("relay-00", fmt.Sprintf("other-model-%02d", i), 100-i, 0)
	}

	v, err := pageRead("usage:summary", map[string]any{"period": "7d"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	writeJSON(w, v)
	type model struct {
		Model  string  `json:"model"`
		Calls  int     `json:"calls"`
		Input  int     `json:"input"`
		Output int     `json:"output"`
		Cost   float64 `json:"cost"`
	}
	var got struct {
		Calls  int     `json:"calls"`
		Models []model `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Calls != 43 || len(got.Models) != 20 {
		t.Fatalf("summary has %d calls and %d models, want 43 calls and 20 models", got.Calls, len(got.Models))
	}
	want := model{Model: "shared-model", Calls: 22, Input: 44, Output: 66, Cost: 2.75}
	if got.Models[1] != want {
		t.Fatalf("second model = %+v, want %+v", got.Models[1], want)
	}
	order := []string{"largest-model", "shared-model", "a-tied-model", "z-tied-model"}
	for i := range 16 {
		order = append(order, fmt.Sprintf("other-model-%02d", i))
	}
	for i, name := range order {
		if got.Models[i].Model != name {
			t.Errorf("model %d = %q, want %q", i, got.Models[i].Model, name)
		}
	}
}

// A page whose plugin has a part for the host too has the host up before
// its HTML is served: Magiczerowxy/magpie-chat's page sends its frame to
// the chat server that part starts, and with the host stopped (after a
// Restart, nothing else asking) WebKit left the frame on "connecting…"
// for good (guesssssssswhat on X). A page-only plugin starts no host,
// nor does any other file of the page, and a host slower than
// pageHostWait doesn't hold the page past it.
func TestPluginPageStartsItsHost(t *testing.T) {
	on, _ := pagePlugins(t)
	hosted := filepath.Join(filepath.Dir(on), "chat")
	if err := os.CopyFS(hosted, os.DirFS("testdata/page-plugin")); err != nil {
		t.Fatal(err)
	}
	pkg := `{"name": "page-chat", "main": "./index.mjs", "magpie": {"page": {"title": "Chat", "file": "page/index.html", "service": {"port": 3477}}}}`
	if err := os.WriteFile(filepath.Join(hosted, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hosted, "index.mjs"), []byte("export default {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"plugins": []map[string]any{{"spec": on}, {"spec": hosted}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	warmed := 0
	hold := make(chan struct{})
	warmHost = func(ctx context.Context) error {
		mu.Lock()
		warmed++
		mu.Unlock()
		<-hold
		return nil
	}
	t.Cleanup(func() { warmHost = plugin.Warm })
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return warmed
	}

	pages := pluginPages()
	if len(pages) != 2 {
		t.Fatalf("pages: %+v", pages)
	}
	glance, chat := pages[0], pages[1]
	h := pageMux()
	// the page-only plugin's page: no host
	if w := do(h, httptest.NewRequest("GET", glance.URL, nil)); w.Code != 200 || count() != 0 {
		t.Fatalf("a page-only plugin's page: %d, host started %d times", w.Code, count())
	}
	// the hosted plugin's page waits for its host
	served := make(chan *httptest.ResponseRecorder, 1)
	go func() { served <- do(h, httptest.NewRequest("GET", chat.URL, nil)) }()
	for deadline := time.Now().Add(5 * time.Second); count() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("opening the hosted plugin's page didn't start its host")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case w := <-served:
		t.Fatalf("the page was served (%d) before its host was up", w.Code)
	case <-time.After(50 * time.Millisecond):
	}
	close(hold)
	if w := <-served; w.Code != 200 || !strings.Contains(w.Body.String(), "Usage glance") {
		t.Fatalf("the hosted page: %d %s", w.Code, w.Body)
	}
	// its other files ask nothing of the host
	n := count()
	tok := strings.Split(strings.TrimPrefix(chat.URL, pluginPagePrefix), "/")[0]
	for _, f := range []string{"style.css", "app.js", pluginBridgePath} {
		if w := do(h, httptest.NewRequest("GET", pluginPagePrefix+tok+"/"+f, nil)); w.Code != 200 || count() != n {
			t.Errorf("%s: %d, host started %d times", f, w.Code, count()-n)
		}
	}
	// a host that never comes up holds the page pageHostWait, no longer
	stuck := make(chan struct{})
	defer close(stuck)
	warmHost = func(ctx context.Context) error { <-stuck; return nil }
	old := pageHostWait
	pageHostWait = 100 * time.Millisecond
	t.Cleanup(func() { pageHostWait = old })
	start := time.Now()
	if w := do(h, httptest.NewRequest("GET", chat.URL, nil)); w.Code != 200 {
		t.Fatalf("the page with its host stuck: %d", w.Code)
	}
	if d := time.Since(start); d < 100*time.Millisecond || d > 3*time.Second {
		t.Errorf("the page with its host stuck waited %v; want pageHostWait (100ms)", d)
	}
}

// TestPluginPageNotHeldByItsHost: only a page that needs its plugin's
// part for the host waits for it. All of them did, up to pageHostWait, so
// after a start of magpie a page that only reads what the part writes
// beside it (WorkBuddy Plus's) opened blank for as long (AXmake110 on X).
// The part is started all the same.
func TestPluginPageNotHeldByItsHost(t *testing.T) {
	on, _ := pagePlugins(t)
	dir := filepath.Join(filepath.Dir(on), "plus")
	if err := os.CopyFS(dir, os.DirFS("testdata/page-plugin")); err != nil {
		t.Fatal(err)
	}
	write := func(rel, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"name": "page-plus", "main": "./index.mjs", "magpie": {"page": {"title": "Plus", "file": "page/index.html"}, "panels": [{"slot": "usage", "title": "Plus", "file": "page/index.html"}]}}`)
	write("index.mjs", "export default {}\n")
	b, _ := json.Marshal(map[string]any{"plugins": []map[string]any{{"spec": dir}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	warmed := make(chan struct{}, 8)
	hold := make(chan struct{})
	warmHost = func(ctx context.Context) error { warmed <- struct{}{}; <-hold; return nil }
	old := pageHostWait
	pageHostWait = 200 * time.Millisecond
	t.Cleanup(func() { warmHost, pageHostWait = plugin.Warm, old; close(hold) })

	pages, panels := windowParts()
	if len(pages) != 1 || len(panels) != 1 {
		t.Fatalf("pages %+v, panels %+v", pages, panels)
	}
	h := pageMux()
	// held reports whether the entry at u waited for the host, which every
	// open of it starts
	held := func(u string) bool {
		t.Helper()
		start := time.Now()
		if w := do(h, httptest.NewRequest("GET", u, nil)); w.Code != 200 || !strings.Contains(w.Body.String(), "Usage glance") {
			t.Fatalf("%s: %d %s", u, w.Code, w.Body)
		}
		d := time.Since(start)
		select {
		case <-warmed:
		case <-time.After(5 * time.Second):
			t.Fatal("the page didn't start its host")
		}
		return d >= pageHostWait
	}
	// a wait is as long as the test says; only a page served at once is
	// under it, so a slow machine is let try again
	atOnce := func(what, u string) {
		t.Helper()
		for i := 0; held(u); i++ {
			if i == 4 {
				t.Errorf("%s waited for its host", what)
				return
			}
		}
	}
	atOnce("a page that needs no host", pages[0].URL)
	atOnce("a panel that needs no host", panels[0].URL)

	html, err := os.ReadFile(filepath.Join(dir, "page", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	// an address in a text sends nobody there, nor does a link of its own
	write("page/i18n.js", "const words = {bad: \"127.0.0.1:3439 doesn't answer\"};\n")
	atOnce("a page that names an address in a text", pages[0].URL)
	write("page/i18n.js", "const at = location.href; if (location.hash == \"#a\") history.back(); location.reload();\n")
	atOnce("a page that reloads itself", pages[0].URL)
	write("page/i18n.js", "document.querySelector(\"a\").onclick = () => { location.href = \"more.html\"; };\n")
	atOnce("a page that goes to another file of its own", pages[0].URL)

	for name, src := range map[string]string{
		"replace": "location.replace(\"http://127.0.0.1:\" + port + \"/\");\n",
		"assign":  "window.location.assign(`http://localhost:${port}/`);\n",
		"href":    "location.href = \"http://[::1]:3477/\";\n",
		"set":     "location = 'http://127.0.0.1:3477/';\n",
	} {
		write("page/i18n.js", src)
		if !held(pages[0].URL) {
			t.Errorf("%s: a page that goes to a server here was served before its host", name)
		}
	}
	write("page/i18n.js", "\n")
	atOnce("the page as it was", pages[0].URL)

	// the data its part writes, named in the HTML
	entry := filepath.Join(dir, "page", "index.html")
	write("page/index.html", strings.Replace(string(html), "<script", "<script src=\"data.js\"></script><script", 1))
	if !held(pages[0].URL) {
		t.Error("the page was served before the data it reads was written")
	}
	write("page/data.js", "globalThis.DATA = 1;\n")
	st, err := os.Stat(entry)
	if err != nil {
		t.Fatal(err)
	}
	stamp := func(d time.Duration) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(dir, "page", "data.js"), st.ModTime().Add(d), st.ModTime().Add(d)); err != nil {
			t.Fatal(err)
		}
	}
	stamp(5 * time.Second) // unpacked with the page
	atOnce("a page whose data came with it", pages[0].URL)
	stamp(time.Hour) // its part's last run
	if !held(pages[0].URL) {
		t.Error("the page was served with its last run's data")
	}
	stamp(5 * time.Second)

	// a service the plugin declares runs in the part, for a panel too
	write("package.json", `{"name": "page-plus", "main": "./index.mjs", "magpie": {"page": {"title": "Plus", "file": "page/index.html", "service": {"port": 3477}}, "panels": [{"slot": "usage", "title": "Plus", "file": "page/index.html"}]}}`)
	pages, panels = windowParts()
	if len(pages) != 1 || len(panels) != 1 {
		t.Fatalf("with a service: pages %+v, panels %+v", pages, panels)
	}
	if !held(pages[0].URL) {
		t.Error("a page with a service was served before its host")
	}
	if !held(panels[0].URL) {
		t.Error("a panel whose plugin has a service was served before its host")
	}
}

// The desktop window's /api has no key: what keeps a plugin's page off it
// is that every way a sandboxed frame can ask is turned away, a fetch
// (Origin: null), a frame of /api, another site's page; the window's own
// requests, and a link opened from elsewhere, go on.
func TestPluginPageNoAPI(t *testing.T) {
	pagePlugins(t)
	h := pageMux()
	ask := func(set map[string]string) int {
		r := httptest.NewRequest("GET", "/api/state", nil)
		for k, v := range set {
			r.Header.Set(k, v)
		}
		return do(h, r).Code
	}
	for _, c := range []map[string]string{
		{"Origin": "null"},
		{"Origin": "null", "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"},
		{"Sec-Fetch-Dest": "iframe", "Sec-Fetch-Site": "same-origin"},
		{"Sec-Fetch-Dest": "image", "Sec-Fetch-Site": "cross-site"},
		{"Sec-Fetch-Dest": "script", "Sec-Fetch-Site": "cross-site"},
	} {
		if code := ask(c); code != http.StatusForbidden {
			t.Errorf("%v: %d", c, code)
		}
	}
	// the window's own handler, not only this test's
	r := httptest.NewRequest("GET", "/api/plugin-pages", nil)
	r.Header.Set("Origin", "null")
	if w := do(Handler(nil, nil), r); w.Code != http.StatusForbidden {
		t.Errorf("the window's /api to a sandboxed frame: %d", w.Code)
	}
	for _, c := range []map[string]string{
		{},
		{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Dest": "empty", "Origin": "http://127.0.0.1:3437"},
		{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Dest": "document"},
	} {
		if code := ask(c); code != 200 {
			t.Errorf("%v: %d", c, code)
		}
	}
}

// magpie web's guard lets a page's files through without the cookie a
// sandboxed frame never sends, and only those: a made-up token is served
// nothing, and the rest of the page still wants the key.
func TestPluginPageWebGuard(t *testing.T) {
	pagePlugins(t)
	g := webGuard("magpie_web_1", "key", "", nil, pageMux())
	var pages []pluginPage
	_ = json.Unmarshal(do(pageMux(), httptest.NewRequest("GET", "/api/plugin-pages", nil)).Body.Bytes(), &pages)
	if len(pages) != 1 {
		t.Fatal("no page")
	}
	if w := do(g, httptest.NewRequest("GET", pages[0].URL, nil)); w.Code != 200 {
		t.Errorf("the page's file without the cookie: %d", w.Code)
	}
	if w := do(g, httptest.NewRequest("GET", pluginPagePrefix+strings.Repeat("a", 32)+"/index.html", nil)); w.Code != 404 {
		t.Errorf("a made-up token: %d", w.Code)
	}
	if w := do(g, httptest.NewRequest("GET", "/api/plugin-pages", nil)); w.Code != http.StatusUnauthorized {
		t.Errorf("/api without the cookie: %d", w.Code)
	}
}

// A page's actions (magpie.actions) come with it to the window, one that
// names no title by the page's own in each language; a plugin switched
// off adds no item to any menu.
func TestPluginPageActions(t *testing.T) {
	on, off := pagePlugins(t)
	for _, dir := range []string{on, off} {
		pkg := `{"name":"magpie-usage-glance","magpie":{"page":{"title":"Usage glance","titles":{"zh":"用量速览"},"file":"page/index.html"},
			"actions":[{"id":"check","menu":"provider","title":"Check balance","titles":{"ja":"残高を確認"}},{"id":"logs","menu":"agent"}]}}`
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var pages []pluginPage
	w := do(pageMux(), httptest.NewRequest("GET", "/api/plugin-pages", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &pages); err != nil || len(pages) != 1 {
		t.Fatalf("pages: %s %v", w.Body, err)
	}
	a := pages[0].Actions
	if len(a) != 2 || a[0].ID != "check" || a[0].Menu != "provider" || a[0].Title != "Check balance" || a[0].Titles["ja"] != "残高を確認" {
		t.Fatalf("actions %+v", a)
	}
	if a[1].ID != "logs" || a[1].Menu != "agent" || a[1].Title != "Usage glance" || a[1].Titles["zh"] != "用量速览" {
		t.Errorf("an action with no title: %+v, want the page's", a[1])
	}
}

// Behind a reverse proxy that doesn't pass the browser's Host on (nginx's
// default proxy_pass), the Host magpie sees is its own address. The page's
// policy then named an address the browser never used, so every script and
// style was refused and the page drew as bare HTML (xuanwo on X, Day card).
// The window names the address the browser used in the frame's address.
func TestPluginPagePolicyBehindProxyHost(t *testing.T) {
	pagePlugins(t)
	h := pageMux()
	var pages []pluginPage
	w := do(h, httptest.NewRequest("GET", "/api/plugin-pages", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &pages); err != nil || len(pages) != 1 {
		t.Fatalf("pages: %s %v", w.Body, err)
	}
	tok := strings.Split(strings.TrimPrefix(pages[0].URL, pluginPagePrefix), "/")[0]
	csp := func(origin string) string {
		r := httptest.NewRequest("GET", pages[0].URL+"?"+pageOriginParam+"="+url.QueryEscape(origin), nil)
		r.Host = "127.0.0.1:3437"
		return do(h, r).Header().Get("Content-Security-Policy")
	}
	named := "https://proxy.example.com/_magpie/plugin/" + tok + "/"
	if p := csp("https://proxy.example.com"); !strings.Contains(p, "script-src https://127.0.0.1:3437/_magpie/plugin/"+tok+"/ http://127.0.0.1:3437/_magpie/plugin/"+tok+"/ "+named+";") ||
		!strings.Contains(p, "style-src https://127.0.0.1:3437/_magpie/plugin/"+tok+"/ http://127.0.0.1:3437/_magpie/plugin/"+tok+"/ "+named+" 'unsafe-inline'") {
		t.Fatalf("the proxy's address isn't named: %s", p)
	}
	// nothing but a plain http(s) host is carried into a policy
	for _, bad := range []string{"", "https://x.example; script-src */", "https://u:p@x.example/", "ftp://x.example/", "https://x.example,y.example/", "javascript:alert(1)"} {
		p := csp(bad)
		if strings.Contains(p, "x.example") || strings.Contains(p, "*") || strings.Contains(p, "alert") {
			t.Fatalf("origin %q reached the policy: %s", bad, p)
		}
	}
	// the Host's own address is named once
	if p := csp("http://127.0.0.1:3437"); strings.Count(p, "127.0.0.1:3437/_magpie/plugin/"+tok+"/") != 10 {
		t.Fatalf("the Host's address twice: %s", p)
	}
}

// Behind a proxy that signs readers in by cookie (Cloudflare Access), a
// page's sandboxed frame sends no cookie for its stylesheet and scripts,
// and the proxy turns them away. In magpie web the page comes as one
// document, its scripts allowed by hash (xuanwo on X, Day card).
func TestPluginPageWebComesAsOneDocument(t *testing.T) {
	on, _ := pagePlugins(t)
	dir := filepath.Join(on, "page")
	html := `<!doctype html><link rel="stylesheet" href="s.css"><script src="_magpie/bridge.js"></script><script src="a.js"></script><script src="b.js" defer></script><script src="https://x.example/c.js"></script><body><p id=p></p></body>`
	for name, body := range map[string]string{"index.html": html, "s.css": "p{color:red}", "a.js": "window.A=1", "b.js": "window.B=document.getElementById('p')"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// the proxy: no cookie, no file
	proxy := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			c, _ := r.Cookie("CF_Authorization")
			sub := r.URL.Path != "" && !strings.HasSuffix(r.URL.Path, "/index.html")
			if sub && c == nil {
				http.Redirect(rw, r, "https://team.cloudflareaccess.com/cdn-cgi/access/login", http.StatusFound)
				return
			}
			next.ServeHTTP(rw, r)
		})
	}
	mux := http.NewServeMux()
	pluginPageRoutes(mux, true)
	var pages []pluginPage
	_ = json.Unmarshal(do(mux, httptest.NewRequest("GET", "/api/plugin-pages", nil)).Body.Bytes(), &pages)
	w := do(proxy(mux), httptest.NewRequest("GET", pages[0].URL, nil))
	body := w.Body.String()
	if w.Code != 200 || strings.Contains(body, `src="a.js"`) || strings.Contains(body, `href="s.css"`) {
		t.Fatalf("the files aren't in the page: %d %s", w.Code, body)
	}
	if !strings.Contains(body, "window.A=1") || !strings.Contains(body, "p{color:red}") || !strings.Contains(body, "__magpieInlined") || !strings.Contains(body, `src="https://x.example/c.js"`) {
		t.Errorf("the page: %s", body)
	}
	if strings.Index(body, "window.B=") < strings.Index(body, "<p id=p>") {
		t.Errorf("a deferred script runs before the page is read: %s", body)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if n := strings.Count(csp, "'sha256-"); n != 3 || !strings.Contains(csp, "data:") {
		t.Errorf("hashes of the three scripts: %s", csp)
	}
	// each hash is the sha256 of the exact bytes between the tags, as served
	inl := regexp.MustCompile(`(?s)<script>(.*?)</script>`)
	got := inl.FindAllStringSubmatch(body, -1)
	if len(got) != 3 {
		t.Fatalf("inline scripts: %d in %s", len(got), body)
	}
	for _, m := range got {
		sum := sha256.Sum256([]byte(m[1]))
		if h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(csp, h) {
			t.Errorf("served script %q has hash %s, not in the policy: %s", m[1], h, csp)
		}
	}
	// not in a browser (the desktop window): files as they are
	mux = http.NewServeMux()
	pluginPageRoutes(mux, false)
	if b := do(mux, httptest.NewRequest("GET", pages[0].URL, nil)).Body.String(); !strings.Contains(b, `src="a.js"`) {
		t.Errorf("the window's page was rewritten: %s", b)
	}
}

// CSP hashes a script's text as the HTML parser hands it over, and the
// parser turns CRLF and a lone CR into LF: a page whose scripts were saved
// with Windows line endings had every one of them blocked in magpie web
// (m0eaki on X, the magpie-compress-core page and its usage panel). Each
// hash is checked against the text a real HTML parser reads from the page.
func TestPluginPageScriptHashIsOfParsedText(t *testing.T) {
	on, _ := pagePlugins(t)
	dir := filepath.Join(on, "page")
	html := "<!doctype html>\r\n<script src=\"_magpie/bridge.js\"></script>\r\n<script src=\"view.js\"></script>\r\n<script src=\"ui.js\"></script>\r\n<script src=\"lf.js\"></script>\r\n<script src=\"nul.js\"></script>\r\n<body></body>\r\n"
	for name, body := range map[string]string{
		"index.html": html,
		"view.js":    "// view\r\nwindow.V = `a\r\nb`;\r\n",
		"ui.js":      "window.U = 1;\r// lone CR\rwindow.U2 = 2;\r\n\r",
		"lf.js":      "window.L = 1;\n",
		"nul.js":     "window.N = '\x00';\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	pluginPageRoutes(mux, true)
	var pages []pluginPage
	_ = json.Unmarshal(do(mux, httptest.NewRequest("GET", "/api/plugin-pages", nil)).Body.Bytes(), &pages)
	w := do(mux, httptest.NewRequest("GET", pages[0].URL, nil))
	body, csp := w.Body.String(), w.Header().Get("Content-Security-Policy")
	if w.Code != 200 {
		t.Fatalf("page: %d %s", w.Code, body)
	}
	doc, err := xhtml.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "script" && n.FirstChild != nil {
			texts = append(texts, n.FirstChild.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(texts) != 4 {
		t.Errorf("inline scripts: %d, want the bridge, view.js, ui.js and lf.js", len(texts))
	}
	for _, s := range texts {
		sum := sha256.Sum256([]byte(s))
		if h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(csp, h) {
			t.Errorf("parsed script %.60q has hash %s, not in the policy", s, h)
		}
	}
	if n := strings.Count(csp, "'sha256-"); n != 4 {
		t.Errorf("hashes: %d in %s", n, csp)
	}
	// the served bytes are the parsed text: no CR is left in a script
	if strings.Contains(body, "window.V = `a\r\n") || strings.Contains(body, "window.U = 1;\r") {
		t.Error("a CR was served in a script")
	}
	// a NUL, which the parser replaces, stays a reference
	if !strings.Contains(body, `src="nul.js"`) {
		t.Error("a script with a NUL was written in")
	}
}
