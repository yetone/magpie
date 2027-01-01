package provider

// Adding a subscription from magpie itself. magpie runs the vendor's own
// browser sign-in — the one `codex login` runs, with its OAuth client —
// takes the tokens at a callback on this machine, and keeps the account
// with the others in logins.json. A Claude account is signed in by Claude
// Code itself (claude_signin.go). An agent that has no
// account yet is signed in to it straight away; otherwise it stays one
// click away, beside the rest.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/signinpage"
)

// The vendors' sign-in pages; vars so tests can point them elsewhere.
var (
	codexAuthorizeURL = "https://auth.openai.com/oauth/authorize"
	// codexCallbackAddr is fixed: OpenAI only sends Codex's client back to
	// port 1455.
	codexCallbackAddr = "127.0.0.1:1455"
)

const codexScopes = "openid profile email offline_access api.connectors.read api.connectors.invoke"

// signInTimeout is how long a sign-in waits for the browser.
var signInTimeout = 10 * time.Minute

// devicePollFloor is the least a device sign-in (Copilot, Factory, ZCode)
// waits between asking whether the user is done, whatever interval the
// vendor gave, 0 among them. A var: the tests' fakes give 0, and a second
// for each of their polls was most of their time (#2051).
var devicePollFloor = time.Second

// devicePoll is the wait between a device sign-in's polls for a vendor's
// interval in seconds.
func devicePoll(seconds int) time.Duration {
	return max(time.Duration(seconds)*time.Second, devicePollFloor)
}

// SignInState is where a sign-in stands, for the window to show.
type SignInState struct {
	ID            string `json:"id"`
	Agent         string `json:"agent"`
	URL           string `json:"url"`                     // the vendor's page, to open or copy
	Code          string `json:"code,omitempty"`          // what to type there, for a device code
	State         string `json:"state"`                   // installing, waiting, done, failed or canceled
	PasteCallback bool   `json:"pasteCallback,omitempty"` // a callback URL can also finish this sign-in
	// PasteCode is a plugin's sign-in finished by the code its page shows
	PasteCode bool `json:"pasteCode,omitempty"`
	// PasteKey is a sign-in an API key made on KeysURL also finishes
	// (Command Code's, whose page posts its key where a pasted address
	// can't carry it)
	PasteKey     bool   `json:"pasteKey,omitempty"`
	KeysURL      string `json:"keysURL,omitempty"`
	Instructions string `json:"instructions,omitempty"` // a plugin's words for its page
	// Opened is a page the plugin's own CLI opened already (Grok Build's
	// `grok login`), shown but not opened a second time
	Opened bool `json:"opened,omitempty"`
	// Installing is the CLI being installed before the sign-in can start
	Installing string `json:"installing,omitempty"`
	// InstallDone and InstallTotal are how many bytes of it are
	// downloaded, of how many (0 when unknown), for an installer that
	// says (a plugin's auth.cli)
	InstallDone  int64  `json:"installDone,omitempty"`
	InstallTotal int64  `json:"installTotal,omitempty"`
	User         string `json:"user,omitempty"`  // the account, once done
	Plan         string `json:"plan,omitempty"`  //
	Using        bool   `json:"using,omitempty"` // the agent was signed in to it too
	// Again is an account listed already: its sign-in was renewed rather
	// than a new account added (#413)
	Again bool   `json:"again,omitempty"`
	Error string `json:"error,omitempty"`
	// CallbackBlocked says why the port the browser is sent back to
	// couldn't be opened: "reserved" (Windows keeps it for Hyper-V, WSL or
	// Docker) or "busy" (another program has it). The sign-in goes on
	// without it, finished by the address its page ends on, pasted (#1782).
	CallbackBlocked string `json:"callbackBlocked,omitempty"`
	CallbackPort    int    `json:"callbackPort,omitempty"`
	// AfterPage is a sign-in that failed after the vendor's page was done:
	// the user signed in there and its code came back, and trading it for
	// the account didn't work. The browser may say "signed in" (Claude
	// Code sends it to Claude's success page either way), so the window
	// says which step failed (YaCo on Discord).
	AfterPage bool `json:"afterPage,omitempty"`
	// Proxy is the one the sign-in goes through ("" the global one,
	// "direct" none): the one the account's requests will (#1663)
	Proxy string `json:"proxy,omitempty"`
}

