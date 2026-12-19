package gui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Named proxies (the Network page's list): kept once, chosen by reference
// wherever a proxy can be chosen. The page is sent the address without its
// login, the username and whether a password is set; the password is
// written and never read back, as the GitHub token is.

// savedProxyJSON is a saved proxy as the page sees it.
type savedProxyJSON struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	User    string `json:"user,omitempty"`
	HasPass bool   `json:"hasPass,omitempty"`
	// an SSH server's: whether a private key is kept, and the SHA256
	// fingerprint of the host key trusted for it
	HasKey  bool   `json:"hasKey,omitempty"`
	HostKey string `json:"hostKey,omitempty"`
	// a failover group's (settings.NamedProxy.Members): its proxies'
	// ids in order, how it picks one, and the one it goes through now
	Members []string `json:"members,omitempty"`
	Mode    string   `json:"mode,omitempty"`
	Using   string   `json:"using,omitempty"`
	// Uses is where it is chosen: Settings' own two, then providers,
	// accounts and keys, and the groups it is in
	Uses  []proxyUseJSON `json:"uses,omitempty"`
	Check *proxyTestJSON `json:"check,omitempty"`
}

type proxyUseJSON struct {
	Where    string `json:"where,omitempty"` // "global", "plugins", "updates" or "sync"; else a provider
	Provider string `json:"provider,omitempty"`
	Account  string `json:"account,omitempty"`
	Shown    string `json:"shown,omitempty"` // Account by its name (provider.ProxyUse)
	Model    string `json:"model,omitempty"`
	Group    string `json:"group,omitempty"` // a failover group's id
}

// proxyTestJSON is one connectivity check: whether a request got through
// the proxy, how long it took, and where it left from. A failure magpie
// can explain has its reason in Why (netproxy.Why: a sentence the page
// translates, its slots filled from Addr, Was and Now) and Go's words in
// Error.
type proxyTestJSON struct {
	OK    bool   `json:"ok"`
	Ms    int64  `json:"ms,omitempty"`
	IP    string `json:"ip,omitempty"`
	Loc   string `json:"loc,omitempty"`
	Error string `json:"error,omitempty"`
	Why   string `json:"why,omitempty"`
	Addr  string `json:"addr,omitempty"`
	Was   string `json:"was,omitempty"`
	Now   string `json:"now,omitempty"`
	// Host is the sign-in's host the check couldn't reach through the
	// choice, when the trace page passed (testChoice)
	Host string `json:"host,omitempty"`
	At   int64  `json:"at"`
	// Direct is a choice's check whose request went through no proxy:
	// it names none, or the global one is Auto and finds none (testChoice)
	Direct bool `json:"direct,omitempty"`
}

// failed is a check that failed with err, its reason in Why when it is
// one magpie can say.
func (o proxyTestJSON) failed(err error) proxyTestJSON {
	o.OK = false
	var w *netproxy.Why
	if errors.As(err, &w) {
		o.Why, o.Addr, o.Was, o.Now = w.Why, w.Addr, w.Was, w.Now
		o.Error = ""
		if w.Err != nil {
			o.Error = redactProxyErr(w.Err.Error())
		}
		return o
	}
	o.Error = redactProxyErr(err.Error())
	return o
}

// proxyTestClient makes the check's request; a test swaps its own.
var proxyTestClient = http.DefaultClient

var (
	proxyTestsMu sync.Mutex
	proxyTests   = map[string]proxyTestJSON{}
)

