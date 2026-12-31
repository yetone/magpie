package gui

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A community plugin's own page in magpie's window (P4 of
// docs/subsystems/plugin-runtime.md): package.json's magpie.page, shown in
// a sandboxed frame (pluginpages.js), and its panels in magpie's own pages
// (magpie.panels, P5), each in a frame of its own shut in the same way.
// Their files are served under
// pluginPagePrefix and a token only this run of magpie hands out, with a
// policy that lets the page load nothing but its own files and reach
// nothing over the network; it has no way to magpie's /api (apiFramed, appPageOnly),
// and what it may read of magpie's it asks the window for, which asks
// /api/plugin-pages/read for the reads its package declared.

// pluginPagePrefix is where a plugin's page's files are served:
// pluginPagePrefix + token + "/" + the file's path in the page's folder.
const pluginPagePrefix = "/_magpie/plugin/"

// pluginBridgePath is the window's side of the page's messages, served
// beside every page's files: a page loads it as
// <script src="_magpie/bridge.js">.
const pluginBridgePath = "_magpie/bridge.js"

//go:embed pagebridge.js
var pageBridgeJS []byte

// pageSecret keys this run's tokens: a token from an earlier run, or one
// made up, serves nothing.
var pageSecret = func() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}()

func pageToken(spec string) string {
	m := hmac.New(sha256.New, pageSecret)
	m.Write([]byte(spec))
	return hex.EncodeToString(m.Sum(nil)[:16])
}

// pluginPage is a plugin's page, of a plugin that is on.
type pluginPage struct {
	Spec  string `json:"spec"`
	Name  string `json:"name"`  // its package's
	Key   string `json:"key"`   // the window's page key
	Title string `json:"title"` // the page's, or the package's magpie.name or short name
	// Titles are its title by the window's language (plugin.PageSpec)
	Titles map[string]string `json:"titles,omitempty"`
	URL    string            `json:"url"` // the page, under pluginPagePrefix
	Icon   string            `json:"icon,omitempty"`
	// Replaces is the built-in page whose place it takes: the first
	// plugin's in plugins.json's order to ask for it
	Replaces string   `json:"replaces,omitempty"`
	Reads    []string `json:"reads"` // what it may read, of plugin.PageReads
	// Actions are its items in magpie's menus (plugin.ActionSpec); each
	// opens this page
	Actions []pluginAction `json:"actions,omitempty"`
	// Service is where a browser reaches the page's local service
	// (plugin.ServiceSpec) through this server, relative to the page's own
	// address: only on a page served to a browser (servePageService)
	Service string `json:"service,omitempty"`
	// KeepAlive keeps its frame while the reader is on another page
	// (plugin.PageSpec); else the window lets it go after a while hidden
	KeepAlive bool `json:"keepAlive,omitempty"`
	token     string
	dir       string
	file      string // its HTML, relative to dir, with forward slashes
	hosted    bool   // its plugin has a part for the host too (pageHost)
	service   *plugin.ServiceSpec
	options   map[string]any // its plugin's, as plugins.json keeps them
}

// pluginAction is an item a plugin's page adds to one of magpie's menus.
type pluginAction struct {
	ID     string            `json:"id"`
	Menu   string            `json:"menu"`  // of plugin.ActionMenus
	Title  string            `json:"title"` // its own, or its page's
	Titles map[string]string `json:"titles,omitempty"`
}

// pluginPanel is a panel a plugin that is on adds to one of magpie's own
// pages (plugin.PanelSlots).
type pluginPanel struct {
	Spec   string            `json:"spec"`
	Name   string            `json:"name"`  // its package's
	Key    string            `json:"key"`   // the panel's, among every plugin's
	Slot   string            `json:"slot"`  // the page it is in
	Title  string            `json:"title"` // the panel's, or the package's magpie.name or short name
	Titles map[string]string `json:"titles,omitempty"`
	URL    string            `json:"url"`   // the panel, under pluginPagePrefix
	Reads  []string          `json:"reads"` // what it may read, of plugin.PageReads
	// Providers are, for a provider panel of a plugin that gives
	// providers, the ids magpie knows them by: its panels are in their
	// editors only. A plugin that gives none has its panels in every
	// provider's editor. Marvis's first-line panel was in every provider's
	// editor, Kimi's among them, and in none of Marvis's own (11-21).
	Providers []string `json:"providers,omitempty"`
	token     string
	dir       string
	file      string
	hosted    bool
	service   *plugin.ServiceSpec // its plugin's page's
}

