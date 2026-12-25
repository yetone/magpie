package provider

// Adding a Claude account is Claude Code's own `claude auth login`, run by
// magpie in a config directory of its own: the sign-in page, the tokens and
// who signed in are all Claude Code's, and magpie asks Anthropic nothing.
// magpie takes the link Claude Code would open (it is the browser Claude
// Code is given), hands it to its window, and keeps the account Claude Code
// signed in to once it is done.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/wslrun"
)

// claudeCLISignIn is a `claude auth login` magpie is running.
type claudeCLISignIn struct {
	mu   sync.Mutex
	in   io.WriteCloser // where the code its page shows is typed
	port string         // where it waits for the browser, from the link it opened
	path string         // and the path it waits on there
	// state is the opened link's: its listener takes only that one, so a
	// pasted address is checked against it, and a code on its own sent
	// there is given it
	state string
	// codeState is the printed link's, which Claude's code page puts after
	// a code's #: a pasted code#state is checked against it, and a code on
	// its own typed in is given it, as Claude Code takes a code only as
	// code#state. "" when the printed link carries none: from 2.1.341 it
	// is claude.ai/oauth/authorize?z-<challenge>, printed before Claude
	// Code asks anything of Anthropic, so the state that page shows is one
	// magpie never saw, and Claude Code types in whatever comes after the
	// # (altcome on Discord)
	codeState string
}

// openedURLEnv names the file the browser Claude Code is given (magpie
// itself, TookOpenedURL) writes the page it was asked to open to.
const openedURLEnv = "MAGPIE_OPENED_URL"

// claudeURLOpener is the browser `claude auth login` is given; a var so
// tests can give another.
var claudeURLOpener = func() string {
	exe, _ := os.Executable()
	return exe
}

// TookOpenedURL is magpie run as the browser of a `claude auth login` it
// started: the page is written down for magpie's window to open, and
// nothing else runs.
func TookOpenedURL(args []string) bool {
	f := os.Getenv(openedURLEnv)
	if f == "" || len(args) != 1 || !strings.HasPrefix(args[0], "https://") {
		return false
	}
	_ = os.WriteFile(f, []byte(args[0]), 0o600)
	return true
}

// claudeSignInEnv is env for a Claude Code that signs in to config
// directory dir: none of the wiring that would point it elsewhere.
func claudeSignInEnv(env []string, dir string) []string {
	out := make([]string, 0, len(env)+2)
	for _, kv := range withoutClaudeWiring(env) {
		switch k, _, _ := strings.Cut(kv, "="); k {
		case "CLAUDE_CONFIG_DIR", "CLAUDE_SECURESTORAGE_CONFIG_DIR", "CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "BROWSER", openedURLEnv:
			continue
		}
		out = append(out, kv)
	}
	return append(out, "CLAUDE_CONFIG_DIR="+dir)
}

// claudeCLI is the Claude Code a sign-in runs: this machine's, or, on
// Windows without one, the one installed in a running WSL distro, which
// signs in to the config directory magpie gives it all the same (wslrun).
type claudeCLI struct {
	path string
	wsl  *wslrun.Tool
}

func findClaudeCLI() (claudeCLI, bool) {
	if p := claudeExecutable(); p != "" {
		return claudeCLI{path: p}, true
	}
	if t, ok := wslrun.Find("claude"); ok {
		return claudeCLI{wsl: &t}, true
	}
	return claudeCLI{}, false
}

// ClaudeInWSL is the WSL distro the gateway runs Claude Code in, when there
// is none on Windows itself and one was found there; "" otherwise. It never
// waits on WSL: until a look has been made, one starts and "" comes back.
func ClaudeInWSL() string {
	if !wslrun.On || claudeExecutable() != "" {
		return ""
	}
	if t, ok := wslrun.Known("claude"); ok {
		return t.Distro
	}
	if lookingInWSL.CompareAndSwap(false, true) {
		go func() {
			defer lookingInWSL.Store(false)
			wslrun.Find("claude")
		}()
	}
	return ""
}

var lookingInWSL atomic.Bool