func savedProxies() []savedProxyJSON {
	cur := settings.Load()
	var out []savedProxyJSON
	proxyTestsMu.Lock()
	defer proxyTestsMu.Unlock()
	for _, p := range cur.Proxies {
		ref := settings.ProxyRef(p.ID)
		row := savedProxyJSON{ID: p.ID, Name: p.Name, URL: p.URL, User: p.User, HasPass: p.Pass != "", HasKey: p.Key != ""}
		if p.IsGroup() {
			// its address and login are its first proxy's, kept for an
			// older magpie: the page shows its proxies instead
			row = savedProxyJSON{ID: p.ID, Name: p.Name, Members: p.Members, Mode: p.Mode, Using: netproxy.GroupUsing(p)}
		} else if p.HostKey != "" {
			row.HostKey = netproxy.HostKeyFingerprint(p.HostKey)
		}
		if strings.TrimSpace(cur.Proxy) == ref {
			row.Uses = append(row.Uses, proxyUseJSON{Where: "global"})
		}
		if strings.TrimSpace(cur.PluginProxy) == ref {
			row.Uses = append(row.Uses, proxyUseJSON{Where: "plugins"})
		}
		if strings.TrimSpace(cur.UpdateProxy) == ref {
			row.Uses = append(row.Uses, proxyUseJSON{Where: "updates"})
		}
		if strings.TrimSpace(cur.SyncProxy) == ref {
			row.Uses = append(row.Uses, proxyUseJSON{Where: "sync"})
		}
		for _, u := range provider.ProxyUses(p.ID) {
			row.Uses = append(row.Uses, proxyUseJSON{Provider: u.Provider, Account: u.Account, Shown: u.Shown, Model: u.Model})
		}
		for _, g := range cur.Proxies {
			if g.IsGroup() && slices.Contains(g.Members, p.ID) {
				row.Uses = append(row.Uses, proxyUseJSON{Where: "group", Group: g.ID})
			}
		}
		if c, ok := proxyTests[p.ID]; ok {
			c := c
			row.Check = &c
		}
		out = append(out, row)
	}
	return out
}

// proxyIn is what the page sends to save or test a proxy. A nil Pass or
// Key keeps the saved one (an edit that left it blank). Trust drops the
// SSH host key trusted for it, so the one the server presents now is
// trusted instead.
type proxyIn struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	URL   string  `json:"url"`
	User  string  `json:"user"`
	Pass  *string `json:"pass"`
	Key   *string `json:"key"`
	Trust bool    `json:"trustNewKey"`
	// Choice is a proxy as a sign-in or a provider picks it, tested in
	// place of a saved or typed one (testChoice)
	Choice *string `json:"choice"`
	// Custom is a provider's own Custom proxy as typed in its editor:
	// URL with its login in User and Pass (never in an address the page
	// sends), checked as the provider's Save checks it (customTest)
	Custom bool `json:"custom"`
	// Agent and Site are the sign-in a Choice is tested for: the hosts
	// it reaches are asked through the choice too (provider.SignInHosts)
	Agent string `json:"agent"`
	Site  string `json:"site"`
	// Members makes it a failover group of these saved proxies, in
	// order; Mode is how it picks one (settings.NamedProxy)
	Members []string `json:"members"`
	Mode    string   `json:"mode"`
}

func (in proxyIn) named(cur []settings.NamedProxy) settings.NamedProxy {
	if len(in.Members) > 0 {
		// its address and login are its first proxy's (settings' save)
		return settings.NamedProxy{ID: strings.TrimSpace(in.ID), Name: in.Name, Members: in.Members, Mode: in.Mode}
	}
	p := settings.NamedProxy{ID: strings.TrimSpace(in.ID), Name: in.Name, URL: strings.TrimSpace(in.URL), User: strings.TrimSpace(in.User)}
	var old settings.NamedProxy
	for _, c := range cur {
		if c.ID == p.ID && p.ID != "" {
			old = c
		}
	}
	if in.Pass != nil {
		p.Pass = *in.Pass
	} else {
		p.Pass = old.Pass
	}
	if in.Key != nil {
		p.Key = strings.TrimSpace(*in.Key)
		if p.Key != "" {
			p.Key += "\n" // a PEM's last line ends in one
		}
	} else {
		p.Key = old.Key
	}
	// a host key is the server's: it goes with the address it was
	// trusted at
	if !in.Trust && old.URL == p.URL {
		p.HostKey = old.HostKey
	}
	return p
}

// sshLogin is whether saving p changes how its SSH server is logged in
// to, from old: then the login is tried before the save.
func sshLogin(p, old settings.NamedProxy) bool {
	return p.URL != old.URL || p.User != old.User || p.Pass != old.Pass || p.Key != old.Key || p.HostKey == ""
}

