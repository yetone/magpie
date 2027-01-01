package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// StartPluginSignIn begins signing in to a plugin's provider (OpenCode's
// id) with its OAuth method, the method's questions answered: the page to
// open, then either the plugin notices on its own or the code the page
// shows is pasted back (SubmitSignInCallback). SignInStatus follows it,
// as it does a built-in sign-in; its Agent is the provider's magpie id.
// The account goes beside those signed in already, or replaces the one it
// is: the one it was started for (o.User, Sign in again on its row) first,
// so a sign-in to that account renews its row and never adds it twice. A
// built-in moved onto its plugin installs the CLI it runs through
// first, as the built-in's sign-in did.
func StartPluginSignIn(id string, method int, inputs map[string]string) (SignInState, error) {
	return StartPluginSignInWith(id, method, inputs, SignInOptions{})
}

// StartPluginSignInWith is StartPluginSignIn through the proxy o picks,
// else the one the provider's requests go through (#1663).
func StartPluginSignInWith(id string, method int, inputs map[string]string, o SignInOptions) (SignInState, error) {
	if settings.AccountDiscoveryOff() {
		return SignInState{}, errAccountDiscoveryOff
	}
	s := &signInFlow{done: make(chan struct{})}
	if err := s.pickProxy(PluginID(id), o); err != nil {
		return SignInState{}, err
	}
	s.st = SignInState{ID: randomToken(9), Agent: PluginID(id), State: "waiting", Proxy: s.proxy}
	cli, install := pluginCLI(id)
	var installing context.Context
	if install {
		s.st.State, s.st.Installing = "installing", cli.Name
		// through the proxy the sign-in takes: a plugin's own installer
		// downloads with the plugin's fetch (plugin.InstallCLI)
		installing, s.stop = context.WithCancel(s.via(context.Background()))
		// the plugin's download, shown under "Installing {cli}…": a
		// spinner alone through OpenCode's 113 MB read as stuck
		// (tmr11235 on X)
		installing = WithInstallProgress(installing, s.installed)
	} else if err := s.pluginBegin(id, method, inputs); err != nil {
		return SignInState{}, err
	}
	// A plugin must explicitly isolate both sign-ins. Shared browser
	// listeners and methods with a single login still replace the old one.
	st := s.status()
	var replaced []*signInFlow
	signIns.Lock()
	for sid, o := range signIns.m {
		o.mu.Lock()
		replace := o.st.Agent == st.Agent && !(s.parallel && o.parallel)
		o.mu.Unlock()
		if replace {
			replaced = append(replaced, o)
			delete(signIns.m, sid)
		}
	}
	signIns.m[st.ID] = s
	signIns.Unlock()
	for _, o := range replaced {
		o.cancel() // may wait for the plugin, so not under the lock
	}
	if install {
		go func() {
			err := installCLI(installing, cli)
			if err == nil {
				forgetAccountCaches()
				err = s.pluginBegin(id, method, inputs)
			}
			if err != nil {
				s.finish(SignInState{State: "failed", Error: err.Error()})
			}
		}()
	}
	return s.status(), nil
}

// pluginRunsCLI are the plugins (by OpenCode's id) that sign in with the
// vendor's CLI themselves, as the built-in did: the community Grok plugin
// runs `grok login`. One installed beside the built-in, not moved onto,
// said "install Grok Build first: curl … | bash", which a magpie in Docker
// has no shell to run; its CLI is installed first, as a moved one's is.
var pluginRunsCLI = map[string]bool{"grok": true}

// pluginCLI is the vendor CLI a plugin's sign-in (OpenCode's id) runs
// through and this machine lacks: a moved built-in's, one in
// pluginRunsCLI, or one the plugin says it installs itself (auth.cli,
// plugin.CLI). The last is how agy-cli has agy installed in a container,
// as Claude's sign-in downloads Claude Code there (niuniu_8964 on X).
func pluginCLI(id string) (agentCLI, bool) {
	if PluginServes(PluginID(id)) {
		return missingCLI(PluginID(id))
	}
	if pluginRunsCLI[id] {
		return missingCLI(id)
	}
	if pp, ok := PluginOf(PluginID(id)); ok && pp.CLI != nil {
		c := ownCLI(id, *pp.CLI)
		if c.find() == "" {
			return c, true
		}
	}
	return agentCLI{}, false
}

