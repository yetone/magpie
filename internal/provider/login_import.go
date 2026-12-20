package provider

// ChatGPT (Codex) and Claude accounts brought in from another tool's files
// rather than signed in again: CLIProxyAPI keeps each as
// {type: "codex", id_token, access_token, refresh_token, account_id, email, …}
// or {type: "claude", access_token, refresh_token, email, …}, Codex CLI as
// auth.json ({tokens: {…}}), Claude Code as .credentials.json
// ({claudeAiOauth: {…}}), and Sub2API as {accounts: [{platform, type:
// "oauth", credentials: {…}}]}. Cockpit Tools (jlcodes99/cockpit-tools)
// exports its Codex accounts in these shapes: its own (CLIProxyAPI's),
// Codex's auth.json, CPA and Sub2API. codexbar (lizhelang/codexbar), a
// menu-bar switcher, keeps its ChatGPT accounts in ~/.codexbar/config.json
// (see codexbarEntries); its own export is Sub2API's. claude-swap (cswap,
// realiti4/claude-swap) exports its Claude accounts as {version: 1,
// swapVersion, encrypted, accounts: [{email, uuid, organizationUuid,
// organizationName, credentials: {claudeAiOauth: {…}}, config:
// {oauthAccount: {…}}, alias, kind}]} (see cswapEntry). A bare refresh token
// a line is taken too, and for Claude a setup-token a line (what `claude
// setup-token` prints, sk-ant-oat…): that one is added as the setup-token
// path adds it (AddClaudeSetupToken), never taken for a refresh token. They all sign in with the agents' own OAuth clients, the ones
// magpie uses.
//
// A ChatGPT one is checked the way a sign-in is finished: its refresh token
// traded for new tokens and the account asked for. That rotates the token,
// so the file it came from stops working: the account is magpie's from then
// on, as a sign-in in magpie would make it. A Claude one is kept as it
// came, magpie asking Anthropic nothing; Claude Code refreshes it the first
// time it runs on it. Tokens are never logged or sent back.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

// loginImport is one account read from a file.
type loginImport struct {
	email, idToken, accessToken, refreshToken, accountID string
	scopes                                               []string
	err                                                  string
	file                                                 int // a file that held no account (ImportedAccount.File)
	// claudeAccount and claudeOrg: the Claude account's and organization's
	// uuids, Claude Code's oauthAccount accountUuid and organizationUuid,
	// when the file has them
	claudeAccount, claudeOrg string
	// claudeOrgName is the organization's name, as oauthAccount has it;
	// alias the name the tool it came from gave the account (cswap's)
	claudeOrgName, alias string
	// expiresAt is when the file's Claude access token runs out, in
	// milliseconds, 0 when it doesn't say: a refresh gives a later one,
	// so it tells which of two sign-ins of one account is the newer
	expiresAt int64
	// setupToken: a Claude setup-token pasted on a line of its own
	// (claude_setup_token.go), added as one, never as a sign-in
	setupToken string
}

// bareImport is one token a line (or a JSON string) holds: a refresh
// token, or for Claude a setup-token. A setup-token is told by its own
// prefix, so it is never sent anywhere as a refresh token, nor an API key.
func bareImport(agent, line string) loginImport {
	tok := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
	tok = strings.Trim(strings.TrimPrefix(tok, "CLAUDE_CODE_OAUTH_TOKEN="), `"'`)
	switch {
	case strings.HasPrefix(tok, "sk-ant-oat") && agent != "claude":
		return loginImport{err: "a Claude setup-token, not a ChatGPT sign-in"}
	case strings.HasPrefix(tok, "sk-ant-oat"), strings.HasPrefix(tok, "sk-ant-api") && agent == "claude":
		t, err := checkClaudeSetupToken(tok)
		if err != nil {
			return loginImport{err: err.Error()}
		}
		return loginImport{setupToken: t}
	}
	return loginImport{refreshToken: strings.TrimSpace(line)}
}