func handleProxySave(rw http.ResponseWriter, r *http.Request) {
	var in proxyIn
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(rw, err)
		return
	}
	s := settings.Load()
	p := in.named(s.Proxies)
	found := false
	var old settings.NamedProxy
	for _, c := range s.Proxies {
		if c.ID == p.ID && p.ID != "" {
			old = c
		}
	}
	if p.IsGroup() {
		if err := checkGroup(p, s.Proxies); err != nil {
			fail(rw, err)
			return
		}
	}
	if p.IsSSH() {
		if err := settings.CheckSSHProxy(p); err != nil {
			fail(rw, err)
			return
		}
		if sshLogin(p, old) {
			// logged in to once before it is kept: a refused login says
			// why here, and the server's key is trusted from now on
			key, err := netproxy.CheckSSH(r.Context(), p)
			if err != nil {
				fail(rw, err)
				return
			}
			p.HostKey = key
		}
	}
	if p.ID == "" {
		p.ID = settings.NewProxyID()
	}
	for i := range s.Proxies {
		if s.Proxies[i].ID == p.ID {
			s.Proxies[i], found = p, true
		}
	}
	if !found {
		s.Proxies = append(s.Proxies, p)
	}
	if err := settings.Save(s); err != nil {
		fail(rw, err)
		return
	}
	netproxy.CloseSSH(p.ID) // its tunnel logs in again, as saved
	provider.ProxyEdited()  // Claude Code's env holds an address, not the name
	// what it was checked as no longer says anything about it
	proxyTestsMu.Lock()
	delete(proxyTests, p.ID)
	proxyTestsMu.Unlock()
	rw.Header().Set("X-Magpie-Proxy", p.ID) // the page tests what it saved
	writeJSON(rw, settingsState())
}

// checkGroup refuses a failover group the page sent that couldn't be
// used: fewer than two proxies, one that isn't saved, a group among
// them, or one twice; or a proxy another group holds turned into a group.
func checkGroup(g settings.NamedProxy, cur []settings.NamedProxy) error {
	if len(g.Members) < 2 {
		return errors.New("a failover group needs two proxies or more")
	}
	for _, c := range cur {
		if c.ID != g.ID && c.IsGroup() && slices.Contains(c.Members, g.ID) {
			return fmt.Errorf("a failover group can't hold another group (%s is in %s)", g.Name, c.Name)
		}
	}
	seen := map[string]bool{}
	for _, id := range g.Members {
		i := slices.IndexFunc(cur, func(p settings.NamedProxy) bool { return p.ID == id })
		switch {
		case i < 0:
			return fmt.Errorf("the saved proxy %q isn't there", id)
		case cur[i].IsGroup() || id == g.ID:
			return fmt.Errorf("a failover group can't hold another group (%s)", cur[i].Name)
		case seen[id]:
			return fmt.Errorf("%s is in the group twice", cur[i].Name)
		}
		seen[id] = true
	}
	if g.Mode != settings.ProxyInOrder && g.Mode != settings.ProxyLowestLatency {
		return fmt.Errorf("a failover group picks its proxy in order or by the lowest latency, not %q", g.Mode)
	}
	return nil
}

func handleProxyDelete(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(rw, err)
		return
	}
	s := settings.Load()
	var keep []settings.NamedProxy
	for _, p := range s.Proxies {
		if p.ID != in.ID {
			keep = append(keep, p)
		}
	}
	if len(keep) == len(s.Proxies) {
		writeJSON(rw, settingsState())
		return
	}
	for _, row := range savedProxies() {
		if row.ID == in.ID && len(row.Uses) > 0 {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(rw).Encode(map[string]any{"error": "the proxy is in use", "uses": row.Uses})
			return
		}
	}
	s.Proxies = keep
	if err := settings.Save(s); err != nil {
		fail(rw, err)
		return
	}
	netproxy.CloseSSH(in.ID)
	proxyTestsMu.Lock()
	delete(proxyTests, in.ID)
	proxyTestsMu.Unlock()
	writeJSON(rw, settingsState())
}

