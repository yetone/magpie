package gateway

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The ChatGPT backend's front sets cookies that pin a client to one of its
// load balancers and backends (__oailb, __cflb) and say it passed
// Cloudflare (__cf_bm, cf_clearance and the like). Codex keeps them in a
// jar and sends them back on every later request to ChatGPT, over HTTP
// and in the WebSocket's handshake (codex-rs http-client
// chatgpt_cloudflare_cookies.rs, chatgpt_routing_affinity.rs). magpie
// sent none, so each request of a turn could land on a backend that
// hadn't admitted it (PaulT on Discord: 6.2 Astra and Sol at Ultrafast on
// two Pro accounts answered 529 server_is_overloaded over and over, while
// the same accounts in Codex never did).
//
// The jar is one account's, as Codex's is one process's: two accounts in
// magpie are two Codex installs, and a pin one account was given never
// goes out with another's requests. Only the names Codex keeps are kept.

// codexCookieNames are the cookies Codex keeps (is_allowed_cloudflare_cookie_name,
// codex-rs 0.173).
var codexCookieNames = map[string]bool{
	"__cf_bm": true, "__cflb": true, "__cfruid": true, "__cfseq": true,
	"__cfwaitingroom": true, "__oailb": true, "_cfuvid": true,
	"cf_clearance": true, "cf_ob_info": true, "cf_use_ob": true,
}

func codexCookieKept(name string) bool {
	return codexCookieNames[name] || strings.HasPrefix(name, "cf_chl_")
}

// codexJarIdle is how long an account's jar is kept unused; the cookies
// in it say for themselves how long they last.
const codexJarIdle = 6 * time.Hour

var codexJars = struct {
	sync.Mutex
	byAcct map[string]*codexJar
}{byAcct: map[string]*codexJar{}}

type codexJar struct {
	jar *cookiejar.Jar
	at  time.Time
}

// codexCookieURL is u when it is the ChatGPT backend's (provider.CodexBase's
// host and scheme), the only place the jar's cookies come from and go to.
func codexCookieURL(u *url.URL) (*url.URL, bool) {
	if u == nil {
		return nil, false
	}
	base, err := url.Parse(provider.CodexBase)
	if err != nil || base.Host == "" || !strings.EqualFold(u.Host, base.Host) {
		return nil, false
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "wss":
		scheme = "https"
	case "ws":
		scheme = "http"
	}
	if scheme != strings.ToLower(base.Scheme) {
		return nil, false
	}
	c := *u
	c.Scheme = scheme
	return &c, true
}

func codexJarOf(acct string, create bool) *cookiejar.Jar {
	now := time.Now()
	codexJars.Lock()
	defer codexJars.Unlock()
	if j, ok := codexJars.byAcct[acct]; ok {
		j.at = now
		return j.jar
	}
	if !create {
		return nil
	}
	if len(codexJars.byAcct) >= 256 {
		for k, j := range codexJars.byAcct {
			if now.Sub(j.at) > codexJarIdle {
				delete(codexJars.byAcct, k)
			}
		}
	}
	jar, _ := cookiejar.New(nil)
	codexJars.byAcct[acct] = &codexJar{jar: jar, at: now}
	return jar
}

// sendCodexCookies puts the cookies acct's replies set for req's URL on
// req, beside any it carries already (a name it carries is left as it is).
func sendCodexCookies(req *http.Request, acct string) {
	if acct == "" || req == nil {
		return
	}
	u, ok := codexCookieURL(req.URL)
	if !ok {
		return
	}
	jar := codexJarOf(acct, false)
	if jar == nil {
		return
	}
	has := map[string]bool{}
	for _, c := range req.Cookies() {
		has[c.Name] = true
	}
	var add []string
	for _, c := range jar.Cookies(u) {
		if codexCookieKept(c.Name) && !has[c.Name] {
			add = append(add, c.Name+"="+c.Value)
		}
	}
	if len(add) == 0 {
		return
	}
	v := strings.Join(add, "; ")
	if was := req.Header.Get("Cookie"); was != "" {
		v = was + "; " + v
	}
	req.Header.Set("Cookie", v)
}

// heardCodexCookies keeps the cookies Codex keeps from acct's reply to
// req.
func heardCodexCookies(acct string, req *http.Request, res *http.Response) {
	if acct == "" || req == nil || res == nil {
		return
	}
	u, ok := codexCookieURL(req.URL)
	if !ok {
		return
	}
	var keep []*http.Cookie
	for _, c := range res.Cookies() {
		if codexCookieKept(c.Name) {
			keep = append(keep, c)
		}
	}
	if len(keep) == 0 {
		return
	}
	codexJarOf(acct, true).SetCookies(u, keep)
}