// pageKeyChars are what a window page's key can't have
var pageKeyChars = strings.NewReplacer("@", "", "/", "-", ".", "-", "_", "-", " ", "-")

// windowParts are the pages and the panels of the plugins that are on, in
// plugins.json's order. A plugin switched off has none: its files aren't
// served.
func windowParts() (pages []pluginPage, panels []pluginPanel) {
	seen := map[string]bool{}
	replaced := map[string]bool{}
	// the providers each plugin gave when last listed, read once and only
	// when a panel is a provider's
	var gives map[string][]string
	providersOf := func(spec string) []string {
		if gives == nil {
			gives = map[string][]string{}
			ps, _ := plugin.Listed()
			for _, pp := range ps {
				gives[pp.Spec] = append(gives[pp.Spec], provider.PluginID(pp.ID))
			}
		}
		return gives[spec]
	}
	l := plugin.Load()
	// a service another plugin's shares a port with runs on one of its own
	moved := plugin.MovedServices(l)
	for _, e := range l.Plugins {
		if e.Off {
			continue
		}
		w, only := plugin.Window(plugin.Target(e.Spec))
		if w == nil {
			continue
		}
		name := plugin.PackageName(e.Spec)
		key := "plugin-" + strings.Trim(pageKeyChars.Replace(strings.ToLower(plugin.ShortName(name))), "-")
		key = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
				return r
			}
			return -1
		}, key)
		for k, n := key, 2; seen[key]; n++ {
			key = fmt.Sprintf("%s-%d", k, n)
		}
		seen[key] = true
		reads := w.Reads
		if reads == nil {
			reads = []string{}
		}
		if spec := w.Page; spec != nil {
			tok := pageToken(e.Spec)
			rel, _ := filepath.Rel(spec.Dir, spec.File)
			p := pluginPage{Spec: e.Spec, Name: name, Key: key, Title: spec.Title, Titles: spec.Titles, Reads: reads, token: tok, dir: spec.Dir,
				URL: pluginPagePrefix + tok + "/" + filepath.ToSlash(rel), file: filepath.ToSlash(rel), hosted: !only, options: moved[e.Spec].Apply(e.Options), KeepAlive: spec.KeepAlive}
			if !only {
				p.service = spec.Service
			}
			if p.Title == "" {
				p.Title = cmp.Or(plugin.InstalledName(e.Spec), plugin.ShortName(name))
			}
			if spec.Icon != "" {
				p.Icon = pluginPagePrefix + tok + "/" + spec.Icon
			}
			if r := spec.Replaces; r != "" && !replaced[r] {
				replaced[r] = true
				p.Replaces = r
			}
			for _, a := range w.Actions {
				act := pluginAction{ID: a.ID, Menu: a.Menu, Title: a.Title, Titles: a.Titles}
				// one that names no title is the page's own, in each language
				if act.Title == "" {
					act.Title, act.Titles = p.Title, p.Titles
				}
				p.Actions = append(p.Actions, act)
			}
			pages = append(pages, p)
		}
		for i, spec := range w.Panels {
			tok := pageToken(e.Spec + "\x00panel\x00" + strconv.Itoa(i))
			rel, _ := filepath.Rel(spec.Dir, spec.File)
			p := pluginPanel{Spec: e.Spec, Name: name, Key: fmt.Sprintf("%s-%d", key, i), Slot: spec.Slot, Title: spec.Title, Titles: spec.Titles, Reads: reads,
				token: tok, dir: spec.Dir, URL: pluginPagePrefix + tok + "/" + filepath.ToSlash(rel), file: filepath.ToSlash(rel), hosted: !only}
			if p.Title == "" {
				p.Title = cmp.Or(plugin.InstalledName(e.Spec), plugin.ShortName(name))
			}
			if w.Page != nil && !only {
				p.service = w.Page.Service
			}
			if p.Slot == "provider" {
				p.Providers = providersOf(e.Spec)
			}
			panels = append(panels, p)
		}
	}
	return pages, panels
}

