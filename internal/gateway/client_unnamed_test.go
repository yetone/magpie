package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

const (
	chromeUA   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	electronUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) MyNotes/3.2.0 Chrome/134.0.6998.205 Electron/35.6.0 Safari/537.36"
)

// A request usage.AgentOf can only call "other" is named by what it says
// of itself: the name of the gateway key the user made for it, the
// Electron app its User-Agent names, the web page its Origin names
// (TJHHHH on Discord: 249 calls in one row named "other"). A library's
// User-Agent takes the key's name only. A name that would read as
// another's (a known agent, a library, magpie) is never taken, and a
// request named before (an agent's User-Agent or key) keeps its name.
func TestUnnamedClientNamed(t *testing.T) {
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "codex", Names: []string{"codex", "codex_cli_rs"}, UA: []string{"codex"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	key := func(name string) access.Identity { return access.Identity{KeyID: "k1", KeyName: name} }
	for _, c := range []struct {
		name, auth, ua, origin string
		hdr                    map[string]string
		who                    access.Identity
		want                   string
	}{
		{name: "no user agent, no key", want: "other"},
		{name: "a key of its own", who: key("Home Assistant"), want: "Home-Assistant"},
		{name: "a key named with separators", who: key(" n8n / prod #2 "), want: "n8n-prod-2"},
		{name: "a library under its key", ua: "python-httpx/0.27.0", who: key("Nightly report"), want: "Nightly-report"},
		{name: "a library without a key", ua: "python-httpx/0.27.0", want: "python-httpx"},
		{name: "a library from a page", ua: "OpenAI/JS 4.104.0", origin: "https://chat.example.com", want: "OpenAI"},
		{name: "an agent under a key", ua: "codex_cli_rs/0.40.0", who: key("Laptop"), want: "codex"},
		{name: "the agent's own token", auth: "Bearer " + TokenFor("alma"), who: key("Laptop"), want: "alma"},
		{name: "the sharing key magpie made", who: access.Identity{KeyID: "lan", KeyName: "Magpie", Default: true}, want: "other"},
		{name: "the browser extension's key", who: access.Identity{KeyID: "ext", KeyName: "Chrome", Browser: true}, want: "other"},
		{name: "a key named as a known agent", who: key("Codex"), want: "other"},
		{name: "a key named like a known agent", who: key("codex helper"), want: "other"},
		{name: "a key named as a library", who: key("curl"), want: "other"},
		{name: "a key named as magpie", who: key("magpie dev"), want: "other"},
		{name: "a key named other", who: key("Other"), want: "other"},
		{name: "a key of only separators", who: key(" / # "), want: "other"},
		{name: "an Electron app", ua: electronUA, want: "MyNotes"},
		{name: "an Electron app under a key", ua: electronUA, who: key("Work"), want: "Work"},
		{name: "an Electron app named as an agent", ua: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) codex/1.0.0 Chrome/134.0 Electron/35.6.0 Safari/537.36", want: "codex"},
		{name: "Chrome", ua: chromeUA, want: "other"},
		{name: "Edge", ua: chromeUA + " Edg/131.0.0.0", want: "other"},
		{name: "Firefox", ua: "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", want: "other"},
		{name: "Safari", ua: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15", want: "other"},
		{name: "a WeChat page", ua: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50(0x18003237) NetType/WIFI Language/zh_CN", want: "other"},
		{name: "a web page", ua: chromeUA, origin: "https://chat.example.com", want: "chat.example.com"},
		{name: "a web page without a User-Agent", origin: "https://Chat.Example.com.", want: "chat.example.com"},
		{name: "a dev server here", ua: chromeUA, origin: "http://localhost:5173", want: "localhost:5173"},
		{name: "a dev server on an address", ua: chromeUA, origin: "http://127.0.0.1:8080", want: "127.0.0.1:8080"},
		{name: "a dev server on IPv6", ua: chromeUA, origin: "http://[::1]:8080", want: "[::1]:8080"},
		{name: "a page under its key", ua: chromeUA, origin: "https://chat.example.com", who: key("Team chat"), want: "Team-chat"},
		{name: "magpie's own page", ua: chromeUA, origin: "http://127.0.0.1:3425", want: "other"},
		{name: "a sandboxed frame", ua: chromeUA, origin: "null", want: "other"},
		{name: "a Chrome or Edge extension", ua: chromeUA + " Edg/131.0.0.0", origin: "chrome-extension://bpoadfkcbjbfhfodiogcnhhhpibjhbnh", want: "extension-bpoadfkc"},
		{name: "another extension", ua: chromeUA, origin: "chrome-extension://aapbdbdomjkkjkaonfhkkikfgjllcleb", want: "extension-aapbdbdo"},
		{name: "a Firefox extension", ua: "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", origin: "moz-extension://5c2f8e41-90ab-4c1d-9e3a-7d16b0f2c8a4", want: "extension-5c2f8e41"},
		{name: "a Safari extension", origin: "safari-web-extension://E1F3A0C2-7B4D-4F59-9A0E-3C2D1B8F6A70", want: "extension-e1f3a0c2"},
		{name: "an extension under its key", ua: chromeUA, origin: "chrome-extension://bpoadfkcbjbfhfodiogcnhhhpibjhbnh", who: key("Translator"), want: "Translator"},
		{name: "magpie's own extension", ua: chromeUA, origin: "chrome-extension://dmlhojidlfnkgamkekjhacgkpanbkeko", want: "other"},
		{name: "an extension with no id", ua: chromeUA, origin: "chrome-extension://", want: "other"},
		{name: "an extension's id cut short", ua: chromeUA, origin: "chrome-extension://abc", want: "other"},
		{name: "an app's scheme", ua: chromeUA, origin: "app://obsidian.md", want: "other"},
		{name: "a webview under .localhost", ua: chromeUA, origin: "http://tauri.localhost", want: "other"},
		{name: "a page named as magpie", ua: chromeUA, origin: "https://magpie.example.com", want: "other"},

		// an app's name in OpenRouter's attribution headers (TJHHHH on
		// Discord: a local app's calls were still "other")
		{name: "an app's title, no User-Agent", hdr: map[string]string{"X-Title": "Local Chat"}, want: "Local-Chat"},
		{name: "an SDK's User-Agent keeps the library's name", ua: "OpenAI/JS 4.104.0", hdr: map[string]string{"X-Title": "Local Chat"}, want: "OpenAI"},
		{name: "httpx keeps the library's name", ua: "python-httpx/0.27.0", hdr: map[string]string{"X-Title": "Local Chat", "HTTP-Referer": "https://notes.example.com"}, want: "python-httpx"},
		{name: "an app's title in its web view", ua: chromeUA, origin: "tauri://localhost", hdr: map[string]string{"X-OpenRouter-Title": "Notes Pro"}, want: "Notes-Pro"},
		{name: "a title a web view sent encoded", ua: chromeUA, hdr: map[string]string{"X-Title": "%E6%88%91%E7%9A%84%E5%8A%A9%E6%89%8B"}, want: "我的助手"},
		{name: "a title over the Electron app", ua: electronUA, hdr: map[string]string{"X-Title": "Local Chat"}, want: "Local-Chat"},
		{name: "a title over an extension", ua: chromeUA, origin: "chrome-extension://bpoadfkcbjbfhfodiogcnhhhpibjhbnh", hdr: map[string]string{"X-Title": "Local Chat"}, want: "Local-Chat"},
		{name: "an app's site", ua: chromeUA, hdr: map[string]string{"HTTP-Referer": "https://notes.example.com/app"}, want: "notes.example.com"},
		{name: "an app's bare site", hdr: map[string]string{"HTTP-Referer": "notes.example.com"}, want: "notes.example.com"},
		{name: "an app's site on this computer", hdr: map[string]string{"HTTP-Referer": "http://localhost:5173/"}, want: "localhost:5173"},
		{name: "the title over the site", hdr: map[string]string{"X-Title": "Local Chat", "HTTP-Referer": "https://notes.example.com"}, want: "Local-Chat"},
		{name: "a title naming nothing, then the site", hdr: map[string]string{"X-Title": " ", "HTTP-Referer": "https://notes.example.com"}, want: "notes.example.com"},
		{name: "the key's name over the title", who: key("Work"), hdr: map[string]string{"X-Title": "Local Chat"}, want: "Work"},
		{name: "an agent's User-Agent over the title", ua: "codex_cli_rs/0.40.0", hdr: map[string]string{"X-Title": "Local Chat"}, want: "codex"},
		{name: "an app's own User-Agent over the title", ua: "LocalChat/1.2 (Macintosh)", hdr: map[string]string{"X-Title": "Other Name"}, want: "LocalChat"},
		{name: "a title naming a known agent", hdr: map[string]string{"X-Title": "Codex"}, want: "other"},
		{name: "a title naming magpie", hdr: map[string]string{"X-Title": "magpie"}, want: "other"},
		{name: "a title naming a library", hdr: map[string]string{"X-Title": "curl"}, want: "other"},
		{name: "a title of other", hdr: map[string]string{"X-Title": "other"}, want: "other"},
		{name: "a title that isn't text", hdr: map[string]string{"X-Title": "%ff%fe"}, want: "other"},
		{name: "a site of magpie's own address", hdr: map[string]string{"HTTP-Referer": "http://127.0.0.1:3425/"}, want: "other"},
		{name: "a site of a webview's name", hdr: map[string]string{"HTTP-Referer": "http://tauri.localhost/"}, want: "other"},
		{name: "a site that isn't one", hdr: map[string]string{"HTTP-Referer": "file:///Applications/App.app"}, want: "other"},
		{name: "an SDK in a web view, naming no app", ua: chromeUA, hdr: map[string]string{"X-Stainless-Lang": "js", "X-Stainless-Runtime": "browser:chrome", "X-Stainless-Package-Version": "4.104.0"}, want: "other"},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:3425/v1/chat/completions", nil)
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		if c.ua != "" {
			r.Header.Set("User-Agent", c.ua)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if c.who.KeyID != "" {
			r = r.WithContext(access.WithIdentity(r.Context(), c.who))
		}
		if got := agentOf(r); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// What a record keeps is read back through usage.AgentOf (reportedAs), up
// to a space or a "/": every name unnamedClient gives reads back as
// itself, so Usage's row is the name the request was given.
func TestUnnamedClientReadsBack(t *testing.T) {
	for _, in := range []string{"Home Assistant", "a/b\\c", "tab\tname", "日本語 キー", "x(y);z,w", "very long name " + strings.Repeat("a", 60), "localhost:5173", "[::1]:8080"} {
		n := clientWord(in)
		if n == "" {
			t.Errorf("%q: no name", in)
			continue
		}
		if back := usage.AgentOf(n); back != n {
			t.Errorf("%q: %q reads back as %q", in, n, back)
		}
		if len([]rune(n)) > 48 {
			t.Errorf("%q: %q is longer than 48", in, n)
		}
	}
}

// Through lanGuard, as on the real server: a call with a key the user
// made, from this computer or another, is counted under the key's name,
// and the record's caller key is the key's as before.
func TestKeyNamesItsCaller(t *testing.T) {
	fresh(t)
	var agent string
	h := lanGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { agent = agentOf(r) }))
	secret, err := access.Update("add-key", access.Change{Name: "Home Assistant"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ ua, auth, want string }{
		{"", "Bearer " + secret, "Home-Assistant"},
		{"python-httpx/0.27.0", "Bearer " + secret, "Home-Assistant"},
		{"", "Bearer anything", "other"},
		{"python-httpx/0.27.0", "Bearer anything", "python-httpx"},
	} {
		agent = ""
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("Authorization", c.auth)
		if c.ua != "" {
			r.Header.Set("User-Agent", c.ua)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || agent != c.want {
			t.Errorf("%q %q: %d %q, want %q", c.ua, c.auth[:12], w.Code, agent, c.want)
		}
	}
}

// Through the gateway's own handler, as a local app calls it from its web
// view: a request with no key whose User-Agent is only the browser's, and
// whose app names itself in X-Title, is recorded under the app's name;
// one that says nothing of itself is still recorded as "other".
func TestAppTitleNamesItsRecord(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	for _, hdr := range []map[string]string{
		{"User-Agent": chromeUA, "Origin": "tauri://localhost", "X-Title": "Local Chat", "HTTP-Referer": "https://localchat.example"},
		{"User-Agent": chromeUA, "Origin": "tauri://localhost"},
	} {
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chatReq))
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("Authorization", "Bearer "+Token)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%v: %d %s", hdr, w.Code, w.Body)
		}
	}
	recs := usage.Load(time.Time{})
	if len(recs) != 2 || recs[0].Agent != "Local-Chat" || recs[1].Agent != "other" {
		var got []string
		for _, r := range recs {
			got = append(got, r.Agent)
		}
		t.Fatalf("recorded as %q, want [Local-Chat other]", got)
	}
}