type signInFlow struct {
	mu       sync.Mutex
	st       SignInState
	verifier string
	state    string
	redirect string
	srv      *http.Server
	stop     func()           // ends an agent's own login command, when that is the sign-in
	site     string           // where to sign in, for an agent with more than one (ZCode: "zai" or "bigmodel")
	plugin   string           // a plugin's sign-in session, finished with the code pasted back
	claude   *claudeCLISignIn // Claude Code's own sign-in, run by magpie

	pluginWait context.Context // cancellation and deadline of a plugin's last step
	parallel   bool            // a plugin code method with independent sessions
	// pluginPorts are where a plugin's browser sign-in comes back to on
	// this machine, for its address pasted (pluginsignin_paste.go)
	pluginPorts []string
	// pluginKey is a plugin's browser sign-in also finished by a key made
	// on KeysURL and pasted: its provider and "api" method, as the plugin
	// lists it (pluginsignin_paste.go)
	pluginKey *pluginKeyWay

	// nonce and hostID are a ChatGPT API sign-in's: what its ID token must
	// carry, and this machine's id it registers magpie for (chatgpt_api.go)
	nonce, hostID string
	// clientID and subject are the account a ChatGPT API sign-in signs in
	// to again: the client id OpenAI issued it, and who it is
	clientID, subject string
	// claimed is a callback being traded for the account: the browser's own
	// or a pasted address, whichever came first
	claimed bool
	// finished is an outcome being recorded: the first finish's, which for a
	// sign-in done reads as done once the account is shown again
	finished bool
	// asking counts the plugin's last steps under way, and canceled is a
	// cancel that waits for them (pluginsignin.go's cancel)
	asking   int
	canceled bool
	// kept is the account stored (keep): a cancel after it is too late
	kept bool
	done chan struct{}

	// proxy is the one the sign-in's requests go through, as netproxy.With
	// takes it: the one the account's will go through once it is signed in
	// (ProxyOfLogin), or the one picked for it (chosen), which is kept as
	// the account's once it is done (#1663)
	proxy  string
	chosen bool
	// user is the account signed in to again, "" for a new one
	user string
	// away is a sign-in for a browser on another computer (SignInOptions)
	away bool
}

// SignInOptions are a sign-in's choices beyond its subscription.
type SignInOptions struct {
	Site string // where to sign in, for one with more than one (StartSignInAt)
	// Proxy is the one to sign in through, as netproxy.With takes it ("" the
	// global one, "direct" none, or its address); nil for the one the
	// account's requests would go through. Picked, it is kept as the
	// account's own once the sign-in is done.
	Proxy *string
	// User is the account signed in to again, for the proxy it goes through
	User string
	// Away is a sign-in whose page is opened on another computer: a Claude
	// one is given the link whose page shows a code to paste back, not the
	// one that ends on this machine's listener, which that computer can't
	// reach
	Away bool
}

// via is ctx for the sign-in's requests: through its proxy, so the vendor
// sees an account signed in from where its requests will come from, not
// signed in through the global proxy and used through its own (#1663).
// It carries the sign-in too, for keepLogin.
func (s *signInFlow) via(ctx context.Context) context.Context {
	return context.WithValue(netproxy.With(ctx, s.proxy), signInKey{}, s)
}

type signInKey struct{}

// errSignInOver is a sign-in's account not kept: it was canceled, or
// finished otherwise, while its token was being fetched (#2054).
var errSignInOver = errors.New("the sign-in was canceled; start it again")

// keepLogin stores the account a sign-in signed in to, store being the
// write, only while the sign-in ctx carries (via) is live. Every sign-in's
// write of its account goes through here or keep, so one the user canceled
// while its token was being fetched adds no account and replaces no
// tokens. Outside a sign-in it is store.
func keepLogin(ctx context.Context, store func() error) error {
	if s, ok := ctx.Value(signInKey{}).(*signInFlow); ok {
		return s.keep(store)
	}
	return store()
}

// keep runs store under the flow's lock unless the flow is over. Cancel
// takes the same lock (finish), so either the cancel comes first and
// nothing is written, or the account is kept and the cancel is too late:
// the sign-in then goes on to read as done, as the account is listed.
func (s *signInFlow) keep(store func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return errSignInOver
	}
	if err := store(); err != nil {
		return err
	}
	s.kept = true
	return nil
}

// pickProxy sets the proxy a sign-in to agent goes through.
func (s *signInFlow) pickProxy(agent string, o SignInOptions) error {
	s.user = strings.TrimSpace(o.User)
	s.proxy = ProxyOfLogin(agent, s.user)
	if o.Proxy == nil {
		return nil
	}
	p := strings.TrimSpace(*o.Proxy)
	if err := settings.CheckProxy(p); err != nil {
		return err
	}
	s.proxy, s.chosen = p, true
	return nil
}

var signIns = struct {
	sync.Mutex
	m map[string]*signInFlow
}{m: map[string]*signInFlow{}}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// StartSignIn begins adding an account to an agent: open the returned URL
// in a browser and the rest happens on its own; SignInStatus follows it.
//
// An agent signed in with a CLI that isn't installed has it installed first:
// the sign-in is then "installing", and gets its URL when that is done.
func StartSignIn(agent string) (SignInState, error) {
	// "zcode:bigmodel" is ZCode signed in on BigModel (智谱)
	agent, site, _ := strings.Cut(agent, ":")
	return StartSignInAt(agent, site)
}

// StartSignInAt is StartSignIn on one of the sites an agent signs in on:
// ZCode's "zai" (the default) or "bigmodel".
func StartSignInAt(agent, site string) (SignInState, error) {
	return StartSignInWith(agent, SignInOptions{Site: site})
}