// pluginPages are the pages of the plugins that are on.
func pluginPages() []pluginPage {
	pages, _ := windowParts()
	return pages
}

// windowOf is a plugin that is on and adds a page or a panel to the
// window: its package's name and the reads it declared.
func windowOf(spec string) (name string, reads []string, ok bool) {
	pages, panels := windowParts()
	for _, p := range pages {
		if p.Spec == spec {
			return p.Name, p.Reads, true
		}
	}
	for _, p := range panels {
		if p.Spec == spec {
			return p.Name, p.Reads, true
		}
	}
	return "", nil, false
}

// pagePolicy is what a plugin's page may load and reach: its own files,
// inline styles, data: pictures, and nothing over the network. sandbox
// keeps a page opened by itself (not in the window's frame) as shut in as
// the frame keeps it.
func pagePolicy(r *http.Request, tok string, hashes ...string) string {
	own := "'self'"
	if r.Host != "" {
		// the page's own folder: not the window's files, nor /api
		own = strings.Join(ownSources(r, pluginPagePrefix+tok+"/"), " ")
	}
	return strings.Join([]string{
		"sandbox allow-scripts",
		"default-src 'none'",
		"script-src " + strings.Join(append([]string{own}, hashes...), " "),
		"style-src " + own + " 'unsafe-inline'",
		"img-src " + own + " data:",
		"font-src " + own,
		"media-src " + own,
		"connect-src 'none'",
		"frame-src 'none'",
		"worker-src 'none'",
		"object-src 'none'",
		"form-action 'none'",
		"base-uri 'none'",
		"frame-ancestors 'self'",
	}, "; ")
}

// ownSources are the sources, with their scheme, that name path on the
// address r came to. A sandboxed frame's origin is opaque, and a source
// with no scheme takes its scheme from that origin: iOS Safari (iOS 18.7)
// matched the scheme-less host/path to nothing and never asked for a
// page's scripts, so the page was broken at 10s (#4198, orinsid and
// YangHonghang). Chromium, and the newer WebKit Playwright runs, take
// the scheme from the URL loaded, which is why only the iPhone failed.
//
// The desktop window names its own transport (ownWindow): wails://, or
// http:// on Windows (#2501). A browser's page (magpie web) can come over
// http or https, directly or through a proxy that ends TLS before magpie
// (nginx, Cloudflare), and nothing magpie trusts says which, so both are
// named: the same host, port and folder either way, and an https page
// can't load http:// files anyway (mixed content).
func ownSources(r *http.Request, path string) []string {
	if scheme, _ := r.Context().Value(windowSchemeKey{}).(string); scheme != "" {
		return []string{scheme + "://" + r.Host + path}
	}
	own := []string{"https://" + r.Host + path, "http://" + r.Host + path}
	// A reverse proxy that doesn't pass the browser's Host on (nginx's
	// proxy_pass does not) leaves r.Host as magpie's own address, which
	// names nothing the browser asked for: every script and style of the
	// page was refused and it drew as bare HTML (xuanwo on X, Day card).
	// The window that framed the page is on the address the browser used,
	// and says so in the frame's address (pageOriginParam): the frame
	// sends no Referer.
	if o := browserOrigin(r); o != "" && o != "https://"+r.Host && o != "http://"+r.Host {
		own = append(own, o+path)
	}
	return own
}

// pageOriginParam is the query a window adds to its frame's address: the
// origin the window itself is on (pluginpages.js).
const pageOriginParam = "_o"

// browserOrigin is the scheme and host the browser reached this server
// at, from the frame's address, or "" when it names none
// (or anything but a plain http(s) host and port, which a policy can't be
// trusted to carry).
func browserOrigin(r *http.Request) string {
	u, err := url.Parse(r.URL.Query().Get(pageOriginParam))
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	for _, c := range u.Host {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(".-:[]", c)) {
			return ""
		}
	}
	return u.Scheme + "://" + u.Host
}

