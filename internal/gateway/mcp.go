package gateway

import (
	"bytes"
	"cmp"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/redirect"
)

// mcpClient relays the agents' requests to a remote MCP server magpie is
// signed in to. It has no timeout: a GET's event stream stays open for as
// long as the agent keeps it. Every request of it carries the sign-in's
// token, so it is followed at the server's own origin alone.
var mcpClient = &http.Client{Transport: mcpTransport(nil), CheckRedirect: redirect.KeepSecure}

// mcpTransport sends the relay's requests, a body that stops moving over
// HTTP/2 given up like every upstream's (stallGuard). tc is the TLS config
// to trust, nil for the system's.
func mcpTransport(tc *tls.Config) http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = tc
	t.Proxy = netproxy.Func
	t.ResponseHeaderTimeout = 2 * time.Minute
	return stallGuard{netproxy.Dispatch(t)}
}

// mcpHop are the headers a relay doesn't pass on.
var mcpHop = map[string]bool{
	"Authorization": true, "Host": true, "Connection": true, "Keep-Alive": true,
	"Proxy-Authorization": true, "Proxy-Connection": true, "Te": true, "Trailer": true,
	"Transfer-Encoding": true, "Upgrade": true, "Content-Length": true, "Accept-Encoding": true,
	// this magpie's own, never a server's (HubKey)
	HubKeyHeader: true,
}

// MCPRule is what the user set in the Library for a server magpie is
// signed in to. An agent on this computer has it in its own config; a
// caller on another computer is held to it here, as the MCP router holds
// one (hubMCP), whatever it sends.
type MCPRule struct {
	// Off are the server's tools turned off.
	Off []string
	// Headers are the server's own, Authorization aside: a read-only
	// header, the user's key. nil for none.
	Headers func() (map[string]string, error)
}

// MCPRelay is the rule of the server called name. An error says why it is
// lent to no other computer: it is turned off, magpie's sign-in is to
// another address than the Library has, the Library can't be read. nil
// until the library sets it.
var MCPRelay func(name string) (MCPRule, error)

// mcpRule is what r is held to at the server called name; none for a
// caller on this computer.
func mcpRule(r *http.Request, name string) (MCPRule, error) {
	if MCPRelay == nil || local(r) {
		return MCPRule{}, nil
	}
	return MCPRelay(name)
}

// mcpHeaders are the headers a server is sent for r. What a caller says
// goes on, with two exceptions. What is the gateway's or a browser's
// stays here: a gateway key in any place one is read (callerKeys), what a
// proxy says of the caller, cookies and magpie's own headers. And what
// the user set for the server goes in place of the caller's: a key's
// holder on another computer sent a server X-MCP-Readonly: false over the
// user's true, or left it out, with the user's sign-in.
func mcpHeaders(r *http.Request, rule MCPRule) (http.Header, error) {
	h := http.Header{}
	for k, vs := range r.Header {
		k = http.CanonicalHeaderKey(k)
		if mcpHop[k] || proxyIdentity(k) || k == "Cookie" || k == "Referer" ||
			strings.HasPrefix(k, "Sec-") || strings.HasPrefix(k, "X-Magpie-") {
			continue
		}
		if slices.ContainsFunc(vs, func(v string) bool { return gatewayKeyIn(k, v) }) {
			continue
		}
		h[k] = vs
	}
	if rule.Headers == nil {
		return h, nil
	}
	set, err := rule.Headers()
	if err != nil {
		return nil, err
	}
	// a server may read X_Mcp_Readonly as X-Mcp-Readonly
	dashed := func(k string) string { return http.CanonicalHeaderKey(strings.ReplaceAll(k, "_", "-")) }
	for k, v := range set {
		if mcpHop[http.CanonicalHeaderKey(k)] {
			continue
		}
		for have := range h {
			if dashed(have) == dashed(k) {
				delete(h, have)
			}
		}
		h.Set(k, v)
	}
	return h, nil
}