// jsonMillis is the number under key, 0 when there is none.
func jsonMillis(x map[string]any, key string) int64 {
	switch n := x[key].(type) {
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// claudeImportScopes are what Claude Code's sign-in asks for, taken when a
// file doesn't say.
var claudeImportScopes = []string{"user:inference", "user:profile", "user:sessions:claude_code", "user:mcp_servers"}

// parseLoginImport reads the accounts in a file for agent (codex, claude).
func parseLoginImport(agent, data string) ([]loginImport, error) {
	s := strings.TrimSpace(strings.TrimPrefix(data, "\xef\xbb\xbf"))
	if s == "" {
		return nil, errors.New("nothing to import")
	}
	var out []loginImport
	if s[0] == '[' || s[0] == '{' {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return nil, fmt.Errorf("not valid JSON: %v", err)
		}
		if x, ok := v.(map[string]any); ok && x["swapVersion"] != nil {
			// as cswap's own import refuses them (transfer.py)
			if x["encrypted"] == true {
				return nil, errors.New("an encrypted claude-swap export: decrypt it first (gpg -d), then import what that gives")
			}
			if n, ok := x["version"].(float64); !ok || n != 1 {
				return nil, fmt.Errorf("a claude-swap export of format %v: magpie reads format 1 (claude-swap 0.29)", x["version"])
			}
		}
		var walk func(v any)
		walk = func(v any) {
			switch x := v.(type) {
			case []any:
				for _, it := range x {
					walk(it)
				}
			case map[string]any:
				// a Sub2API account: its vendor in platform, its sign-in
				// in credentials
				if c, ok := x["credentials"].(map[string]any); ok && jsonStr(x, "platform") != "" {
					out = append(out, sub2apiEntry(agent, x, c))
					return
				}
				// a cswap account: credentials and config, no platform
				if _, ok := x["config"].(map[string]any); ok && x["credentials"] != nil && jsonStr(x, "email") != "" {
					out = append(out, cswapEntry(agent, x))
					return
				}
				if es, ok := codexbarEntries(agent, x); ok {
					out = append(out, es...)
					return
				}
				if as, ok := x["accounts"].([]any); ok && jsonStr(x, "refresh_token", "refreshToken") == "" {
					walk(as)
					return
				}
				out = append(out, loginEntry(agent, x))
			case string:
				out = append(out, bareImport(agent, x))
			default:
				out = append(out, loginImport{err: "not an account"})
			}
		}
		walk(v)
	} else {
		for _, line := range strings.Split(s, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if e := bareImport(agent, line); e.refreshToken == "" {
				out = append(out, e) // a setup-token, or why it isn't one
				continue
			}
			// an address (a sign-in's callback among them) is never sent to
			// the vendor as a token
			if strings.ContainsAny(line, " \t") || looksLikeAddress(line) {
				out = append(out, loginImport{err: "not a refresh token"})
				continue
			}
			out = append(out, loginImport{refreshToken: line})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no accounts in it")
	}
	return out, nil
}

// loginEntry reads one account object.
func loginEntry(agent string, x map[string]any) loginImport {
	name := map[string]string{"codex": "Codex", "claude": "Claude"}[agent]
	e := loginImport{email: jsonStr(x, "email")}
	// Codex CLI's auth.json keeps the sign-in under tokens, Claude Code's
	// credentials under claudeAiOauth
	src := x
	if t, ok := x["tokens"].(map[string]any); ok && agent == "codex" {
		src = t
	}
	if t, ok := x["claudeAiOauth"].(map[string]any); ok && agent == "claude" {
		src = t
	}
	e.idToken = jsonStr(src, "id_token", "idToken")
	e.accessToken = jsonStr(src, "access_token", "accessToken")
	e.refreshToken = jsonStr(src, "refresh_token", "refreshToken")
	e.accountID = jsonStr(src, "account_id", "accountId")
	e.scopes = importScopes(src["scopes"])
	e.claudeAccount, e.claudeOrg = jsonStr(x, "account_uuid"), jsonStr(x, "org_uuid")
	if agent == "claude" {
		e.expiresAt = jsonMillis(src, "expiresAt")
	}
	typ := strings.ToLower(jsonStr(x, "type"))
	switch {
	case typ != "" && typ != agent:
		e.err = fmt.Sprintf("a %s sign-in, not %s's", jsonStr(x, "type"), name)
	case agent == "codex" && x["claudeAiOauth"] != nil, agent == "claude" && x["tokens"] != nil:
		e.err = "not a " + name + " sign-in"
	case e.refreshToken == "" && jsonStr(x, "OPENAI_API_KEY", "api_key", "apiKey") != "":
		e.err = "an API key, not a sign-in; add it as a key instead"
	case e.refreshToken == "" && (e.accessToken != "" || jsonStr(x, "personal_access_token") != ""):
		e.err = accessOnlyErr
	}
	return e
}

// cswapEntry reads one account of a claude-swap export (cswap --export,
// transfer.py): {number, email, uuid, organizationUuid, organizationName,
// added, credentials, config, alias, kind}. credentials is Claude Code's
// own ({claudeAiOauth: {…}}), or with --full whatever else it kept beside
// it; config is {oauthAccount: {…}}, or with --full all of ~/.claude.json.
// An API-key account's credentials are the sk-ant-… key, its kind
// "api_key".
func cswapEntry(agent string, x map[string]any) loginImport {
	cfg, _ := x["config"].(map[string]any)
	acct, _ := cfg["oauthAccount"].(map[string]any)
	e := loginImport{email: cmp.Or(jsonStr(acct, "emailAddress"), jsonStr(x, "email")),
		claudeAccount: cmp.Or(jsonStr(acct, "accountUuid"), jsonStr(x, "uuid")),
		claudeOrg:     cmp.Or(jsonStr(acct, "organizationUuid"), jsonStr(x, "organizationUuid")),
		claudeOrgName: cmp.Or(jsonStr(acct, "organizationName"), jsonStr(x, "organizationName")),
		alias:         jsonStr(x, "alias")}
	creds, ok := x["credentials"].(map[string]any)
	switch {
	case agent != "claude":
		e.err = "a Claude account (claude-swap's), not Codex's"
		return e
	case jsonStr(x, "kind") == "api_key" || !ok:
		e.err = "an API key, not a sign-in; add it as a key instead"
		return e
	}
	src := creds
	if t, ok := creds["claudeAiOauth"].(map[string]any); ok {
		src = t
	}
	e.accessToken = jsonStr(src, "accessToken", "access_token")
	e.refreshToken = jsonStr(src, "refreshToken", "refresh_token")
	e.scopes = importScopes(src["scopes"])
	e.expiresAt = jsonMillis(src, "expiresAt")
	if e.refreshToken == "" && e.accessToken != "" {
		e.err = accessOnlyErr
	}
	return e
}

// codexbarEntries reads codexbar's config.json, as its CodexBarConfigStore
// writes it: {version, active, openAI: {remoteConnectionAccounts: […]},
// providers: [{id, kind, accounts: […]}]}. The ChatGPT sign-ins are the
// accounts of the provider of kind "openai_oauth" and the remote
// connection's, each {id, kind: "oauth_tokens" or "api_key", email,
// openAIAccountId, accessToken, refreshToken, idToken, …}: the account's
// workspace is openAIAccountId, its id is codexbar's own. The other
// providers are other vendors' API endpoints, not accounts, and are left
// alone. A sign-in in both places is read once.
func codexbarEntries(agent string, x map[string]any) ([]loginImport, bool) {
	ps, ok := x["providers"].([]any)
	if !ok {
		return nil, false
	}
	var accts []any
	for _, p := range ps {
		if p, ok := p.(map[string]any); ok && jsonStr(p, "kind") == "openai_oauth" {
			as, _ := p["accounts"].([]any)
			accts = append(accts, as...)
		}
	}
	if o, ok := x["openAI"].(map[string]any); ok {
		as, _ := o["remoteConnectionAccounts"].([]any)
		accts = append(accts, as...)
	}
	var out []loginImport
	seen := map[string]bool{}
	for _, a := range accts {
		a, ok := a.(map[string]any)
		if !ok {
			continue
		}
		e := loginImport{email: jsonStr(a, "email"), idToken: jsonStr(a, "idToken"), accessToken: jsonStr(a, "accessToken"),
			refreshToken: jsonStr(a, "refreshToken"), accountID: jsonStr(a, "openAIAccountId")}
		if e.refreshToken != "" {
			if seen[e.refreshToken] {
				continue
			}
			seen[e.refreshToken] = true
		}
		switch {
		case agent != "codex":
			e.err = "a ChatGPT account, not Claude's"
		case jsonStr(a, "kind") == "api_key":
			e.err = "an API key, not a sign-in; add it as a key instead"
		case e.refreshToken == "" && e.accessToken != "":
			e.err = accessOnlyErr
		}
		out = append(out, e)
	}
	return out, true
}

// accessOnlyErr: an account with an access token and no refresh token (a
// ChatGPT web session, an access-token export) works for days at most and
// can't be renewed, so it isn't kept as an account that would just stop,
// unless it is imported access token only (ImportCodexAccessOnly).
const accessOnlyErr = "only an access token, no refresh_token: it would stop working within days and can't be renewed; sign in to this account instead, or import it as access token only"

// importScopes reads a sign-in's scopes, a list or one string of them
// apart by spaces, as OAuth's scope is.
func importScopes(v any) []string {
	var out []string
	switch sc := v.(type) {
	case []any:
		for _, s := range sc {
			if s, ok := s.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case string:
		out = strings.Fields(sc)
	}
	return out
}

// sub2apiEntry reads one account of a Sub2API export. A ChatGPT one keeps
// email, id_token and chatgpt_account_id in credentials. A Claude one's
// credentials are the token Sub2API was given, with Anthropic's own names
// (email_address, scope, account_uuid, org_uuid), and extra holds the
// account's email_address and uuids again (useAccountOAuth's
// buildExtraInfo): email_address alone was "the file doesn't say which
// Claude account this is" (#1975).
func sub2apiEntry(agent string, x, c map[string]any) loginImport {
	name := map[string]string{"codex": "Codex", "claude": "Claude"}[agent]
	platform := jsonStr(x, "platform")
	ours := map[string]string{"openai": "codex", "anthropic": "claude", "claude": "claude"}[strings.ToLower(platform)] == agent
	extra, _ := x["extra"].(map[string]any)
	e := loginImport{email: cmp.Or(jsonStr(c, "email", "email_address"), jsonStr(extra, "email_address", "email")),
		idToken: jsonStr(c, "id_token"), accessToken: jsonStr(c, "access_token"), refreshToken: jsonStr(c, "refresh_token"),
		accountID: jsonStr(c, "chatgpt_account_id", "account_id"), scopes: importScopes(c["scope"]),
		claudeAccount: cmp.Or(jsonStr(c, "account_uuid"), jsonStr(extra, "account_uuid")),
		claudeOrg:     cmp.Or(jsonStr(c, "org_uuid"), jsonStr(extra, "org_uuid"))}
	if n := jsonStr(x, "name"); e.email == "" && strings.Contains(n, "@") {
		e.email = n // Cockpit Tools names each account by its email
	}
	switch typ := strings.ToLower(jsonStr(x, "type")); {
	case !ours:
		e.err = fmt.Sprintf("a %s account, not %s's", platform, name)
	case typ == "apikey":
		e.err = "an API key, not a sign-in; add it as a key instead"
	case typ != "oauth":
		e.err = "not a " + name + " sign-in"
	case e.refreshToken == "" && e.accessToken != "":
		e.err = accessOnlyErr
	}
	return e
}

// ImportLogins brings in ChatGPT (agent "codex") or Claude ("claude")
// accounts from other tools' files (see above), each file's text one
// element of files, and says what became of each.
func ImportLogins(ctx context.Context, agent string, files []string) ([]ImportedAccount, error) {
	return ImportLoginsWith(ctx, agent, files, ImportOptions{})
}

// ImportOptions are an import's choices beyond its files (xjdata on X:
// an outside tool that signs an account in again hands magpie the new
// login, for that account and no other).
type ImportOptions struct {
	// AccessOnly keeps ChatGPT accounts access token only
	// (ImportCodexAccessOnly).
	AccessOnly bool
	// Proxy, when set, is the one this import's requests go through (a
	// ChatGPT sign-in's refresh), as netproxy.With takes it: "direct"
	// for none, an address, or a saved proxy. It is this import's alone,
	// kept as no account's proxy nor the global one. Unset, each goes
	// through the proxy of the account it is (importLogin).
	Proxy *string
	// Target, when set, is the one account the import may update. An
	// entry for another, or one whose file doesn't say whose it is, is
	// "rejected" with nothing asked of the vendor, and so is every entry
	// while magpie has no such account: nothing is added.
	Target *ImportTarget
}

// ImportTarget names an account magpie has by email and workspace: a
// ChatGPT account's chatgpt_account_id (auth.json's tokens.account_id),
// a Claude account's organization uuid. One email's Plus and Team seat
// are two accounts.
type ImportTarget struct {
	Email     string `json:"email"`
	Workspace string `json:"workspace"`
}

// ImportLoginsWith is ImportLogins with an import's choices.
func ImportLoginsWith(ctx context.Context, agent string, files []string, o ImportOptions) ([]ImportedAccount, error) {
	if o.Proxy != nil {
		if err := settings.CheckProxy(*o.Proxy); err != nil {
			return nil, err
		}
		p := strings.TrimSpace(*o.Proxy)
		o.Proxy = &p
	}
	if t := o.Target; t != nil {
		t = &ImportTarget{Email: strings.TrimSpace(t.Email), Workspace: strings.TrimSpace(t.Workspace)}
		if t.Email == "" || t.Workspace == "" {
			return nil, errors.New("a target names the account's email and its workspace")
		}
		o.Target = t
	}
	return importLogins(ctx, agent, files, o)
}

// ImportCodexAccessOnly is ImportLogins for ChatGPT accounts kept access
// token only (codex_access_only.go): each is kept with the access token
// the file has, never refreshed, so the sign-in it came from stays signed
// in. One whose access token has run out isn't taken.
func ImportCodexAccessOnly(ctx context.Context, files []string) ([]ImportedAccount, error) {
	return ImportLoginsWith(ctx, "codex", files, ImportOptions{AccessOnly: true})
}

func importLogins(ctx context.Context, agent string, files []string, o ImportOptions) ([]ImportedAccount, error) {
	accessOnly := o.AccessOnly
	if accessOnly && agent != "codex" {
		return nil, fmt.Errorf("only ChatGPT accounts can be kept access token only")
	}
	if settings.AccountDiscoveryOff() {
		return nil, errAccountDiscoveryOff
	}
	if agent != "codex" && agent != "claude" {
		return nil, fmt.Errorf("accounts can't be imported for %s", agent)
	}
	var all []loginImport
	for i, f := range files {
		es, err := parseLoginImport(agent, f)
		if accessOnly {
			for j := range es {
				// an access token alone is what is wanted here
				if es[j].err == accessOnlyErr && es[j].accessToken != "" {
					es[j].err = ""
				}
			}
		}
		if err != nil {
			if len(files) == 1 {
				return nil, err
			}
			// one file of several that holds none: said, not passed over
			all = append(all, loginImport{file: i + 1, err: err.Error()})
			continue
		}
		all = append(all, es...)
	}
	if len(all) == 0 {
		return nil, errors.New("no accounts in these files")
	}
	if len(all) > maxGoogleImport {
		return nil, fmt.Errorf("%d accounts; at most %d at a time", len(all), maxGoogleImport)
	}
	// the refresh tokens magpie holds already, the agent's own included
	have := map[string]string{}
	// kept access token only, an account is told by its access token: one
	// imported again with a newer one (the other computer's Codex renewed
	// it) updates it
	haveAccess := map[string]string{}
	loginsMu.Lock()
	ls := readLogins()
	if l, ok := liveLogin(agent); ok {
		ls = append(ls, l)
	}
	var kept []savedLogin
	for _, l := range ls {
		if l.Agent != agent {
			continue
		}
		kept = append(kept, l)
		if t := loginRefreshToken(l); t != "" {
			have[t] = l.User
		}
		if t := loginAccessToken(l); t != "" {
			haveAccess[t] = l.User
		}
		if t := claudeSetupToken(l.Auth); t != "" && agent == "claude" {
			have["setup:"+t] = l.User
		}
	}
	loginsMu.Unlock()

	out := make([]ImportedAccount, len(all))
	seen := map[string]bool{}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, e := range all {
		name := e.email
		if name == "" && e.file == 0 {
			name = fmt.Sprintf("#%d", i+1)
		}
		key := e.refreshToken
		if accessOnly {
			key = e.accessToken
		}
		switch {
		case e.err != "":
			out[i] = ImportedAccount{User: name, File: e.file, Status: "failed", Error: e.err}
			continue
		case o.Target != nil:
			if why := offTarget(agent, e, *o.Target, kept); why != "" {
				who, _ := importWho(agent, e)
				out[i] = ImportedAccount{User: cmp.Or(who, name), File: e.file, Status: "rejected", Error: why}
				continue
			}
		}
		switch {
		case accessOnly && e.accessToken == "":
			out[i] = ImportedAccount{User: name, Status: "failed", Error: "no access_token in it"}
			continue
		case accessOnly && haveAccess[e.accessToken] != "":
			out[i] = ImportedAccount{User: haveAccess[e.accessToken], Status: "exists"}
			continue
		case accessOnly && seen[key]:
			out[i] = ImportedAccount{User: name, Status: "failed", Error: "in the files twice"}
			continue
		case accessOnly:
		case e.setupToken != "" && have["setup:"+e.setupToken] != "":
			out[i] = ImportedAccount{User: have["setup:"+e.setupToken], Status: "exists"}
			continue
		case e.setupToken != "":
			key = "setup:" + e.setupToken
			if seen[key] {
				out[i] = ImportedAccount{User: claudeTokenName(e.setupToken), Status: "failed", Error: "in the files twice"}
				continue
			}
		case e.refreshToken == "":
			out[i] = ImportedAccount{User: name, Status: "failed", Error: "no refresh_token in it"}
			continue
		case have[e.refreshToken] != "":
			out[i] = ImportedAccount{User: have[e.refreshToken], Status: "exists"}
			continue
		case seen[e.refreshToken]:
			out[i] = ImportedAccount{User: name, Status: "failed", Error: "in the files twice"}
			continue
		}
		seen[key] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			if accessOnly {
				out[i] = importAccessOnly(e, name, kept)
				return
			}
			if e.setupToken != "" {
				out[i] = importSetupToken(e.setupToken)
				return
			}
			out[i] = importLogin(c, agent, e, name, kept, o)
		}()
	}
	wg.Wait()
	importNames(agent, all, out)
	for _, r := range out {
		if r.Status == "added" || r.Status == "updated" {
			_ = ShowAccount(agent)
			break
		}
	}
	return out, nil
}

// importNames gives each account brought in the name the tool it came from
// gave it (cswap's alias), while it has none of the user's own and the
// name picks no other account: not another's name, email or email part
// (AccountByName). A name that can't be given is left off, the account
// still added.
func importNames(agent string, es []loginImport, out []ImportedAccount) {
	for i, e := range es {
		r := out[i]
		if e.alias == "" || (r.Status != "added" && r.Status != "updated") || AccountNameOf(agent, r.User) != "" {
			continue
		}
		var users []string
		for _, l := range Logins(agent) {
			users = append(users, l.User)
		}
		taken := false
		for _, u := range users {
			email, _, _ := strings.Cut(u, " · ")
			if !strings.EqualFold(u, r.User) && (strings.EqualFold(AccountNameOf(agent, u), e.alias) ||
				strings.EqualFold(u, e.alias) || strings.EqualFold(strings.TrimSpace(email), e.alias)) {
				taken = true
			}
		}
		if !taken {
			_ = SetAccountName(agent, r.User, e.alias)
		}
	}
}

// loginRefreshToken is the refresh token a saved sign-in holds.
func loginRefreshToken(l savedLogin) string {
	switch l.Agent {
	case "codex":
		var a codexAuth
		if json.Unmarshal(l.Auth, &a) == nil {
			return a.Tokens.RefreshToken
		}
	case "claude":
		if c, ok := parseClaudeCredentials(l.Auth); ok {
			return c.OAuth.RefreshToken
		}
	}
	return ""
}

// loginAccessToken is the access token a saved ChatGPT sign-in holds.
func loginAccessToken(l savedLogin) string {
	var a codexAuth
	if l.Agent == "codex" && json.Unmarshal(l.Auth, &a) == nil {
		return a.Tokens.AccessToken
	}
	return ""
}

// importAccessOnly keeps one ChatGPT account access token only, as the
// file has it: nothing is asked of ChatGPT, whose refresh would rotate
// the file's sign-in. Its id_token says whose account it is.
func importAccessOnly(e loginImport, name string, kept []savedLogin) ImportedAccount {
	fail := func(msg string) ImportedAccount {
		return ImportedAccount{User: name, Status: "failed", Error: msg}
	}
	if accessTokenRunOut(e.accessToken, time.Now()) {
		return fail("its access token has expired; export it again from where it is signed in")
	}
	if e.idToken == "" {
		return fail("no id_token in it, which says whose account it is; import Codex's auth.json, or an export that keeps it")
	}
	l, err := codexLogin(e.idToken, e.accessToken, e.refreshToken, e.accountID)
	if err != nil {
		return fail(err.Error())
	}
	l.AccessOnly = true
	status := "added"
	for _, k := range kept {
		if sameLogin(k, l) {
			status = "updated"
			break
		}
	}
	if _, err := addImportedLogin(l); err != nil {
		return fail(err.Error())
	}
	return ImportedAccount{User: l.User, Status: status, Plan: l.Plan}
}

// importSetupToken adds a pasted Claude setup-token as the setup-token
// path does: kept for Claude Code's CLAUDE_CODE_OAUTH_TOKEN, nothing asked
// of Anthropic. Its name is the token's short hash; the token is never
// said back.
func importSetupToken(token string) ImportedAccount {
	user, err := AddClaudeSetupToken(token)
	if err != nil {
		return ImportedAccount{User: claudeTokenName(token), Status: "failed", Error: err.Error()}
	}
	return ImportedAccount{User: user, Status: "added"}
}

// claudeImportOlder is why a Claude sign-in in a file wasn't taken.
const claudeImportOlder = "magpie has a newer sign-in for this account (Claude Code's own, when it is signed in to it): kept, not replaced by this file's"

// claudeNewerKept is the account in kept that l, a Claude sign-in read
// from a file, is the same account as, when what magpie has for it is no
// older than the file's and can still be used. Its refresh token differs
// (ImportLogins answers "exists" for the same one), so one of the two is
// spent or about to be: Claude Code refreshes its own and the tool the
// file came from (claude-swap) its copy. An export made before the last
// refresh written over Claude Code's live sign-in, or a saved one, signed
// the account out (#4532). The newer is the one with the later expiresAt,
// as each refresh gives a later one; a file that doesn't say is never
// taken over a sign-in that can be used. A saved account's own config
// directory, where Claude Code may have refreshed it since, counts too,
// and one that can't be read now is taken for newer.
func claudeNewerKept(e loginImport, kept []savedLogin, l savedLogin) (savedLogin, bool) {
	for _, k := range kept {
		if k.Agent != "claude" || !sameLogin(k, l) || claudeSignedOut(k) != "" {
			continue
		}
		var at int64
		if c, ok := parseClaudeCredentials(k.Auth); ok {
			at = c.OAuth.ExpiresAt
		}
		c, ok, err := readClaudeDirErr(claudeAccountDir(k.User))
		if err != nil {
			// unknown (the keychain unread, the file being written): it
			// may be newer than the file, which isn't taken over it
			return k, true
		}
		if ok && c.OAuth.ExpiresAt > at {
			at = c.OAuth.ExpiresAt
		}
		if e.expiresAt <= at {
			return k, true
		}
	}
	return savedLogin{}, false
}

// importWho is whose account the file says e is, before anything is
// asked of the vendor: a ChatGPT entry's email and workspace from its
// id_token, else the file's own email and account_id; a Claude entry's
// email and organization. Either is "" when the file doesn't say.
func importWho(agent string, e loginImport) (email, workspace string) {
	if agent == "claude" {
		return e.email, e.claudeOrg
	}
	id := jwtClaims(e.idToken)
	return cmp.Or(claimString(id, "email"), e.email), cmp.Or(claimString(id, "https://api.openai.com/auth", "chatgpt_account_id"), e.accountID)
}

// importOwner is the ChatGPT account in kept the file says e is
// (importWho): "" when it says none, or two could be it (one email's
// Plus and Team seat, the file naming no workspace).
func importOwner(e loginImport, kept []savedLogin) string {
	email, ws := importWho("codex", e)
	if email == "" {
		return ""
	}
	user := ""
	for _, k := range kept {
		if k.Agent != "codex" {
			continue
		}
		ke, kw := codexWho(k.Auth)
		if !strings.EqualFold(ke, email) || (ws != "" && kw != ws) {
			continue
		}
		if user != "" && !strings.EqualFold(user, k.User) {
			return ""
		}
		user = k.User
	}
	return user
}

// importLogin checks one account as a sign-in is finished and keeps it.
func importLogin(ctx context.Context, agent string, e loginImport, name string, kept []savedLogin, o ImportOptions) ImportedAccount {
	fail := func(msg string) ImportedAccount {
		return ImportedAccount{User: name, Status: "failed", Error: msg}
	}
	refused := func(vendor string, err error) ImportedAccount {
		var r refreshRefused
		if errors.As(err, &r) {
			return fail(vendor + " didn't take the refresh token — it has been used since (by the tool it came from, which refreshes it), expired or signed out")
		}
		return fail(err.Error())
	}
	var l savedLogin
	var err error
	switch agent {
	case "codex":
		// through the proxy the account's requests go through: its own
		// when the file says it is one magpie has, else the
		// subscription's, never the global one alone (xjdata on X: a
		// Docker magpie reaching ChatGPT only through the account's)
		if o.Proxy != nil {
			ctx = netproxy.With(ctx, *o.Proxy)
		} else {
			ctx = ViaLogin(ctx, "codex", importOwner(e, kept))
		}
		raw := map[string]any{"tokens": map[string]any{"refresh_token": e.refreshToken}}
		if _, err := codexRefresh(ctx, raw, codexRefreshForced); err != nil {
			return refused("ChatGPT", err)
		}
		t := raw["tokens"].(map[string]any)
		str := func(k string) string { s, _ := t[k].(string); return s }
		id := str("id_token")
		if id == "" {
			id = e.idToken
		}
		l, err = codexLogin(id, str("access_token"), str("refresh_token"), e.accountID)
	case "claude":
		scopes := e.scopes
		if len(scopes) == 0 {
			scopes = claudeImportScopes
		}
		// kept as it came, not tried: trying it would ask Anthropic, which
		// magpie never does with a Claude sign-in. Claude Code refreshes it
		// the first time it runs on the account, its access token taken
		// for spent.
		c := claudeCredentials{raw: map[string]any{}, OAuth: claudeAuth{AccessToken: e.accessToken, RefreshToken: e.refreshToken,
			ExpiresAt: 1, Scopes: scopes}}
		if e.email == "" {
			return fail("the file doesn't say which Claude account this is; sign in to it from magpie instead")
		}
		acct := map[string]any{"emailAddress": e.email}
		if e.claudeAccount != "" {
			acct["accountUuid"] = e.claudeAccount
		}
		if e.claudeOrg != "" {
			acct["organizationUuid"] = e.claudeOrg
		}
		if e.claudeOrgName != "" {
			acct["organizationName"] = e.claudeOrgName
		}
		l, err = claudeLogin(c, acct)
		if err == nil {
			if k, ok := claudeNewerKept(e, kept, l); ok {
				return ImportedAccount{User: k.User, Status: "exists", Plan: k.Plan, Error: claudeImportOlder}
			}
		}
	}
	if err != nil {
		return fail(err.Error())
	}
	if t := o.Target; t != nil && agent == "codex" {
		// what ChatGPT says the sign-in is, over what the file said
		if email, ws := codexWho(l.Auth); !strings.EqualFold(email, t.Email) || ws != t.Workspace {
			return ImportedAccount{User: l.User, Status: "rejected", Error: fmt.Sprintf("ChatGPT says this sign-in is %s in workspace %s, not the target; it was not kept, so sign in to the target again", email, ws)}
		}
	}
	status := "added"
	for _, k := range kept {
		if sameLogin(k, l) {
			status = "updated"
			break
		}
	}
	if _, err := addImportedLogin(l); err != nil {
		return fail(err.Error())
	}
	return ImportedAccount{User: l.User, Status: status, Plan: l.Plan}
}

// offTarget is why entry e can't update target: "" when the file says it
// is the target's sign-in and magpie has that account (kept). Nothing
// has been asked of the vendor yet, so a sign-in refused here is left
// working where it came from.
func offTarget(agent string, e loginImport, t ImportTarget, kept []savedLogin) string {
	if e.setupToken != "" {
		return "a setup-token says no account: it can't update the target"
	}
	email, ws := importWho(agent, e)
	if email == "" || ws == "" {
		return "the file doesn't say which account and workspace this sign-in is for, so it can't be checked against the target"
	}
	if !strings.EqualFold(email, t.Email) || ws != t.Workspace {
		return fmt.Sprintf("this sign-in is %s in workspace %s, not the target", email, ws)
	}
	for _, k := range kept {
		var ke, kw string
		switch k.Agent {
		case "codex":
			ke, kw = codexWho(k.Auth)
		case "claude":
			ke, kw = claudeWho(k.Profile)
		}
		if k.Agent == agent && strings.EqualFold(ke, t.Email) && kw == t.Workspace {
			return ""
		}
	}
	return fmt.Sprintf("magpie has no %s account %s in workspace %s to update", map[string]string{"codex": "ChatGPT", "claude": "Claude"}[agent], t.Email, t.Workspace)
}