// pageHostWait is how long a page's HTML waits for its plugin's host,
// short of the window's 10 seconds for the page to say hello
// (pluginpages.js's HELLO_MS).
var pageHostWait = 7 * time.Second

// warmHost starts the plugin host if it isn't up; tests replace it.
var warmHost = plugin.Warm

// pageHost has the plugin host up for a page whose plugin has a part for
// it too, waiting pageHostWait at most. Such a page can be the way into
// a service that part runs: Magiczerowxy/magpie-chat's page sends its
// frame to the chat server its host part starts. The host starts only on
// a call, and every Restart (a plugin installed, updated or set, a Bun
// update) stops it until the next one, so with no other plugin asking,
// the page went to a server that wasn't there: Chromium shows its
// connection error, and WebKit (the Mac's and Linux's window) leaves the
// frame on the page's own "connecting…" for good. The host starts in the
// background under its own two minutes, as every caller's does, so a
// slow one isn't cut off when the page stops waiting.
//
// Only a page that needs the part waits for it (wait, pageNeedsHost).
func pageHost(ctx context.Context, wait bool) {
	done := make(chan struct{})
	warm := warmHost // read here: the start can outlive the page's wait
	go func() {
		defer close(done)
		c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := warm(c); err != nil {
			log.Printf("plugin page: starting the plugin host: %v", err)
		}
	}()
	if !wait {
		return
	}
	t := time.NewTimer(pageHostWait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	case <-ctx.Done():
	}
}

// pageNeedsHost reports whether the page (or the panel) entry of dir is
// no use before its plugin's part for the host is up. Every page of such
// a plugin used to wait, so for the seconds a start of magpie takes to
// bring the host up they all opened blank, though most only read files
// the part writes beside them (AXmake110 on X). One does wait when:
//   - it names a service (magpie.page.service);
//   - it names none and sends its frame to this computer itself, as
//     cty1735/magpie-select-translate's does: a file of its folder has
//     both a loopback address and a change of location;
//   - its HTML names a script the part writes: one that isn't there yet
//     (the first start after an install or an update), or that is newer
//     than the HTML by more than an install takes. Read at once it would
//     be the last run's, and a page that reads it from a tag doesn't ask
//     again.
//
// A folder that can't be read, or is too big to look through, waits too.
func pageNeedsHost(dir, entry string, service *plugin.ServiceSpec) bool {
	if service != nil {
		return true
	}
	file, ok := plugin.FileIn(dir, entry)
	if !ok {
		return false // nothing to serve
	}
	html, err := os.ReadFile(file)
	if err != nil {
		return true
	}
	of, err := os.Stat(file)
	if err != nil {
		return true
	}
	for _, m := range inlineScript.FindAllStringSubmatch(string(html), -1) {
		ref, ok := localRef(m[2] + m[3])
		if !ok || ref == pluginBridgePath {
			continue
		}
		script, ok := plugin.FileIn(dir, ref)
		if !ok {
			return true
		}
		if st, err := os.Stat(script); err != nil || st.ModTime().Sub(of.ModTime()) > time.Minute {
			return true
		}
	}
	files, err := os.ReadDir(filepath.Dir(file))
	if err != nil {
		return true
	}
	size := 0
	for _, f := range files {
		if ext := strings.ToLower(filepath.Ext(f.Name())); ext != ".html" && ext != ".htm" && ext != ".js" && ext != ".mjs" {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(filepath.Dir(filepath.FromSlash(entry)), f.Name()))
		name, ok := plugin.FileIn(dir, rel)
		if !ok {
			continue
		}
		st, err := os.Stat(name)
		if err != nil {
			return true
		}
		if size += int(st.Size()); size > maxInlinePage {
			return true
		}
		b, err := os.ReadFile(name)
		if err != nil {
			return true
		}
		if src := string(b); pageLoopback.MatchString(src) && pageGoes.MatchString(src) {
			return true
		}
	}
	return false
}