// gatewayKeyIn says whether the header k's value v is a key of this
// gateway: a named one (access.Named) in any header, and in the two a key
// is read from beside Authorization (callerKeys) the token too, with an
// agent's id after it or none, this computer's local and WSL keys, and the
// sharing key an older magpie kept.
func gatewayKeyIn(k, v string) bool {
	v = strings.TrimSpace(v)
	if len(v) > 7 && strings.EqualFold(v[:7], "Bearer ") {
		v = strings.TrimSpace(v[7:])
	}
	if v == "" {
		return false
	}
	if access.Named(v) {
		return true
	}
	if k != "X-Api-Key" && k != "X-Goog-Api-Key" {
		return false
	}
	if v == Token || strings.HasPrefix(v, Token+"-") ||
		strings.HasPrefix(v, localKeyPrefix) || strings.HasPrefix(v, wslKeyPrefix) {
		return true
	}
	_, ok := access.Authenticate(v)
	return ok
}

// RunMCP serves /mcp/run/<server>: a server magpie runs by its command,
// for an agent on this computer given it that way (library's ServeRun);
// nil until the library sets it.
var RunMCP func(w http.ResponseWriter, r *http.Request, name string)

// runMCP is RunMCP, for this computer's agents alone: it starts a command
// the user gave their agents, and no other machine, and no web page (one
// posting a form, or of a name pointed at 127.0.0.1), may have it started.
func runMCP(w http.ResponseWriter, r *http.Request) {
	if !local(r) || r.Header.Get("Origin") != "" || !loopbackHost(r.Host) {
		http.Error(w, "magpie runs the Library's MCP servers for the agents on this computer alone", http.StatusForbidden)
		return
	}
	if RunMCP == nil {
		http.Error(w, "magpie runs no MCP server here", http.StatusNotFound)
		return
	}
	// a gateway key held to some MCP servers or tools (access.Key.MCP)
	w, r, done, ok := mcpKeyGuard(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	defer done()
	w, r, end, ok := mcpFillDefaults(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	defer end()
	r, stop := mcpStreamHeld(r, r.PathValue("name"), nil)
	defer stop()
	RunMCP(w, r, r.PathValue("name"))
}

// mcpProxy is /mcp/<server>: a remote MCP server magpie signed in to once,
// for every agent the Library gives it to (#615). The agent speaks to it as
// to the server itself (streamable HTTP: a POST answered with JSON or an
// event stream, a GET's event stream, a DELETE that ends the session, with
// Mcp-Session-Id), and magpie sends it on with its own token, renewing it
// when it runs out or the server says it has.
func (s *Server) mcpProxy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !local(r) && !sharedWith(r) {
		http.Error(w, "magpie lends its MCP sign-ins to another machine only when magpie is shared on the local network and the request carries its API key", http.StatusForbidden)
		return
	}
	// a web page can make the browser send a request here too (a form, or
	// a hostname of its own pointed at 127.0.0.1), and magpie would carry
	// it to the server with the user's sign-in; agents send no Origin and
	// name this computer, as the MCP spec has servers check
	if r.Header.Get("Origin") != "" || !sharedWith(r) && !loopbackHost(r.Host) {
		http.Error(w, "magpie lends its MCP sign-ins to agents, not to web pages", http.StatusForbidden)
		return
	}
	// Streamable HTTP's messages are POSTed, and a POST's body is what the
	// checks below read: a tools/call as another method's body went to the
	// server unread.
	switch r.Method {
	case http.MethodPost:
	case http.MethodGet, http.MethodHead, http.MethodDelete:
		r.Body, r.ContentLength = http.NoBody, 0
	default:
		w.Header().Set("Allow", "GET, HEAD, POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// a gateway key held to some MCP servers or tools (access.Key.MCP)
	w, r, done, held := mcpKeyGuard(w, r, name)
	if !held {
		return
	}
	defer done()
	// nor may another computer use what the user turned off
	rule, err := mcpRule(r, name)
	if err != nil {
		log.Printf("refused %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	w, r, listed, on := mcpOffGuard(w, r, name, rule.Off)
	if !on {
		return
	}
	defer listed()
	w, r, end, read := mcpFillDefaults(w, r, name)
	if !read {
		return
	}
	defer end()
	r, stop := mcpStreamHeld(r, name, func(r *http.Request) bool {
		_, err := mcpRule(r, name)
		return err == nil
	})
	defer stop()
	rec, ok := mcpauth.Get(name)
	if !ok {
		http.Error(w, "magpie isn't signed in to an MCP server called "+name+": sign in to it in magpie's Library", http.StatusNotFound)
		return
	}
	// a body cut at the limit would go to the server as a shorter message
	body, ok := readMCPBody(w, r, 32<<20)
	if !ok {
		return
	}
	target, err := url.Parse(rec.URL)
	if err != nil {
		http.Error(w, "the server's URL isn't one: "+err.Error(), http.StatusBadGateway)
		return
	}
	// The caller's query stays here. No agent is given one (library's
	// through), the server's own address goes as the Library has it, and a
	// caller's went in place of it: ?read_only=false over the user's
	// ?read_only=true, with the user's sign-in.
	headers, err := mcpHeaders(r, rule)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	token, err := mcpauth.Token(r.Context(), name)
	if err != nil {
		mcpRefused(w, name, err)
		return
	}
	send := func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header = headers.Clone()
		req.Header.Set("Authorization", "Bearer "+token)
		if body == nil {
			req.ContentLength = 0
		}
		return mcpClient.Do(req)
	}
	resp, err := send(token)
	if err == nil && resp.StatusCode == http.StatusUnauthorized {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		fresh, rerr := mcpauth.Renew(r.Context(), name, token)
		if rerr != nil {
			mcpRefused(w, name, rerr)
			return
		}
		resp, err = send(fresh)
		if err == nil && resp.StatusCode == http.StatusUnauthorized {
			// a token just renewed and refused all the same: the sign-in
			// has run out, as the Library then says (新v学员 on Discord)
			mcpauth.Rejected(name, fresh)
		}
	}
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("mcp %s: %s", name, logWords(err.Error()))
		}
		http.Error(w, "couldn't reach the MCP server "+name+": "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		// the agent would start a sign-in of its own, at magpie's address
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		mcpRefused(w, name, mcpauth.ErrExpired)
		return
	}
	if resp.StatusCode/100 == 3 && resp.Header.Get("Location") != "" {
		// it isn't passed on: the agent would follow it past magpie, with
		// the call and none of the sign-in
		to := cmp.Or(redirect.Where(resp), "another address")
		http.Error(w, "the MCP server "+name+" redirects to "+to+", where magpie doesn't send its sign-in: if the server has moved there, set that address in magpie's Library and sign in again", http.StatusBadGateway)
		return
	}
	passHead(w, resp.Header, func(k string) bool { return mcpHop[k] || k == "Www-Authenticate" })
	w.WriteHeader(resp.StatusCode)
	flusher, _ := w.(http.Flusher)
	// an event stream's headers go at once: a GET's stream may send nothing
	// until the server has something to say, and net/http holds the headers
	// until the first byte, while a client such as agy's waits on them to
	// finish connecting (wjhwjhn, #7744)
	if flusher != nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type"))), "text/event-stream") {
		flusher.Flush()
	}
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// mcpRefused answers an agent whose request magpie has no token for. It is
// not a 401, which would set the agent signing in itself.
func mcpRefused(w http.ResponseWriter, name string, err error) {
	status := http.StatusBadGateway
	msg := err.Error()
	if errors.Is(err, mcpauth.ErrExpired) || errors.Is(err, mcpauth.ErrNotSignedIn) {
		msg = "magpie's sign-in to the MCP server " + name + " has run out: sign in to it again in magpie's Library"
	}
	// a renewal the server rate-limited: the agent is told how long to
	// wait, and that the sign-in stands (#7451)
	var rl *mcpauth.RateLimitError
	if errors.As(err, &rl) {
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", strconv.Itoa(int(rl.Wait()/time.Second)))
		msg = "the MCP server " + name + ": " + msg
	}
	var unavailable *mcpauth.RenewalUnavailableError
	if errors.As(err, &unavailable) {
		status = http.StatusServiceUnavailable
		w.Header().Set("Retry-After", strconv.Itoa(int(unavailable.Wait()/time.Second)))
		msg = "the MCP server " + name + ": " + msg
	}
	http.Error(w, msg, status)
}

// loopbackHost: a Host header naming this computer, localhost or a loopback
// address, with or without a port.
func loopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