// ownCLI is the CLI a plugin installs itself, as an agentCLI: found when
// the plugin says it is installed, installed by the plugin. A plugin that
// can't be asked counts it as there: its authorize says what is missing,
// as it did before it could install anything.
func ownCLI(id string, c plugin.CLI) agentCLI {
	return agentCLI{
		Name: c.Name,
		find: func() string {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if in, err := plugin.CLIInstalled(ctx, id); err == nil && !in {
				return ""
			}
			return c.Name
		},
		native: func(ctx context.Context) error { return plugin.InstallCLIProgress(ctx, id, InstallProgress(ctx)) },
		manual: c.Manual,
	}
}

// PluginCLIMissing is the name of the vendor CLI a plugin's sign-in runs
// through and this machine lacks (Grok Build for Grok's), "" when there is
// none to install. The command line's sign-in installs it first, as
// StartPluginSignIn does; without it, `magpie plugin login grok` in Docker
// said "install Grok Build first: curl … | bash", which the image has no
// curl to run (#2223).
func PluginCLIMissing(id string) string {
	c, ok := pluginCLI(id)
	if !ok {
		return ""
	}
	return c.Name
}

// InstallPluginCLI installs the CLI PluginCLIMissing names, with its
// vendor's installer or, where that can't run, as it installs it.
func InstallPluginCLI(ctx context.Context, id string) error {
	c, ok := pluginCLI(id)
	if !ok {
		return nil
	}
	if err := installCLI(ctx, c); err != nil {
		return err
	}
	forgetAccountCaches()
	return nil
}

// pluginBegin asks the plugin for the page to open and waits for the
// sign-in to finish there, or for the code the page shows.
func (s *signInFlow) pluginBegin(id string, method int, inputs map[string]string) error {
	ctx, cancel := context.WithTimeout(s.via(context.Background()), time.Minute)
	// signed in to again from its row: kept there when it is that account
	a, err := plugin.AuthorizeAgain(ctx, id, method, inputs, PluginAccountKey(id, s.user))
	cancel()
	if err != nil {
		return err
	}
	wait, stop := context.WithTimeout(context.Background(), signInTimeout)
	s.mu.Lock()
	if s.st.State != "waiting" && s.st.State != "installing" {
		// canceled while the CLI was installed
		s.mu.Unlock()
		stop()
		if a.Method == "code" {
			plugin.CancelAuthorization(a.Session)
		}
		return nil
	}
	s.st.State, s.st.Installing, s.st.InstallDone, s.st.InstallTotal = "waiting", "", 0, 0
	s.st.URL, s.st.Instructions, s.st.Code, s.st.Opened = a.URL, a.Instructions, codeIn(a.Instructions), a.Opened
	s.stop, s.pluginWait = stop, wait
	if a.Method == "code" {
		s.st.PasteCode, s.plugin, s.parallel = true, a.Session, a.Parallel
	} else if PluginPastesCallback(id, a.URL) {
		// a browser that can't reach the plugin's port here ends on a page
		// that won't load: its address finishes it
		s.st.PasteCallback, s.pluginPorts = true, loopbackPorts(a.URL)
	} else if m, keys, ok := pluginKeyMethod(id); ok && m != method {
		// its page posts where nothing can be pasted: a key made on the
		// keys page finishes it
		s.st.PasteKey, s.st.KeysURL, s.pluginKey = true, keys, &pluginKeyWay{id: id, method: m}
	}
	s.mu.Unlock()
	if a.Method == "code" {
		go func() {
			<-wait.Done()
			if errors.Is(wait.Err(), context.DeadlineExceeded) {
				s.finish(SignInState{State: "failed", Error: "the sign-in timed out; start it again"})
			}
			st := s.status()
			if st.State != "done" {
				// Cancellation may have won just as the callback was sent.
				// The host ignores a session already taken by a callback.
				plugin.CancelAuthorization(a.Session)
			}
			// Independent flows aren't removed by the next sign-in. Leave
			// their outcome available for polling for another ten minutes.
			if a.Parallel {
				time.AfterFunc(10*time.Minute, func() {
					signIns.Lock()
					if signIns.m[st.ID] == s {
						delete(signIns.m, st.ID)
					}
					signIns.Unlock()
				})
			}
		}()
	} else {
		go s.askPlugin(func() (plugin.Saved, error) { return plugin.Finish(wait, a.Session, "") })
	}
	return nil
}