var (
	pageLoopback = lazyre.New(`(?m)127\.0\.0\.1|\[::1\]|(?:^|[^.\w-])localhost`)
	pageGoes     = lazyre.New(`\blocation\s*(?:\.\s*href\s*)?=[^=]|\blocation\s*\.\s*(?:replace|assign)\s*\(`)
)

// servePluginPage serves a file of a plugin's page, by its token, and on
// a page served to a browser (web) the page's local service too.
func servePluginPage(rw http.ResponseWriter, r *http.Request, web bool) {
	rest := strings.TrimPrefix(r.URL.Path, pluginPagePrefix)
	tok, rel, ok := strings.Cut(rest, "/")
	if !ok || len(tok) != 32 {
		http.NotFound(rw, r)
		return
	}
	// the page's or the panel's folder, by its token
	dir, entry, hosted := "", "", false
	var service *plugin.ServiceSpec
	var page *pluginPage
	pages, panels := windowParts()
	for i, p := range pages {
		if hmac.Equal([]byte(p.token), []byte(tok)) {
			dir, entry, hosted, service = p.dir, p.file, p.hosted, p.service
			page = &pages[i]
		}
	}
	// the service's paths are never a file of the page's
	if strings.HasPrefix(rel, pageServicePath) {
		if !web || page == nil || page.servicePort() == 0 {
			http.NotFound(rw, r)
			return
		}
		servePageService(rw, r, page, tok)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	for _, p := range panels {
		if hmac.Equal([]byte(p.token), []byte(tok)) {
			dir, entry, hosted, service = p.dir, p.file, p.hosted, p.service
		}
	}
	if dir == "" {
		http.NotFound(rw, r)
		return
	}
	// the page itself, of a plugin with a part for the host: that part is
	// started, and is up before a page that needs it (pageHost)
	if hosted && rel == entry {
		pageHost(r.Context(), pageNeedsHost(dir, entry, service))
	}
	h := rw.Header()
	// A page in a browser comes as one document (pageinline.go): its
	// sandboxed frame sends no cookie for its files, which a proxy that
	// signs readers in by cookie turns away.
	if web && rel == entry && isHTML(rel) {
		if file, ok := plugin.FileIn(dir, rel); ok {
			b, err := os.ReadFile(file)
			if err != nil {
				http.NotFound(rw, r)
				return
			}
			doc, hashes := inlinePage(b, dir)
			h.Set("Content-Security-Policy", pagePolicy(r, tok, append(hashes, "data:")...))
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Cache-Control", "no-cache")
			h.Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(rw, r, "index.html", time.Time{}, strings.NewReader(string(doc)))
			return
		}
	}
	h.Set("Content-Security-Policy", pagePolicy(r, tok))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// no Cross-Origin-Resource-Policy: to the page's sandboxed frame, an
	// origin of its own, its own files are another origin's, and
	// same-origin (or same-site) would block every one of them
	h.Set("Cache-Control", "no-cache")
	if rel == pluginBridgePath {
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		http.ServeContent(rw, r, "bridge.js", time.Time{}, strings.NewReader(string(pageBridgeJS)))
		return
	}
	file, ok := plugin.FileIn(dir, rel)
	if !ok {
		http.NotFound(rw, r)
		return
	}
	// ServeContent, not ServeFile: ServeFile sends .../index.html to ./,
	// which a page's own links needn't follow.
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(rw, r)
		return
	}
	servedAs(rw, file)
	http.ServeContent(rw, r, filepath.Base(file), st.ModTime(), f)
}

// apiFramed is whether r is a request for /api that no page of the window's
// own makes: one from a sandboxed frame (Origin: null, which a plugin's
// page's fetch would send were its policy not to stop it), one that loads
// /api into a frame, or one another site's page sends. It is for a browser
// (magpie web). WebKit names none of these on a custom scheme's requests, so
// in the desktop window appPageOnly is what keeps such a page out.
func apiFramed(r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	if r.Header.Get("Origin") == "null" {
		return true
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "iframe", "frame", "embed", "object":
		return true
	}
	return r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.Header.Get("Sec-Fetch-Dest") != "document"
}