// StartSignInWith is StartSignIn with the sign-in's choices: its site and
// the proxy it goes through.
func StartSignInWith(agent string, o SignInOptions) (SignInState, error) {
	site := o.Site
	if settings.AccountDiscoveryOff() {
		return SignInState{}, errAccountDiscoveryOff
	}
	// one moved onto its plugin signs in there: an account signed in to
	// here would be the built-in's, which nothing serves now
	if PluginServes(agent) {
		return SignInState{}, fmt.Errorf("%s runs on its plugin: sign in through the plugin (magpie plugin login %s)", agent, agent)
	}
	s := &signInFlow{verifier: randomToken(48), state: randomToken(24), done: make(chan struct{}), site: site, away: o.Away}
	if err := s.pickProxy(agent, o); err != nil {
		return SignInState{}, err
	}
	s.st = SignInState{ID: randomToken(9), Agent: agent, State: "waiting", Proxy: s.proxy}
	cli, install := missingCLI(agent)
	var installing context.Context
	if install {
		s.st.State, s.st.Installing = "installing", cli.Name
		// canceling the sign-in stops the installer
		installing, s.stop = context.WithCancel(context.Background())
	} else if err := s.begin(); err != nil {
		return SignInState{}, err
	}
	timeout := signInTimeout
	if install {
		timeout += installTimeout
	}
	go func() {
		select {
		case <-s.done:
		case <-time.After(timeout):
			s.finish(SignInState{State: "failed", Error: "the sign-in timed out; start it again"})
		}
	}()

	signIns.Lock()
	// only one sign-in per agent at a time: a newer one replaces the older
	for id, o := range signIns.m {
		if o.status().Agent == agent {
			o.finish(SignInState{State: "canceled"})
			delete(signIns.m, id)
		}
	}
	signIns.m[s.st.ID] = s
	signIns.Unlock()
	if install {
		go s.installThenBegin(installing, cli)
	}
	return s.status(), nil
}

// installThenBegin installs the CLI the sign-in needs, then starts it.
func (s *signInFlow) installThenBegin(ctx context.Context, cli agentCLI) {
	err := installCLI(ctx, cli)
	s.mu.Lock()
	s.stop = nil
	s.mu.Unlock()
	if err == nil {
		forgetAccountCaches()
		err = s.begin()
	}
	if err != nil {
		s.finish(SignInState{State: "failed", Error: err.Error()})
		return
	}
	s.mu.Lock()
	if s.st.State == "installing" {
		s.st.State, s.st.Installing = "waiting", ""
		s.mu.Unlock()
		return
	}
	// canceled while it began: let go of what it started
	stop, srv := s.stop, s.srv
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
	if srv != nil {
		_ = srv.Close()
	}
}