// askPlugin runs step, a plugin's last one that keeps the account, and
// records its outcome. Of two at once (the page's own callback, and a key
// pasted instead) one that kept nothing leaves it to the other. None
// begins once the sign-in is cancelled.
func (s *signInFlow) askPlugin(step func() (plugin.Saved, error)) (plugin.Saved, error) {
	s.mu.Lock()
	if s.canceled || s.finished {
		s.mu.Unlock()
		return plugin.Saved{}, errSignInOver
	}
	s.asking++
	s.mu.Unlock()
	saved, err := step()
	s.mu.Lock()
	s.asking--
	last := s.asking == 0
	s.mu.Unlock()
	if err == nil || last {
		s.pluginDone(saved, err)
	}
	return saved, err
}

// cancelWait is how long a cancel waits for a plugin's step that is under
// way: longer than the plugin host is given for its last word.
const cancelWait = 10 * time.Second

// cancel gives the sign-in up. A plugin keeps the account in its own host,
// so what its step came to is asked first: cancelled, and nothing is kept,
// or the account was kept before the cancel reached it, and the sign-in
// reads as done, as the account is listed (#5532). keep is the same for
// the accounts magpie keeps itself.
func (s *signInFlow) cancel() {
	s.mu.Lock()
	s.canceled = true
	stop, asking := s.stop, s.asking > 0
	s.mu.Unlock()
	if asking && stop != nil {
		stop()
		select {
		case <-s.done:
		case <-time.After(cancelWait):
		}
	}
	s.finish(SignInState{State: "canceled"})
}

// deviceCode is the code a device sign-in's instructions ask to check on
// the vendor's page ("Confirm the code ABCD-EFGH on Factory's page", Cline's
// "the code is ABCD-1234").
var deviceCode = lazyre.New(`(?i:\bcode(?:\s+is)?):?\s+([A-Z0-9]+(?:-[A-Z0-9]+)+|[A-Z0-9]{6,})\b`)

// codeIn is that code, shown to copy as the built-in's was.
func codeIn(instructions string) string {
	if m := deviceCode.FindStringSubmatch(instructions); m != nil {
		return m[1]
	}
	return ""
}

// pluginCode finishes a plugin's sign-in with the code its page showed.
func (s *signInFlow) pluginCode(code string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return errors.New("paste the code the sign-in page showed")
	}
	s.mu.Lock()
	if s.plugin == "" || s.finished {
		s.mu.Unlock()
		return errors.New("this sign-in is over; start it again")
	}
	session, wait := s.plugin, s.pluginWait
	s.plugin = ""
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(wait, 2*time.Minute)
	defer cancel()
	_, err := s.askPlugin(func() (plugin.Saved, error) { return plugin.Finish(ctx, session, code) })
	return err
}

// The account list and proxy choices share providers.json. Serialize just
// the read-modify-write steps after the plugin has verified the account.
var pluginSignInMu sync.Mutex

func (s *signInFlow) pluginDone(saved plugin.Saved, err error) {
	switch {
	case errors.Is(err, context.Canceled):
		s.finish(SignInState{State: "canceled"})
	case errors.Is(err, context.DeadlineExceeded):
		s.finish(SignInState{State: "failed", Error: "the sign-in timed out; start it again"})
	case err != nil:
		s.finish(SignInState{State: "failed", Error: err.Error()})
	default:
		pluginSignInMu.Lock()
		defer pluginSignInMu.Unlock()
		clearPluginLapse(saved)
		// a plugin whose sign-in also searches is magpie's web search when
		// none was ever set up (#7632)
		adoptSearchLogged()
		user := pluginUser(saved)
		s.finish(SignInState{State: "done", User: user, Using: pluginUsing(saved, user)})
	}
}

// PluginAPIKey signs in to a plugin's provider with a key, as its "api"
// method does, beside the accounts signed in already; it gives the
// provider's magpie id.
func PluginAPIKey(ctx context.Context, id string, method int, inputs map[string]string, key string) (string, error) {
	// with subscription accounts off, a key is refused as a browser
	// sign-in is (StartPluginSignInWith), but for a public plugin's: one
	// saved would be signed in and listed nowhere
	if settings.AccountDiscoveryOff() {
		if pp, ok := PluginOf(PluginID(id)); !ok || !publicPlugin(pp) {
			return "", errAccountDiscoveryOff
		}
	}
	if strings.TrimSpace(key) == "" {
		pp, ok := PluginOf(PluginID(id))
		if !ok || method < 0 || method >= len(pp.Methods) || pp.Methods[method].Type != "api" || !pp.Methods[method].NoKey() {
			return "", errors.New("enter the key")
		}
	}
	// through the proxy the provider's requests go through (#1663)
	saved, err := plugin.APIKey(Via(ctx, PluginID(id)), id, method, inputs, strings.TrimSpace(key), plugin.NewAccount)
	if err != nil {
		return "", err
	}
	return PluginSignedIn(saved), nil
}