func (c claudeCLI) command(ctx context.Context, args ...string) *exec.Cmd {
	if c.wsl != nil {
		return c.wsl.Command(ctx, args...)
	}
	return proc.CommandContext(ctx, c.path, args...)
}

func (c claudeCLI) probe(ctx context.Context, args ...string) *exec.Cmd {
	if c.wsl != nil {
		return c.wsl.Probe(ctx, args...)
	}
	return proc.ProbeContext(ctx, c.path, args...)
}

// env is env for a sign-in's Claude Code: for one in WSL, what of it goes
// in, its config directory and browser told by their paths there.
func (c claudeCLI) env(env []string) []string {
	if c.wsl == nil {
		return env
	}
	return c.wsl.Env(env, "CLAUDE_CONFIG_DIR/p", "BROWSER/p", openedURLEnv+"/p")
}

// proxied is env told the proxy choice names (netproxy.With), a SOCKS
// one bridged: Claude Code is built with Bun, which takes only http:// and
// https:// proxies (#2651). One in a WSL distro reaches the bridge only
// when the distro shares Windows' loopback.
func (c claudeCLI) proxied(choice string, env []string) ([]string, error) {
	return netproxy.EnvForBunWith(choice, env, c.wsl == nil || c.wsl.Host == "")
}

// startClaudeSignIn runs `claude auth login` and gives the window the page
// to open: the one Claude Code would have opened, which comes back to it on
// this machine, or, when it opened none, the one it prints, whose page
// shows a code to paste.
func startClaudeSignIn(s *signInFlow) error {
	cli, ok := findClaudeCLI()
	if !ok {
		return errors.New("install Claude Code first, the `claude` command line (the Claude desktop app is not it): magpie signs in to Claude through it; " + claudecode.Hint())
	}
	if err := os.MkdirAll(claudeDirsRoot(), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(claudeDirsRoot(), "signin-")
	if err != nil {
		return err
	}
	cleanup := func() {
		clearClaudeDir(dir)
		_ = os.RemoveAll(dir)
	}
	opened := filepath.Join(dir, ".opened-url")
	env := append(claudeSignInEnv(os.Environ(), dir), "BROWSER="+claudeURLOpener(), openedURLEnv+"="+opened)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := cli.command(ctx, "auth", "login", "--claudeai")
	cmd.Dir = dir
	// through the proxy the account's requests will go through (#1663)
	env, err = cli.proxied(s.proxy, env)
	if err != nil {
		cancel()
		cleanup()
		return err
	}
	cmd.Env = cli.env(env)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		cleanup()
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		cleanup()
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		return err
	}
	cl := &claudeCLISignIn{in: in}
	s.mu.Lock()
	s.stop, s.claude = cancel, cl
	s.mu.Unlock()

	printed := make(chan string, 1)
	exited := make(chan string, 1)
	var said lastSaid
	claudeLogins.Add(1)
	go func() {
		defer claudeLogins.Done()
		sc := bufio.NewScanner(out)
		var tail []string
		seen := false
		for sc.Scan() {
			line := strings.TrimSpace(ansi.ReplaceAllString(sc.Text(), ""))
			if u := cursorLoginURL.FindString(line); u != "" {
				// its state is kept here, as it is read, and not by the
				// loop that waits for a link: that loop is gone once the
				// opened link is shown, and a printed link read after it
				// would never be held to (CI, 4049a5359e)
				if !seen {
					seen = true
					cl.mu.Lock()
					cl.codeState = linkState(u)
					cl.mu.Unlock()
				}
				select {
				case printed <- u:
				default:
				}
				continue
			}
			if line = strings.TrimSpace(strings.TrimPrefix(line, "Paste code here if prompted >")); line != "" {
				tail = append(tail, line)
				said.set(line)
			}
		}
		err := cmd.Wait()
		cancel()
		forgetAccountCaches()
		msg := "claude auth login didn't finish"
		if n := len(tail); n > 0 {
			msg = tail[n-1]
		}
		if old := claudeTooOld(cli, tail); old != "" {
			msg = old
		}
		// Claude Code's own words for a token exchange that failed, after
		// the browser came back to it or a code was typed in: Claude's
		// page was done by then, and the browser's own may say "signed
		// in" (its listener sends it to the success page either way)
		afterPage := claudeExchangeFailed(msg)
		// a proxy that failed the token exchange says which, and what to do
		msg = claudeProxySaid(msg, s.proxy)
		if err == nil {
			l, lerr := claudeSignedIn(cli, dir, s.proxy)
			if lerr == nil {
				var using bool
				if lerr = s.keep(func() (err error) { using, err = addLogin(l); return err }); lerr == nil {
					cleanup()
					s.finish(SignInState{State: "done", User: l.User, Plan: l.Plan, Using: using})
					return
				}
			}
			msg = lerr.Error()
		}
		cleanup()
		exited <- msg
		s.finish(SignInState{State: "failed", Error: msg, AfterPage: afterPage && err != nil})
	}()

	// Claude Code makes two links: the one it opens, which sends the
	// browser back to its listener on this machine, and the one it prints,
	// whose page shows a code to type in. Up to 2.1.340 both carried one
	// state; 2.1.341's printed link carries none (codeState). A sign-in for a browser on another computer (away) is given the
	// printed one, as its page ends somewhere that computer can show
	// (YaCo on Discord); any other, the opened one. Either way both are
	// taken: the code or the address, whichever the user pastes.
	var link, openedURL string
	graceUp := false
	grace := time.After(linkWait)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	show := func(u string, code bool) {
		s.mu.Lock()
		s.st.URL, s.st.PasteCallback, s.st.PasteCode = u, !code, code
		s.mu.Unlock()
	}
	for {
		if openedURL == "" {
			if b, err := os.ReadFile(opened); err == nil && len(b) > 0 {
				openedURL = strings.TrimSpace(string(b))
				port, path := claudeCallback(openedURL)
				cl.mu.Lock()
				cl.port, cl.path, cl.state = port, path, linkState(openedURL)
				cl.mu.Unlock()
				if link == "" {
					// the printed one is on its way
					grace = time.After(3 * time.Second)
				}
			}
		}
		switch {
		case !s.away && openedURL != "":
			show(openedURL, false)
			return nil
		case link != "" && (graceUp || s.away && openedURL != ""):
			show(link, true)
			return nil
		case graceUp && openedURL != "":
			show(openedURL, false)
			return nil
		case graceUp:
			cancel()
			return claudeNoLink(cli, said.get())
		}
		select {
		case u := <-printed:
			link = u
			if openedURL == "" {
				// the page it opens, if it opens one, is on its way
				grace = time.After(3 * time.Second)
			}
		case msg := <-exited:
			return errors.New(msg)
		case <-grace:
			graceUp = true
		case <-tick.C:
		}
	}
}