// keepAbsentPages is the sidebar order dragged to, order, with the pages
// of old it leaves out kept where they were, each after the page it
// followed. The sidebar sends every page it shows, so those are the pages
// of a plugin removed or turned off (chen on Discord): installed again or
// turned back on, it has its page back in its place, a drag made
// meanwhile or not.
func keepAbsentPages(old, order []string) []string {
	out := make([]string, 0, len(order)+len(old))
	for _, k := range order {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	after := -1 // where in out the last page of old that is there sits
	for _, k := range old {
		if i := slices.Index(out, k); i >= 0 {
			after = i
			continue
		}
		after++
		out = slices.Insert(out, after, k)
	}
	return out
}

// pluginPageRoutes are the routes of the plugins' pages and panels. web is
// whether the window is a browser's (isWeb): only there is a page's local
// service served through this server (servePageService), since only there
// can 127.0.0.1 be another computer than this one.
func pluginPageRoutes(mux *http.ServeMux, web bool) {
	mux.HandleFunc(pluginPagePrefix, func(rw http.ResponseWriter, r *http.Request) { servePluginPage(rw, r, web) })
	// a picture a page drew, to the clipboard or to Downloads (pageimage.go)
	pageImageRoutes(mux)
	mux.HandleFunc("GET /api/plugin-pages", func(rw http.ResponseWriter, r *http.Request) {
		out := pluginPages()
		if out == nil {
			out = []pluginPage{}
		}
		rank := map[string]int{}
		for i, k := range settings.Load().PluginPageOrder {
			rank[k] = i + 1
		}
		// the sidebar order the reader dragged; a page it doesn't name follows
		slices.SortStableFunc(out, func(a, b pluginPage) int {
			ra, rb := rank[a.Key], rank[b.Key]
			if ra == 0 {
				ra = len(rank) + 1
			}
			if rb == 0 {
				rb = len(rank) + 1
			}
			return ra - rb
		})
		for i := range out {
			if web && out[i].servicePort() > 0 {
				out[i].Service = strings.Repeat("../", strings.Count(out[i].file, "/")) + pageServicePath
			}
		}
		writeJSON(rw, out)
	})
	mux.HandleFunc("POST /api/plugin-pages/arrange", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Order []string }
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 64<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		s.PluginPageOrder = keepAbsentPages(s.PluginPageOrder, in.Order)
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	// the sidebar's Plugins group folded under its heading, or open
	// a sidebar group folded or opened under its heading (pluginfold.js):
	// Work, Models, Insights, Extend or Plugins, the last kept as before
	mux.HandleFunc("POST /api/nav/fold", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Group  string
			Folded *bool
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Folded == nil || !slices.Contains(navGroups, in.Group) {
			http.Error(rw, `send "group" (work, models, insights, extend or plugins) and "folded"`, http.StatusBadRequest)
			return
		}
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		if in.Group == "plugins" {
			s.PluginPagesFolded = *in.Folded
		} else {
			s.NavFolded = slices.DeleteFunc(s.NavFolded, func(g string) bool { return g == in.Group })
			if *in.Folded {
				s.NavFolded = append(s.NavFolded, in.Group)
			}
			if len(s.NavFolded) == 0 {
				s.NavFolded = nil
			}
		}
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	// the Plugins group's alone, what a window before nav/fold sends
	mux.HandleFunc("POST /api/plugin-pages/fold", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Folded *bool }
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Folded == nil {
			http.Error(rw, `send "folded"`, http.StatusBadRequest)
			return
		}
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		s.PluginPagesFolded = *in.Folded
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	mux.HandleFunc("GET /api/plugin-panels", func(rw http.ResponseWriter, r *http.Request) {
		_, out := windowParts()
		if out == nil {
			out = []pluginPanel{}
		}
		writeJSON(rw, out)
	})
	// what a page or a panel asked the window to read: only what its
	// package declared, and never a secret
	mux.HandleFunc("POST /api/plugin-pages/read", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Spec   string         `json:"spec"`
			Read   string         `json:"read"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 64<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		name, reads, ok := windowOf(in.Spec)
		if !ok {
			fail(rw, errors.New("no plugin page "+in.Spec))
			return
		}
		if !slices.Contains(reads, in.Read) {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(rw).Encode(map[string]string{"error": fmt.Sprintf("%s's package doesn't ask to read %q", name, in.Read)})
			return
		}
		v, err := pageRead(in.Read, in.Params)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// whether a page's local service keeps the desktop window out of its
	// frame (pageframed.go): asked once the page said hello
	mux.HandleFunc("POST /api/plugin-pages/framed", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Spec string `json:"spec"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 64<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		out := map[string]string{}
		if window := windowOrigin(r); window != nil && !web {
			for _, p := range pluginPages() {
				if p.Spec == in.Spec {
					if v := framedRefusal(r.Context(), &p, window); v != "" {
						out["refused"] = v
					}
					break
				}
			}
		}
		writeJSON(rw, out)
	})
	// a page's or a panel's own options, as plugins.json keeps them: no
	// other plugin's
	mux.HandleFunc("POST /api/plugin-pages/options", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Spec    string          `json:"spec"`
			Options json.RawMessage `json:"options"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, optionsBody)).Decode(&in); err != nil {
			fail(rw, optionsRead(err))
			return
		}
		if _, _, ok := windowOf(in.Spec); !ok {
			fail(rw, errors.New("no plugin page "+in.Spec))
			return
		}
		if len(in.Options) > 0 && string(in.Options) != "null" {
			var opts map[string]any
			if err := json.Unmarshal(in.Options, &opts); err != nil {
				fail(rw, errors.New("a page's options are an object"))
				return
			}
			// a page that sets them over and over would start the
			// host, every plugin's, again each time
			if !pageSetAllowed(in.Spec, time.Now()) {
				http.Error(rw, "a page sets its options once a second at most", http.StatusTooManyRequests)
				return
			}
			// the port magpie moved its service to, handed back as the
			// page was told it, is not one to keep: what plugins.json had
			// for it stays
			if m := plugin.MovedServices(plugin.Load())[in.Spec]; m != nil {
				if p, ok := opts[m.Option].(float64); ok && p == float64(m.Port) {
					delete(opts, m.Option)
					for _, e := range plugin.Load().Plugins {
						if v, had := e.Options[m.Option]; e.Spec == in.Spec && had {
							opts[m.Option] = v
						}
					}
				}
			}
			if err := plugin.SetPageOptions(in.Spec, opts); err != nil {
				fail(rw, err)
				return
			}
		}
		for _, e := range plugin.Load().Plugins {
			if e.Spec == in.Spec {
				// as the plugin runs with them: its service's port is the
				// one magpie moved it to, if it did
				opts := plugin.RunOptions(e.Spec, e.Options)
				if opts == nil {
					opts = map[string]any{}
				}
				writeJSON(rw, opts)
				return
			}
		}
		writeJSON(rw, map[string]any{})
	})
}

// optionsBody is how much a request that sets a plugin's options may
// carry: plugin.MaxOptions, and room for the rest of the request.
const optionsBody = plugin.MaxOptions + 64<<10

// optionsRead is a request's read error, the request one that sets a
// plugin's options: one cut off at optionsBody is options over the limit,
// said as such (413, options_too_large), never Go's "http: request body
// too large" (#5688).
func optionsRead(err error) error {
	var cut *http.MaxBytesError
	if errors.As(err, &cut) {
		return &plugin.OptionsTooLargeError{}
	}
	return err
}

var pageSets = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

// pageSetAllowed is whether spec's page may set its options now: a second
// after it last did.
func pageSetAllowed(spec string, now time.Time) bool {
	pageSets.Lock()
	defer pageSets.Unlock()
	if last, ok := pageSets.at[spec]; ok && now.Sub(last) < time.Second {
		return false
	}
	pageSets.at[spec] = now
	return true
}

// pageRead is one of plugin.PageReads.
func pageRead(read string, params map[string]any) (any, error) {
	switch read {
	case "providers:list":
		// a name, an id and the logo the Providers page draws each: no key,
		// no account, no address. The logo is a data: picture (pageIconOf),
		// a page's only kind, and none for a provider with no logo of its
		// own (chen on Discord: page-chat's model menu drew a letter for
		// every built-in logo, which its service can't read out of magpie)
		type prov struct {
			ID   string    `json:"id"`
			Name string    `json:"name"`
			Icon *pageIcon `json:"icon,omitempty"`
		}
		out := []prov{}
		icons := map[string]*pageIcon{}
		for _, p := range provider.All() {
			ic, seen := icons[p.Icon]
			if !seen {
				if got, ok := pageIconOf(p.Icon); ok {
					ic = &got
				}
				icons[p.Icon] = ic
			}
			out = append(out, prov{ID: p.ID, Name: p.Shown(), Icon: ic})
		}
		return out, nil
	case "usage:day":
		// one day, or a span of them, by agent and model (pageday.go)
		return pageDay(params)
	case "usage:summary":
		period := usage.Today
		if s, _ := params["period"].(string); s != "" {
			period = usage.Period(s)
		}
		if !slices.Contains([]usage.Period{usage.Today, usage.Week, usage.Month}, period) {
			return nil, fmt.Errorf("no period %q: today, 7d or 30d", period)
		}
		s := usage.Summarize(period)
		if usage.NotCounted(s.Calls) != nil {
			return nil, errPageUnread
		}
		type model struct {
			Model  string  `json:"model"`
			Calls  int     `json:"calls"`
			Input  int     `json:"input"`
			Output int     `json:"output"`
			Cost   float64 `json:"cost"`
		}
		// the totals and each model's, never a key's, an account's or a
		// session's
		out := struct {
			Period string    `json:"period"`
			Since  time.Time `json:"since"`
			Calls  int       `json:"calls"`
			Errors int       `json:"errors"`
			Input  int       `json:"input"`
			Output int       `json:"output"`
			Cache  int       `json:"cacheRead"`
			Cost   float64   `json:"cost"`
			Models []model   `json:"models"`
		}{Period: string(period), Since: s.Since, Calls: s.Calls, Errors: s.Errors, Input: s.Input, Output: s.Output, Cache: s.CacheRead, Cost: s.Cost, Models: []model{}}
		// The ledger groups by provider, model and endpoint. Combine every
		// row for the name the plugin sees before choosing the top 20.
		byName := make(map[string]model)
		for _, g := range s.Models {
			name := cmp.Or(g.Model, g.ID)
			m := byName[name]
			m.Model = name
			m.Calls += g.Calls
			m.Input += g.Input
			m.Output += g.Output
			m.Cost += g.Cost
			byName[name] = m
		}
		for _, m := range byName {
			out.Models = append(out.Models, m)
		}
		slices.SortFunc(out.Models, func(a, b model) int {
			if n := cmp.Compare(b.Input+b.Output, a.Input+a.Output); n != 0 {
				return n
			}
			if n := cmp.Compare(b.Calls, a.Calls); n != 0 {
				return n
			}
			return cmp.Compare(a.Model, b.Model)
		})
		out.Models = out.Models[:min(len(out.Models), 20)]
		return out, nil
	}
	return nil, fmt.Errorf("no read %q", read)
}

func isHTML(rel string) bool {
	ext := strings.ToLower(filepath.Ext(rel))
	return ext == ".html" || ext == ".htm"
}

// navGroups are the sidebar's groups a heading folds (index.html's
// data-gl, and Plugins)
var navGroups = []string{"work", "models", "insights", "extend", "plugins"}

// navFolded is what boot.js says is folded: the groups settings.json
// keeps, in the sidebar's order, a name it doesn't know left out
func navFolded(s settings.Settings) []string {
	var out []string
	for _, g := range navGroups {
		if g == "plugins" && s.PluginPagesFolded || g != "plugins" && slices.Contains(s.NavFolded, g) {
			out = append(out, g)
		}
	}
	return out
}