// PluginImportable is whether the subscription id (a magpie id) is a
// plugin's that takes accounts from a file (auth.import). Factory's
// plugin has its own importer here (ImportFactoryKeys), which goes first.
func PluginImportable(id string) bool {
	pp, ok := PluginOf(id)
	return ok && pp.Importable
}

// ImportPluginFiles brings in the accounts the files' texts hold for the
// plugin's subscription id (a magpie id): the plugin reads them, checks
// each with its vendor as a sign-in does, and keeps the ones it takes,
// through the proxy the subscription's requests go through (#1663).
func ImportPluginFiles(ctx context.Context, id string, texts []string) ([]ImportedAccount, error) {
	return ImportPluginFilesWithProxy(ctx, id, texts, nil)
}

// ImportPluginFilesWithProxy overrides the subscription's proxy for this
// import alone. As in ImportLoginsWith, nil leaves the default in effect
// and an explicit empty string follows the global proxy.
func ImportPluginFilesWithProxy(ctx context.Context, id string, texts []string, proxy *string) ([]ImportedAccount, error) {
	if settings.AccountDiscoveryOff() {
		return nil, errAccountDiscoveryOff
	}
	pp, ok := PluginOf(id)
	if !ok || !pp.Importable {
		return nil, errors.New("this subscription takes no accounts from a file")
	}
	if len(texts) > maxGoogleImport {
		return nil, fmt.Errorf("%d files; at most %d at a time", len(texts), maxGoogleImport)
	}
	if proxy == nil {
		ctx = Via(ctx, id)
	} else {
		if err := settings.CheckProxy(*proxy); err != nil {
			return nil, err
		}
		ctx = netproxy.With(ctx, *proxy)
	}
	got, err := plugin.ImportFiles(ctx, pp.ID, texts)
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, errors.New("no account to import was found in it")
	}
	out := make([]ImportedAccount, 0, len(got))
	for i, r := range got {
		user := r.User
		if user == "" {
			user = fmt.Sprintf("#%d", i+1)
		}
		if r.Status == "failed" {
			out = append(out, ImportedAccount{User: user, Status: "failed", Error: r.Error})
			continue
		}
		PluginSignedIn(plugin.Saved{Provider: r.Provider, Account: r.Account})
		out = append(out, ImportedAccount{User: user, Status: r.Status})
	}
	forgetAccountCaches()
	return out, nil
}

// PluginSignedIn finishes a sign-in to a plugin's provider that magpie
// doesn't follow, a key or the command line's own, once the plugin has
// saved the account: as for one it follows (pluginDone), the account's
// lapsed mark goes and, removed from magpie, it comes back. It gives the
// provider's magpie id.
func PluginSignedIn(saved plugin.Saved) string {
	pluginSignInMu.Lock()
	defer pluginSignInMu.Unlock()
	clearPluginLapse(saved)
	id := PluginID(saved.Provider)
	_ = ShowAccount(id)
	return id
}

// pluginUsing is whether the account signed in to is the one in use, the
// first, as a built-in's sign-in says.
func pluginUsing(saved plugin.Saved, user string) bool {
	for _, l := range Logins(PluginID(saved.Provider)) {
		if l.Active {
			return user != "" && strings.EqualFold(l.User, user)
		}
	}
	return false
}

// PluginAccountKey is the key the plugin (OpenCode's id) keeps the account
// user under, user as the accounts list names it: "" when none is.
func PluginAccountKey(id, user string) string {
	if user = strings.TrimSpace(user); user == "" {
		return ""
	}
	for _, pp := range plugin.Cached() {
		if pp.ID != id {
			continue
		}
		names := pluginNames(pp)
		for k, n := range names {
			if n == user {
				return k
			}
		}
		for k, n := range names {
			if strings.EqualFold(n, user) {
				return k
			}
		}
	}
	return ""
}

// PluginUser is the account a plugin saved a sign-in under, as the
// accounts list names it: empty when it isn't listed.
func PluginUser(saved plugin.Saved) string { return pluginUser(saved) }

// pluginUser is the account signed in to, as the accounts list names it.
func pluginUser(saved plugin.Saved) string {
	for _, pp := range plugin.Cached() {
		if pp.ID == saved.Provider {
			return pluginNames(pp)[saved.Account]
		}
	}
	return ""
}