// claudeExchangeFailed says whether a line is Claude Code's end of `auth
// login` when trading the code for the account failed: "Login failed: …"
// (2.1.316, as a run of it through a dead proxy said it) or "Couldn't log
// in: …" (2.1.337, as YaCo's card said it).
func claudeExchangeFailed(line string) bool {
	for _, p := range []string{"Login failed:", "Couldn't log in:", "Couldn’t log in:"} {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

// linkState is the state a sign-in link carries.
func linkState(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return u.Query().Get("state")
}

// claudeLogins counts the runs of `claude auth login` still going on,
// to the end of what each does after the CLI exits (the account added, its
// folder removed). A sign-in that gave up has killed its run, but the run
// may still be letting go; tests wait for it before the next one starts.
var claudeLogins sync.WaitGroup

// lastSaid is the last line a login command printed, which says why
// there's no link.
type lastSaid struct {
	mu   sync.Mutex
	line string
}

func (l *lastSaid) set(s string) { l.mu.Lock(); l.line = s; l.mu.Unlock() }

func (l *lastSaid) get() string { l.mu.Lock(); defer l.mu.Unlock(); return l.line }

// claudeNoLink is the error of a `claude auth login` that gave no link in
// linkWait: what it last printed, or, when it printed nothing at all, the
// program that was run, which may be a script that never starts Claude
// Code (deluxe on Discord: a mise wrapper running itself), and how to see
// what it does.
func claudeNoLink(cli claudeCLI, last string) error {
	if last != "" {
		return errors.New("claude auth login gave no link to open: " + last)
	}
	if cli.path == "" {
		return fmt.Errorf("claude auth login gave no link to open and printed nothing in %s", linkWait)
	}
	return fmt.Errorf("claude auth login gave no link to open: %s printed nothing in %s; run `%s auth login` in a terminal to see what it does", cli.path, linkWait, cli.path)
}

// claudeCallback is the port and path a Claude sign-in page sends the
// browser back to on this machine, "" when it sends it elsewhere.
func claudeCallback(link string) (port, path string) {
	u, err := url.Parse(link)
	if err != nil {
		return "", ""
	}
	r, err := url.Parse(u.Query().Get("redirect_uri"))
	if err != nil || !isLoopback(r.Hostname()) {
		return "", ""
	}
	return r.Port(), r.Path
}

func isLoopback(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// claudeSignedIn is the account `claude auth login` signed in to in config
// directory dir, as magpie keeps it: the sign-in Claude Code kept, and who
// it says that is, asked through the sign-in's proxy.
func claudeSignedIn(cli claudeCLI, dir, proxy string) (savedLogin, error) {
	c, ok := readClaudeDir(dir)
	if !ok {
		return savedLogin{}, errors.New("Claude Code signed in, but kept no sign-in magpie can read")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := cli.probe(ctx, "auth", "status", "--json")
	cmd.Dir = dir
	env, err := cli.proxied(proxy, claudeSignInEnv(os.Environ(), dir))
	if err != nil {
		return savedLogin{}, err
	}
	cmd.Env = cli.env(env)
	b, _ := proc.OutputOf(cmd)
	var status struct {
		Email            string `json:"email"`
		OrgName          string `json:"orgName"`
		SubscriptionType string `json:"subscriptionType"`
	}
	_ = json.Unmarshal(b, &status)
	acct := map[string]any{}
	if pb, err := os.ReadFile(filepath.Join(dir, ".claude.json")); err == nil {
		var profile struct {
			OAuthAccount map[string]any `json:"oauthAccount"`
		}
		if json.Unmarshal(pb, &profile) == nil && profile.OAuthAccount != nil {
			acct = profile.OAuthAccount
		}
	}
	if _, ok := acct["emailAddress"].(string); !ok && status.Email != "" {
		acct["emailAddress"] = status.Email
	}
	if _, ok := acct["organizationName"].(string); !ok && status.OrgName != "" {
		acct["organizationName"] = status.OrgName
	}
	if c.OAuth.SubscriptionType == "" {
		c.OAuth.SubscriptionType = status.SubscriptionType
	}
	return claudeLogin(c, acct)
}

// claudePaste finishes a Claude sign-in from what its page left, in any
// of the shapes a user copies it: the address a browser that couldn't
// reach this machine ended on (with or without its http://), handed to
// the `claude auth login` waiting for it there; or the code Claude's page
// shows, as code#state, on its own, or in the platform.claude.com
// address that page has, typed into `claude auth login` as one types it.
// A code on its own goes where the link the sign-in gave sends it: to the
// listener for the opened link's, typed in for the printed one's.
// A code is held to the printed link's state only when that link carries
// one (codeState): Claude Code itself types in whatever follows the #, and
// Anthropic's token exchange is what refuses another sign-in's code.
func (s *signInFlow) claudePaste(raw string) error {
	raw = strings.TrimSpace(raw)
	s.mu.Lock()
	st, cl := s.st, s.claude
	s.mu.Unlock()
	if st.State != "waiting" {
		return errors.New("this sign-in is over; start it again")
	}
	cl.mu.Lock()
	port, path, state, codeState, in := cl.port, cl.path, cl.state, cl.codeState, cl.in
	cl.mu.Unlock()
	// what another `claude auth login` gave: an earlier try, another tab,
	// or another sign-in card
	notOurs := errors.New("that is from another Claude sign-in, not the link on this card: start the sign-in again and open only the link this card shows")
	noHash := errors.New("paste the whole code Claude's page shows, with the part after its #")
	var back url.Values // for the listener
	var typed string    // for its prompt
	if u, ok := pastedAddress(raw); ok {
		q := u.Query()
		switch {
		case isLoopback(u.Hostname()):
			if port == "" || u.Port() != port || q.Get("code") == "" || state != "" && q.Get("state") != state {
				return notOurs
			}
			back = q
		case strings.EqualFold(u.Hostname(), claudeTokenHost) && u.Path == "/oauth/code/callback" && codeLike(q.Get("code")):
			got := q.Get("state")
			switch {
			case got == "" && codeState == "":
				return noHash
			case got == "":
				got = codeState
			case codeState != "" && got != codeState:
				return notOurs
			}
			typed = q.Get("code") + "#" + got
		default:
			return errors.New("that address is neither Claude's code page nor the one this computer's sign-in ends on: paste the code Claude's page shows")
		}
	} else if code, got, hash := strings.Cut(raw, "#"); codeLike(code) && (!hash || codeLike(got)) {
		switch {
		case hash && codeState != "" && got != codeState:
			return notOurs
		case hash:
			typed = raw
		case st.PasteCallback && port != "" && state != "":
			back = url.Values{"code": {code}, "state": {state}}
		case codeState == "":
			return noHash
		default:
			typed = code + "#" + codeState
		}
	} else {
		return errors.New("paste the code Claude's page shows, or the whole address the browser ended on")
	}
	if back != nil {
		if path == "" {
			path = "/callback"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:"+port+path+"?"+back.Encode(), nil)
		if err != nil {
			return err
		}
		c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := c.Do(req)
		if err != nil {
			return errors.New("Claude Code didn't take that address: " + err.Error())
		}
		res.Body.Close()
	} else if _, err := io.WriteString(in, typed+"\n"); err != nil {
		return errors.New("the sign-in is over; start it again")
	}
	select {
	case <-s.done:
	case <-time.After(time.Minute):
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

// pastedAddress is a pasted sign-in address: an http(s) one, or one to
// this machine copied without its scheme ("localhost:54545/callback?…",
// as some address bars give it).
func pastedAddress(raw string) (*url.URL, bool) {
	if strings.ContainsAny(raw, " \t\n") {
		return nil, false
	}
	lo := strings.ToLower(raw)
	for _, h := range []string{"localhost:", "127.0.0.1:", "[::1]:"} {
		if strings.HasPrefix(lo, h) {
			raw = "http://" + raw
			break
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	return u, true
}

// codeLike says whether s could be an OAuth code or state: the URL-safe
// characters they are made of, and nothing else (a sentence pasted by
// mistake isn't typed into a sign-in).
func codeLike(s string) bool {
	if s == "" || len(s) > 4096 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("-._~", r):
		default:
			return false
		}
	}
	return true
}

// claudeTooOld is what a sign-in says when the Claude Code it ran doesn't
// know `auth login --claudeai`: that Claude Code is too old, which one, and
// how to update it, rather than its own "error: unknown option
// '--claudeai'" (zi_xiang5806 on X: 2.1.38 first on PATH). "" when what it
// said is something else.
func claudeTooOld(cli claudeCLI, said []string) string {
	var why string
	for _, l := range said {
		if lo := strings.ToLower(l); strings.Contains(lo, "unknown option") || strings.Contains(lo, "unknown command") {
			why = l
			break
		}
	}
	if why == "" {
		return ""
	}
	which := "Claude Code"
	if cli.wsl != nil {
		which += " in WSL (" + cli.wsl.Distro + ")"
	} else if cli.path != "" {
		if v := claudecode.VersionOf(cli.path); v != "" {
			which += " " + v
		}
		which += " at " + cli.path
	}
	return fmt.Sprintf("%s is too old to sign in to Claude (it said %q): update it with `claude update`, or `npm install -g @anthropic-ai/claude-code@latest` when npm installed it, then try again", which, why)
}