// begin starts the vendor's sign-in: the URL to open, and whatever waits
// for the browser to come back.
func (s *signInFlow) begin() error {
	agent := s.st.Agent
	sum := sha256.Sum256([]byte(s.verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	var ln net.Listener
	var err error
	// blocked is a callback port that couldn't be opened: the sign-in waits
	// for its address, pasted, instead of for the browser
	blocked := ""
	q := url.Values{}
	switch agent {
	case "claude":
		// Claude Code's own `claude auth login`: magpie makes no part of it
		if err := startClaudeSignIn(s); err != nil {
			return err
		}
	case "codex":
		if s.site == CodexDeviceSite {
			// a code entered on ChatGPT's device page: nothing comes back
			// to this computer (codex_device_signin.go)
			return startCodexDeviceSignIn(s)
		}
		// ChatGPT sends the browser back only to this one port. One that
		// can't be had (Windows reserves it, or another program holds it)
		// doesn't stop the sign-in: the page the browser ends on has the
		// code in its address, and that address pasted finishes it (#1782)
		if ln, err = listenCodexCallback(); err != nil {
			blocked = callbackBlocked(err)
		}
		_, port, _ := net.SplitHostPort(codexCallbackAddr)
		s.redirect = "http://localhost:" + port + "/auth/callback"
		q.Set("response_type", "code")
		q.Set("client_id", codexClientID)
		q.Set("redirect_uri", s.redirect)
		q.Set("scope", codexScopes)
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
		q.Set("id_token_add_organizations", "true")
		q.Set("codex_cli_simplified_flow", "true")
		q.Set("state", s.state)
		q.Set("originator", "codex_cli_rs")
		s.st.URL = codexAuthorizeURL + "?" + q.Encode()
	case ChatGPTAPIID:
		// OpenAI's Sign in with ChatGPT, which registers magpie on the way
		if s.hostID, err = siwcHostID(); err != nil {
			return err
		}
		if ln, err = listenSIWCCallback(); err != nil {
			return err
		}
		s.redirect = fmt.Sprintf("http://127.0.0.1:%d/auth/callback", ln.Addr().(*net.TCPAddr).Port)
		s.nonce = randomToken(24)
		// an account signed in to again goes with the client OpenAI
		// issued it, not a new registration
		var again siwcCreds
		if s.user != "" {
			again, _ = siwcLookup(s.user)
		}
		s.mu.Lock()
		s.clientID, s.subject = again.ClientID, again.Subject
		s.st.URL = siwcAuthorize(s.redirect, s.state, s.nonce, challenge, s.hostID, again)
		s.mu.Unlock()
	case "copilot":
		// GitHub's device code, as Copilot's editors sign in
		if err := startCopilotSignIn(s); err != nil {
			return err
		}
	case "gemini", "antigravity":
		// Google's sign-in, under the app's own OAuth client
		app, _ := googleAppOf(agent)
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
		startGoogleSignIn(s, app, ln.Addr().(*net.TCPAddr).Port, challenge)
	default:
		return fmt.Errorf("magpie can't sign in to %s accounts", agent)
	}

	if ln != nil || blocked != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/", s.callback)
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		s.mu.Lock()
		s.srv = srv
		// a browser that can't reach this port (magpie on a server, in
		// Docker) ends on a page that won't load: its address finishes it
		s.st.PasteCallback = true
		if blocked != "" {
			s.st.CallbackBlocked = blocked
			if u, err := url.Parse(s.redirect); err == nil {
				s.st.CallbackPort, _ = strconv.Atoi(u.Port())
			}
		}
		s.mu.Unlock()
		if ln != nil {
			go func() { _ = srv.Serve(ln) }()
		}
	}
	return nil
}

// callbackBlocked names why a callback port couldn't be listened on, as
// SignInState.CallbackBlocked says it: a port Windows reserves for
// Hyper-V, WSL or Docker (proc.PortReserved), or one another program has.
func callbackBlocked(err error) string {
	if proc.PortReserved(err) {
		return "reserved"
	}
	return "busy"
}

// listenCodexCallback takes Codex's callback port. A `codex login` left
// waiting there is asked to stop first, the way Codex itself does it.
func listenCodexCallback() (net.Listener, error) {
	var err error
	for i := 0; i < 10; i++ {
		var ln net.Listener
		ln, err = net.Listen("tcp", codexCallbackAddr)
		if err == nil {
			return ln, nil
		}
		if i == 0 {
			c := http.Client{Timeout: 2 * time.Second}
			if resp, err := c.Get("http://" + codexCallbackAddr + "/cancel"); err == nil {
				resp.Body.Close()
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, err
}

// SignInStatus reports on a sign-in StartSignIn began.
func SignInStatus(id string) (SignInState, bool) {
	signIns.Lock()
	s, ok := signIns.m[id]
	signIns.Unlock()
	if !ok {
		return SignInState{}, false
	}
	return s.status(), true
}

// CancelSignIn stops waiting for the browser.
func CancelSignIn(id string) {
	signIns.Lock()
	s, ok := signIns.m[id]
	signIns.Unlock()
	if ok {
		s.cancel()
	}
}

// SubmitSignInCallback finishes a browser sign-in whose callback could not
// reach this machine — the address the browser ended on, pasted — or a
// plugin's with the code its page showed.
func SubmitSignInCallback(id, raw string) error {
	signIns.Lock()
	s, ok := signIns.m[id]
	signIns.Unlock()
	if !ok {
		return errors.New("no such sign-in")
	}
	s.mu.Lock()
	code, ports, key := s.plugin != "", s.pluginPorts != nil, s.pluginKey != nil
	s.mu.Unlock()
	if code {
		return s.pluginCode(raw)
	}
	if ports {
		return s.pluginCallback(raw)
	}
	if key {
		return s.pastedPluginKey(raw)
	}
	if s.claude != nil {
		return s.claudePaste(raw)
	}
	return s.pastedCallback(raw)
}

// pastedCallback takes the address a sign-in's browser was sent back to,
// for a magpie that browser can't reach. Only this sign-in's own address is
// taken: its port and path, and its state. It goes through the handler the
// callback port serves, so it is checked and traded for the account just as
// the browser's own would be, and only once: whichever of the two comes
// first finishes the sign-in, and the other waits for how that went.
func (s *signInFlow) pastedCallback(raw string) error {
	s.mu.Lock()
	st, srv, redirect := s.st, s.srv, s.redirect
	s.mu.Unlock()
	if !st.PasteCallback || srv == nil {
		return errors.New("this sign-in can't be finished from a pasted address")
	}
	if st.State != "waiting" {
		return errors.New("this sign-in is over; start it again")
	}
	u, err := s.pastedBack(strings.TrimSpace(raw), redirect)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+u.Host+u.RequestURI(), nil)
	if err != nil {
		return err
	}
	rep := &pastedReply{h: http.Header{}}
	srv.Handler.ServeHTTP(rep, req)

	s.mu.Lock()
	claimed := s.claimed
	s.mu.Unlock()
	if !claimed {
		if st := s.status(); st.State == "failed" {
			return errors.New(st.Error)
		}
		return errors.New("that address didn't finish the sign-in; start it again")
	}
	select {
	case <-s.done:
	case <-ctx.Done():
		return errors.New("the sign-in is still finishing; magpie shows the account when it's done")
	}
	switch st := s.status(); st.State {
	case "done":
		return nil
	case "failed":
		return errors.New(st.Error)
	}
	return errors.New("the sign-in was canceled")
}

// pastedBack is the address a pasted callback stands for, in any of the
// shapes a user copies it: the whole address (with or without its
// http://), or the code in it, on its own or as code#state, which is
// this sign-in's address with that code.
func (s *signInFlow) pastedBack(raw, redirect string) (*url.URL, error) {
	notOurs := errors.New("that address isn't from this sign-in: paste the one its browser tab ended on")
	if u, ok := pastedAddress(raw); ok {
		if u.Scheme != "http" || u.RawQuery == "" {
			return nil, errors.New("paste the whole address the browser ended on, starting with http://")
		}
		if !s.ownCallback(u, redirect) {
			return nil, notOurs
		}
		return u, nil
	}
	code, state, hash := strings.Cut(raw, "#")
	if !codeLike(code) || hash && !codeLike(state) {
		return nil, errors.New("paste the whole address the browser ended on, or the code in it")
	}
	if hash && state != s.state {
		return nil, notOurs
	}
	u, err := url.Parse(redirect)
	if err != nil {
		return nil, err
	}
	u.RawQuery = url.Values{"code": {code}, "state": {s.state}}.Encode()
	return u, nil
}

// ownCallback says whether a pasted address is where this sign-in's page
// sends the browser back to.
func (s *signInFlow) ownCallback(u *url.URL, redirect string) bool {
	want, err := url.Parse(redirect)
	if err != nil || u.Port() != want.Port() {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
	default:
		return false
	}
	q := u.Query()
	return u.Path == want.Path && q.Get("state") == s.state
}

// pastedReply is what the callback handler answers a pasted address; only
// its status and where it sends the browser on to count.
type pastedReply struct {
	h    http.Header
	code int
}

func (p *pastedReply) Header() http.Header { return p.h }
func (p *pastedReply) WriteHeader(code int) {
	if p.code == 0 {
		p.code = code
	}
}
func (p *pastedReply) Write(b []byte) (int, error) {
	p.WriteHeader(http.StatusOK)
	return len(b), nil
}

// claim takes a sign-in's callback for one caller: the browser's own and a
// pasted address can both arrive, and a code is traded only once.
func (s *signInFlow) claim() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.State != "waiting" || s.claimed || s.finished {
		return false
	}
	s.claimed = true
	return true
}

// WaitSignIn blocks until a sign-in is over, for the command line.
func WaitSignIn(ctx context.Context, id string) (SignInState, error) {
	signIns.Lock()
	s, ok := signIns.m[id]
	signIns.Unlock()
	if !ok {
		return SignInState{}, errors.New("no such sign-in")
	}
	select {
	case <-s.done:
		return s.status(), nil
	case <-ctx.Done():
		s.cancel()
		if st := s.status(); st.State == "done" {
			return st, nil // the account was kept before the cancel reached it
		}
		return s.status(), ctx.Err()
	}
}

// installed notes how far the CLI's download is, while it installs.
func (s *signInFlow) installed(done, total int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.State == "installing" {
		s.st.InstallDone, s.st.InstallTotal = done, total
	}
}

func (s *signInFlow) status() SignInState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// finish records the outcome once and lets the callback server go. A
// sign-in done reads as done only once its account is shown again, so the
// window, seeing it done, finds the account listed.
func (s *signInFlow) finish(out SignInState) bool {
	s.mu.Lock()
	if s.finished || s.kept && out.State == "canceled" {
		s.mu.Unlock()
		return false
	}
	s.finished = true
	if out.State == "done" {
		agent, proxy, chosen := s.st.Agent, s.proxy, s.chosen
		s.mu.Unlock()
		// signing in again brings back an account removed from magpie
		_ = ShowAccount(agent)
		if chosen {
			// the proxy picked for it is the account's from now on
			if err := keepSignInProxy(agent, out.User, proxy); err != nil {
				out.Error = "signed in, but its proxy wasn't kept: " + err.Error()
			}
		}
		s.mu.Lock()
	}
	out.ID, out.Agent, out.URL, out.Code, out.Proxy = s.st.ID, s.st.Agent, s.st.URL, s.st.Code, s.st.Proxy
	// a sign-in's failure is shown, logged and pasted into reports: a
	// token a vendor's (or a plugin's) error quoted goes out of it here,
	// where every sign-in ends (QuotedReply)
	out.Error = redact.Scrub(out.Error)
	s.st = out
	stop, srv := s.stop, s.srv
	s.mu.Unlock()
	close(s.done)
	if stop != nil {
		stop()
	}
	if srv == nil {
		return true
	}
	go func() {
		// after the browser has had its page
		time.Sleep(time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	return true
}

func (s *signInFlow) callback(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/callback", "/auth/callback", "/oauth2callback", "/oauth-callback":
	case "/cancel":
		s.finish(SignInState{State: "canceled"})
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	if s.status().State != "waiting" {
		signInPage(w, false, "This sign-in is over", "Start it again from magpie.")
		return
	}
	if e := q.Get("error"); e != "" {
		msg := q.Get("error_description")
		if msg == "" {
			msg = e
		}
		s.finish(SignInState{State: "failed", Error: msg})
		signInPage(w, false, "Sign-in didn't finish", msg)
		return
	}
	if q.Get("state") != s.state || q.Get("code") == "" {
		// not ours: someone else's page, or a stale tab
		signInPage(w, false, "This link isn't from magpie's sign-in", "Start it again from magpie.")
		return
	}
	if !s.claim() {
		// its address was pasted too, and that one is being finished
		signInPage(w, false, "This sign-in is already finishing", "magpie shows the account when it's done.")
		return
	}
	ctx, cancel := context.WithTimeout(s.via(r.Context()), 30*time.Second)
	defer cancel()
	if app, ok := googleAppOf(s.st.Agent); ok {
		s.googleDone(ctx, w, app, q.Get("code"))
		return
	}
	if s.st.Agent == ChatGPTAPIID {
		s.siwcDone(ctx, w, q)
		return
	}
	l, err := s.exchange(ctx, q.Get("code"))
	traded := err == nil
	if err == nil {
		var using bool
		if err = keepLogin(ctx, func() (err error) { using, err = addLoginNamed(&l); return err }); err == nil {
			s.finish(SignInState{State: "done", User: l.User, Plan: l.Plan, Using: using})
			signInPage(w, true, "You're signed in", fmt.Sprintf("%s is added to magpie. You can close this tab.", l.User))
			return
		}
	} else {
		err = reachSaid(err, s.proxy)
	}
	s.finish(SignInState{State: "failed", Error: err.Error(), AfterPage: !traded})
	signInPage(w, false, "Sign-in didn't finish", err.Error())
}

// googleDone finishes a Gemini CLI or Antigravity sign-in: the account is
// kept beside the others, in use at once.
func (s *signInFlow) googleDone(ctx context.Context, w http.ResponseWriter, app googleApp, code string) {
	g, plan, err := googleExchange(ctx, app, code, s.verifier, s.redirect)
	traded := err == nil
	if err == nil {
		err = keepLogin(ctx, func() error { return addGoogleLogin(app.agent, g.user, plan, g.auth) })
	} else {
		err = reachSaid(err, s.proxy)
	}
	if err != nil {
		s.finish(SignInState{State: "failed", Error: err.Error(), AfterPage: !traded})
		signInPage(w, false, "Sign-in didn't finish", err.Error())
		return
	}
	using := false
	if own, ok := geminiOwnLogin(); ok && app.agent == "gemini" && strings.EqualFold(own.user, g.user) {
		using = true
	}
	s.finish(SignInState{State: "done", User: g.user, Plan: plan, Using: using})
	signInPage(w, true, "You're signed in", fmt.Sprintf("%s is added to magpie. You can close this tab.", g.user))
}

// exchange trades the code for tokens and makes them into a login.
func (s *signInFlow) exchange(ctx context.Context, code string) (savedLogin, error) {
	return codexExchange(ctx, code, s.verifier, s.redirect)
}

func postToken(ctx context.Context, tokenURL, ctype string, body []byte, out any) error {
	return postTokenAs(ctx, tokenURL, ctype, "", body, out)
}

// postTokenAs is postToken asked with bearer, a token already had, when it
// isn't "" (Google's IAM Credentials, which trades one for another).
func postTokenAs(ctx context.Context, tokenURL, ctype, bearer string, body []byte, out any) error {
	return postTokenWith(ctx, tokenURL, ctype, bearer, nil, body, out)
}

// postTokenWith is postTokenAs sent with the headers in h too (Codex's
// own, codexClientHeaders).
func postTokenWith(ctx context.Context, tokenURL, ctype, bearer string, h http.Header, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for k, v := range h {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Accept", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error            any    `json:"error"`
			ErrorDescription string `json:"error_description"`
			Detail           string `json:"detail"`
			Message          string `json:"message"` // Connect RPC errors
		}
		_ = json.Unmarshal(b, &e)
		msg := e.ErrorDescription
		if msg == "" {
			msg = e.Detail
		}
		if msg == "" {
			msg = e.Message
		}
		if msg == "" {
			if m, ok := e.Error.(map[string]any); ok {
				msg, _ = m["message"].(string)
			} else if s, ok := e.Error.(string); ok {
				msg = s
			}
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &tokenRefused{resp.StatusCode, msg}
	}
	return json.Unmarshal(b, out)
}

// tokenRefused is a token endpoint's refusal, as postToken answers it.
type tokenRefused struct {
	status int
	msg    string
}

func (e *tokenRefused) Error() string {
	return fmt.Sprintf("the sign-in was refused (%d): %s", e.status, e.msg)
}

// signInRefused says err is a token endpoint turning the sign-in itself
// away (revoked, expired, a client it no longer knows): a 4xx, but not a
// 408 or a 429, which say to ask again later. A 5xx, a network failure or
// a reply that can't be read is unknown, never signed out.
func signInRefused(err error) bool {
	var r *tokenRefused
	return errors.As(err, &r) && r.status >= 400 && r.status < 500 &&
		r.status != http.StatusRequestTimeout && r.status != http.StatusTooManyRequests
}

// claudeLogin is a Claude sign-in as magpie keeps it.
func claudeLogin(c claudeCredentials, acct map[string]any) (savedLogin, error) {
	email, _ := acct["emailAddress"].(string)
	if email == "" {
		return savedLogin{}, errors.New("Claude didn't say which account signed in")
	}
	auth, err := c.marshal()
	if err != nil {
		return savedLogin{}, err
	}
	profile, _ := json.Marshal(acct)
	return savedLogin{Agent: "claude", User: claudeUser(email, c.OAuth.SubscriptionType, acct), Plan: claudeLivePlan(c, "", acct), Auth: auth, Profile: profile}, nil
}

func codexExchange(ctx context.Context, code, verifier, redirect string) (savedLogin, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect},
		"client_id": {codexClientID}, "code_verifier": {verifier}}
	var tok struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	// sent as Codex sends it (codex-rs OAuthClient::exchange_code)
	h := http.Header{}
	codexClientHeaders(h, codexVersion())
	if err := postTokenWith(ctx, codexTokenURL, "application/x-www-form-urlencoded", "", h, []byte(form.Encode()), &tok); err != nil {
		return savedLogin{}, err
	}
	if tok.AccessToken == "" || tok.RefreshToken == "" || tok.IDToken == "" {
		return savedLogin{}, errors.New("ChatGPT sent back no token")
	}
	return codexLogin(tok.IDToken, tok.AccessToken, tok.RefreshToken, "")
}

// codexLogin is a ChatGPT sign-in as magpie keeps it: auth.json as `codex
// login` writes it. accountID is used when the ID token doesn't name one.
func codexLogin(idToken, accessToken, refreshToken, accountID string) (savedLogin, error) {
	id := jwtClaims(idToken)
	user := codexUser(id)
	if user == "" {
		return savedLogin{}, errors.New("ChatGPT didn't say which account signed in")
	}
	if a := claimString(id, "https://api.openai.com/auth", "chatgpt_account_id"); a != "" {
		accountID = a
	}
	auth, err := json.MarshalIndent(map[string]any{
		"OPENAI_API_KEY": nil,
		"auth_mode":      "chatgpt",
		"tokens": map[string]string{"id_token": idToken, "access_token": accessToken,
			"refresh_token": refreshToken, "account_id": accountID},
		"last_refresh": time.Now().UTC().Format(time.RFC3339Nano),
	}, "", "  ")
	if err != nil {
		return savedLogin{}, err
	}
	return savedLogin{Agent: "codex", User: user, Plan: claimString(id, "https://api.openai.com/auth", "chatgpt_plan_type"), Auth: auth}, nil
}

// addLogin keeps a freshly signed-in account. The agent is signed in to it
// too when it has no account yet, or had this one: the new tokens replace
// the old, so one refresh token stays in one place. Its kept usage
// reading goes (StaleAllowance): it was read under the old sign-in, and
// for a minute it would answer for the new one, a refusal and all.
func addLogin(l savedLogin) (using bool, err error) { return addLoginNamed(&l) }

// addLoginNamed is addLogin that gives in the name the account is kept
// by: a second workspace of one email is "email · workspace" (codexName),
// and what a sign-in does next by the account's name (the proxy picked
// for it, @zzstar101 on X) is done to it, not to the first workspace.
func addLoginNamed(in *savedLogin) (using bool, err error) { return addLoginAs(in, false) }

// addImportedLogin is addLogin for a sign-in brought in from a file
// (login_import.go). For an account magpie has already it is only the
// account's new credential (xjdata on X: an outside tool signs in to it
// again and hands magpie the new auth.json): the account stays on or off
// and paused or not as the user left it, and the agent stays signed in to
// the account it was. Its name, so its proxy and other settings, and its
// id are kept as for any sign-in anew.
func addImportedLogin(l savedLogin) (using bool, err error) { return addLoginAs(&l, true) }

// addLoginAs is addLoginNamed; update keeps an account magpie has as it
// was but for its credential (addImportedLogin).
func addLoginAs(in *savedLogin, update bool) (using bool, err error) {
	l := *in
	defer func() { // under the name it is kept by (codexName), once loginsMu is let go
		if err == nil {
			in.User = l.User
			StaleAllowance(l.Agent, l.User)
		}
	}()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	apart := claudeApart(l.Agent)
	if l.Agent == "claude" && !apart {
		// the sign-in Claude Code has is read, kept and maybe written
		// over below: not while it refreshes it (#4532)
		release, err := claudeRefreshLocks()
		if err != nil {
			return false, err
		}
		defer release()
		forgetClaudeCredential()
	}
	l.Seen = time.Now().UTC().Truncate(time.Second)
	if l.Agent == "claude" {
		// a run still going on the sign-in it had leaves that one's end in
		// the account's directory, which is not this one's (#11245)
		l.DirMark = newClaudeDirMark()
	}
	live, signedIn := liveLogin(l.Agent)
	ls := readLogins()
	l.User = codexName(ls, l)
	// kept apart from Claude Code, the first account too is magpie's
	// alone, in its own directory (claude_isolated.go)
	using = !apart && (!signedIn || sameLogin(live, l))
	var had *savedLogin
	if i := slices.IndexFunc(ls, func(x savedLogin) bool { return sameLogin(x, l) }); update && i >= 0 {
		had = &savedLogin{On: ls[i].On, Paused: ls[i].Paused, OffUntil: ls[i].OffUntil}
	}
	if had != nil {
		// an account kept beside the agent's own stays so: the agent is
		// signed in to it only when it was already
		using = signedIn && sameLogin(live, l)
	}
	if l.Agent == "claude" && claudeSetupToken(l.Auth) != "" {
		// Claude Code itself can't be signed in to a setup-token: the
		// account is magpie's alone, its own sign-in left as it is
		using = false
	}
	if l.AccessOnly {
		// kept access token only: Codex would renew it, so it is magpie's
		// alone, and never the one Codex holds here or in another folder
		if signedIn && (sameLogin(live, l) || sameRefresh(live.Auth, l.Auth)) || codexHeldFolder(ls, l) != "" {
			return false, errAccessOnlyHeld
		}
		using = false
	}
	if first := claudeStandIn(ls); !signedIn && !apart && l.Agent == "claude" && first != "" {
		// logged out of Claude Code with accounts in magpie: it stays so,
		// as the user left it (a claude.ai sign-in beside magpie's token
		// has Claude Code warn), and the account is magpie's alone. The
		// one served first till now, seen last, stays on behind it.
		using = false
		for i := range ls {
			if ls[i].Agent == "claude" && strings.EqualFold(ls[i].User, first) && !ls[i].Paused && !sameLogin(ls[i], l) {
				ls[i].On = true
			}
		}
	}
	if signedIn && !using {
		// the current account, as fresh as the agent has it
		live.Seen = l.Seen
		ls = upsertLogin(ls, live)
	}
	// signed in again to an account Codex keeps in another of its folders
	// (CODEX_HOME=…, charliepu on Discord): the new tokens go there, where
	// Codex and magpie both read it, or the next look would read the old
	// ones back over them
	held := ""
	if l.Agent == "codex" && !using && !l.AccessOnly {
		held = codexHeldFolder(ls, l)
		l.Home = held
	}
	// a second account is in use beside the first straight away, as a
	// second key is: it takes over when the first runs out
	l.On = !using
	if had != nil {
		// as the user left it: one they turned off isn't turned on again
		l.On = !using && had.On
		l.Paused = had.Paused
		l.OffUntil = had.OffUntil
	}
	// the credential is stored first: a keychain write that fails (the
	// login keychain out of reach over ssh, #4563) leaves logins.json as
	// it was, the account not kept, so signing in again or importing the
	// same file another time isn't told it is already there
	if held != "" {
		if err := saveCodexLogin(held, l.Auth); err != nil {
			return false, err
		}
		forgetCodexSignInGone(held)
	}
	if using {
		switch l.Agent {
		case "codex":
			// where Codex's config.toml keeps it (#2367)
			err = saveCodexLogin(codexHome(), l.Auth)
		case "claude":
			err = putClaudeLogin(l)
		}
		if err != nil {
			return false, err
		}
	}
	var previousClaude string
	if l.Agent == "claude" {
		previousClaude = claudeVersionIn(ls, l.User)
	}
	ls = upsertLogin(ls, l)
	if err := writeLogins(ls); err != nil {
		return false, err
	}
	if l.Agent == "claude" {
		// signed in afresh: what Claude Code kept for it beside the
		// agent's own is an older sign-in, and gives way
		forgetClaudeDir(l.User)
		if v := claudeVersionIn(ls, l.User); v != "" && v != previousClaude {
			forgetClaudeUsageRefusal(l.User)
		}
	}
	loginsSeenAt.Store(0)
	forgetAccountCaches()
	return using, nil
}

// codexHeldFolder is the other Codex folder that holds l's account now,
// as saved in ls (Home, codexHomeLogins): "" when none does.
func codexHeldFolder(ls []savedLogin, l savedLogin) string {
	for _, x := range ls {
		if x.Agent != "codex" || x.Home == "" || !sameLogin(x, l) {
			continue
		}
		if in, ok := codexLoginIn(x.Home); ok && sameLogin(in, l) {
			return x.Home
		}
	}
	return ""
}

// signInPage is what the browser shows at the end of an account's sign-in.
func signInPage(w http.ResponseWriter, ok bool, title, msg string) {
	status := http.StatusOK
	if !ok {
		status = http.StatusBadRequest
	}
	signinpage.Write(w, status, ok, title, msg)
}