// handleProxyTest asks the trace page through one saved proxy (by id), or
// through one being typed (its address and login, unsaved).
func handleProxyTest(rw http.ResponseWriter, r *http.Request) {
	var in proxyIn
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(rw, err)
		return
	}
	if in.Choice != nil {
		writeJSON(rw, testChoice(r.Context(), strings.TrimSpace(*in.Choice), provider.SignInHosts(in.Agent, in.Site)...))
		return
	}
	if in.Custom {
		out, err := customTest(r.Context(), in)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, out)
		return
	}
	cur := settings.Load().Proxies
	var p settings.NamedProxy
	if strings.TrimSpace(in.ID) != "" {
		for _, c := range cur {
			if c.ID == strings.TrimSpace(in.ID) {
				p = c
			}
		}
		if p.ID == "" {
			fail(rw, fmt.Errorf("the saved proxy isn't there"))
			return
		}
		if strings.TrimSpace(in.URL) != "" { // an edit not yet saved
			p = in.named(cur)
		}
	} else {
		p = in.named(cur)
		p.Name = "test"
	}
	saved := strings.TrimSpace(in.ID) != "" && strings.TrimSpace(in.URL) == ""
	var out proxyTestJSON
	if p.IsGroup() {
		out = testProxy(r.Context(), settings.ProxyRef(p.ID))
	} else if p.IsSSH() {
		out = testSSH(r.Context(), p, saved)
	} else {
		addr, err := p.Address()
		if err != nil {
			fail(rw, err)
			return
		}
		// a typed address is checked as saving would
		if err := settings.CheckProxy(addr); err != nil {
			fail(rw, err)
			return
		}
		out = testProxy(r.Context(), addr)
	}
	if in.ID != "" && strings.TrimSpace(in.URL) == "" {
		proxyTestsMu.Lock()
		proxyTests[p.ID] = out
		proxyTestsMu.Unlock()
	}
	writeJSON(rw, out)
}

// customTest is the provider editor's Test of its Custom proxy before
// it is saved (7up6666 on X): the address with the login typed beside
// it, refused as the provider's Save refuses it (settings.CheckProxy: an
// http, https or socks5 address, never an SSH server, which is a saved
// proxy's), then the trace page through it alone, as its requests go.
// Nothing of it is kept.
func customTest(ctx context.Context, in proxyIn) (proxyTestJSON, error) {
	u := strings.TrimSpace(in.URL)
	if u == "" {
		return proxyTestJSON{}, errors.New("proxy must look like http://127.0.0.1:7890 or socks5://127.0.0.1:1080")
	}
	// the address alone first: an SSH server's would log in to it
	if err := settings.CheckProxy(u); err != nil {
		return proxyTestJSON{}, err
	}
	p := settings.NamedProxy{Name: "test", URL: u, User: in.User}
	if in.Pass != nil {
		p.Pass = *in.Pass
	}
	addr, err := p.Address()
	if err != nil {
		return proxyTestJSON{}, err
	}
	return testProxy(ctx, addr), nil
}

// testChoice is the check of a proxy choice as netproxy.With takes it,
// the one a sign-in is about to go through (its sheet's Test): "" the
// global one, "direct" none, a saved proxy ("@id") or an address. A
// choice that names a proxy is checked through it alone, as the sign-in
// goes: a proxy that can't be reached fails here, as the sign-in would,
// never passed by for a direct request. hosts are the sign-in's own
// (provider.SignInHosts), asked through the choice after the trace page
// passed: a proxy that carries the trace page and closes the sign-in's
// CONNECT failed Claude Code's token exchange while its Test passed (YaCo
// on Discord).
func testChoice(ctx context.Context, c string, hosts ...string) proxyTestJSON {
	out := traceChoice(ctx, c)
	if !out.OK || len(hosts) == 0 {
		return out
	}
	errs := make([]error, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Go(func() { errs[i] = reachHost(netproxy.With(ctx, c), h) })
	}
	wg.Wait()
	for i, err := range errs {
		if err == nil {
			continue
		}
		out.OK, out.Host, out.Error, out.Why, out.Addr, out.Was, out.Now = false, hosts[i], redactProxyErr(err.Error()), "", "", "", ""
		if name := provider.ProxyNamed(c); name != "" && !out.Direct {
			out.Why, out.Addr = "{addr} won't carry connections to {host}, which the sign-in needs: it may block that site, or need a login", name
		} else {
			out.Why = "This computer can't reach {host}, which the sign-in needs"
		}
		break
	}
	return out
}

// reachHost asks https://host/ through the proxy ctx names: any answer,
// a redirect or an error status too, says the proxy carries it.
func reachHost(ctx context.Context, host string) error {
	ctx, cancel := context.WithTimeout(ctx, proxyTraceTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+host+"/", nil)
	if err != nil {
		return err
	}
	c := *proxyTestClient
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// traceChoice is testChoice's check of the trace page alone.
func traceChoice(ctx context.Context, c string) proxyTestJSON {
	out := proxyTestJSON{At: time.Now().Unix()}
	switch {
	case c == "":
		if g := strings.TrimSpace(settings.Load().Proxy); g != "" {
			return traceChoice(ctx, g)
		}
		// Auto: the environment's or the system's, else direct, as
		// netproxy.For goes (a system proxy nothing listens on, "down",
		// is passed by there too)
		if _, src := netproxy.Describe(); src == "environment" || src == "system" {
			return testProxy(ctx, "")
		}
		return traceChoice(ctx, "direct")
	case c == "direct":
		leg := traceLeg(netproxy.With(ctx, "direct"), proxyTestClient)
		out.Ms, out.IP, out.Loc, out.Direct = leg.Ms, leg.IP, leg.Loc, true
		if leg.Error != "" {
			out.Error = redactProxyErr(leg.Error)
		} else {
			out.OK = true
		}
		return out
	case settings.IsProxyRef(c):
		id := settings.ProxyID(c)
		for _, p := range settings.Load().Proxies {
			if p.ID != id {
				continue
			}
			if p.IsGroup() {
				// through the group, which moves on as a request does
				return testProxy(ctx, c)
			}
			if p.IsSSH() {
				return testSSH(ctx, p, true)
			}
			addr, err := p.Address()
			if err != nil {
				return out.failed(err)
			}
			return testProxy(ctx, addr)
		}
		return out.failed(errors.New("the saved proxy isn't there"))
	}
	if err := settings.CheckProxy(c); err != nil {
		return out.failed(err)
	}
	return testProxy(ctx, c)
}

// testSSH is the check of an SSH proxy: a login first, which says why it
// failed where a request through the tunnel would say only that SOCKS
// did, then the request. A saved one is checked through the tunnel its
// requests take; one being typed through a tunnel of its own, closed
// after.
func testSSH(ctx context.Context, p settings.NamedProxy, saved bool) proxyTestJSON {
	out := proxyTestJSON{At: time.Now().Unix()}
	if saved {
		if err := netproxy.SSHReady(ctx, p); err != nil {
			return out.failed(err)
		}
		addr, err := p.Address()
		if err != nil {
			return out.failed(err)
		}
		return sshTested(p, testProxy(ctx, addr))
	}
	key, err := netproxy.CheckSSH(ctx, p)
	if err != nil {
		return out.failed(err)
	}
	p.HostKey = key
	addr, done, err := netproxy.OpenSSH(p)
	if err != nil {
		return out.failed(err)
	}
	defer done()
	return sshTested(p, testProxy(ctx, addr))
}

// sshTested says a failed check through an SSH tunnel about the SSH
// server: the tunnel's own local address is nothing the user can check.
func sshTested(p settings.NamedProxy, out proxyTestJSON) proxyTestJSON {
	if out.OK || out.Error == "" {
		return out
	}
	out.Why, out.Addr, out.Was, out.Now = "", "", "", ""
	if w := netproxy.SSHForwardWhy(p, out.Error); w != nil {
		out.Why, out.Addr = w.Why, w.Addr
	}
	return out
}

// testProxy asks the trace page through addr. Its Ms is the latency
// through the proxy: from the request written to the answer's first
// byte, one round trip to the trace page and back through the proxy.
// The whole request's time would count a new connection's dial, tunnel
// and TLS on a first Test and not on the next one, which reuses it.
func testProxy(ctx context.Context, addr string) proxyTestJSON {
	// the transport calls these from its own goroutines
	start := time.Now()
	var wrote, first atomic.Int64
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest:         func(httptrace.WroteRequestInfo) { wrote.Store(int64(time.Since(start))) },
		GotFirstResponseByte: func() { first.Store(int64(time.Since(start))) },
	})
	leg := throughLeg(netproxy.With(ctx, addr), proxyTestClient)
	out := proxyTestJSON{Ms: leg.Ms, IP: leg.IP, Loc: leg.Loc, At: time.Now().Unix()}
	if w, f := wrote.Load(), first.Load(); w > 0 && f > w {
		out.Ms = max(time.Duration(f-w).Milliseconds(), 1)
	}
	switch {
	case leg.Error != "":
		out.Error = redactProxyErr(leg.Error)
		// addr "" is Auto's, which has no address of its own to explain
		if addr == "" {
			break
		}
		if w := netproxy.ExplainServer(ctx, addr, out.Error); w != nil {
			out.Why, out.Addr = w.Why, w.Addr
		}
	case !leg.Proxied:
		out.Error = "the request didn't go to the proxy"
	default:
		out.OK = true
	}
	return out
}

func proxyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/proxies/save", handleProxySave)
	mux.HandleFunc("POST /api/proxies/delete", handleProxyDelete)
	mux.HandleFunc("POST /api/proxies/test", handleProxyTest)
}
